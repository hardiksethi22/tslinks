// Package tsnetmgr manages isolated per-namespace tsnet server lifecycles.
package tsnetmgr

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hardiksethi22/tslinks/internal/slug"
	"tailscale.com/client/tailscale/apitype"
)

// State describes the lifecycle state of a namespace's tsnet node.
type State string

const (
	StateStarting   State = "starting"
	StateNeedsLogin State = "needs_login"
	StateRunning    State = "running"
	StateStopped    State = "stopped"
	StateError      State = "error"
)

// Status snapshots a namespace node's runtime state.
type Status struct {
	Slug           string    `json:"slug"`
	State          State     `json:"state"`
	LoginURL       string    `json:"login_url,omitempty"`
	IPs            []string  `json:"ips,omitempty"`
	MagicDNSSuffix string    `json:"magic_dns_suffix,omitempty"`
	Err            string    `json:"error,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// NamespaceManager controls isolated namespace nodes.
type NamespaceManager interface {
	StartNamespace(ctx context.Context, slug string) error
	StopNamespace(slug string) error
	Status(slug string) Status
	Statuses() []Status
	CloseAll() error
}

// WhoIsFunc matches (*local.Client).WhoIs for identity resolution.
type WhoIsFunc func(ctx context.Context, remoteAddr string) (*apitype.WhoIsResponse, error)

// HandlerBuilder constructs the HTTP handler for a namespace using its WhoIs lookup.
type HandlerBuilder func(namespaceSlug string, whois WhoIsFunc) http.Handler

// StatusCallback receives lifecycle updates from a running namespace Runtime.
type StatusCallback func(Status)

// Runtime represents a single namespace server instance (real tsnet or mock in tests).
type Runtime interface {
	Run(ctx context.Context, onStatus StatusCallback) error
	Close() error
}

// RuntimeFactory creates an isolated Runtime for a namespace slug.
type RuntimeFactory interface {
	NewRuntime(namespaceSlug string) (Runtime, error)
}

type managedEntry struct {
	status  Status
	cancel  context.CancelFunc
	runtime Runtime
	done    chan struct{}
}

// Registry implements NamespaceManager by running each namespace in its own goroutine.
// Starting, failing, or stopping one namespace never interrupts sibling namespaces.
type Registry struct {
	factory RuntimeFactory
	mu      sync.Mutex
	entries map[string]*managedEntry
	closed  bool
}

// NewRegistry constructs a Registry backed by factory.
func NewRegistry(factory RuntimeFactory) *Registry {
	return &Registry{
		factory: factory,
		entries: make(map[string]*managedEntry),
	}
}

// StartNamespace starts an isolated goroutine for rawSlug if not already running.
func (r *Registry) StartNamespace(ctx context.Context, rawSlug string) error {
	cleanSlug, err := slug.ValidateNamespace(rawSlug)
	if err != nil {
		return err
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return fmt.Errorf("namespace manager is closed")
	}
	if existing, ok := r.entries[cleanSlug]; ok {
		if existing.status.State == StateStarting || existing.status.State == StateNeedsLogin || existing.status.State == StateRunning {
			r.mu.Unlock()
			return nil
		}
	}

	rt, err := r.factory.NewRuntime(cleanSlug)
	if err != nil {
		r.entries[cleanSlug] = &managedEntry{
			status: Status{
				Slug:      cleanSlug,
				State:     StateError,
				Err:       err.Error(),
				UpdatedAt: time.Now().UTC(),
			},
		}
		r.mu.Unlock()
		return err
	}

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	entry := &managedEntry{
		status: Status{
			Slug:      cleanSlug,
			State:     StateStarting,
			UpdatedAt: time.Now().UTC(),
		},
		cancel:  cancel,
		runtime: rt,
		done:    done,
	}
	r.entries[cleanSlug] = entry
	r.mu.Unlock()

	go r.runEntry(cleanSlug, entry, runCtx)
	return nil
}

func (r *Registry) runEntry(nsSlug string, entry *managedEntry, ctx context.Context) {
	defer close(entry.done)
	defer func() {
		if rec := recover(); rec != nil {
			r.updateStatus(nsSlug, entry, Status{
				Slug:      nsSlug,
				State:     StateError,
				Err:       fmt.Sprintf("panic: %v", rec),
				UpdatedAt: time.Now().UTC(),
			})
		}
	}()

	err := entry.runtime.Run(ctx, func(st Status) {
		st.Slug = nsSlug
		if st.UpdatedAt.IsZero() {
			st.UpdatedAt = time.Now().UTC()
		}
		r.updateStatus(nsSlug, entry, st)
	})
	_ = entry.runtime.Close()

	if err != nil && ctx.Err() == nil {
		r.updateStatus(nsSlug, entry, Status{
			Slug:      nsSlug,
			State:     StateError,
			Err:       err.Error(),
			UpdatedAt: time.Now().UTC(),
		})
		return
	}
	r.updateStatus(nsSlug, entry, Status{
		Slug:      nsSlug,
		State:     StateStopped,
		UpdatedAt: time.Now().UTC(),
	})
}

func (r *Registry) updateStatus(nsSlug string, entry *managedEntry, st Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cur, ok := r.entries[nsSlug]; ok && cur == entry {
		entry.status = st
	}
}

// StopNamespace cancels and waits for rawSlug's runtime without affecting siblings.
func (r *Registry) StopNamespace(rawSlug string) error {
	r.mu.Lock()
	entry, ok := r.entries[rawSlug]
	if !ok {
		r.mu.Unlock()
		return nil
	}
	cancel := entry.cancel
	rt := entry.runtime
	done := entry.done
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	var closeErr error
	if rt != nil {
		closeErr = rt.Close()
	}
	if done != nil {
		<-done
	}
	return closeErr
}

// Status returns the last known status snapshot for rawSlug.
func (r *Registry) Status(rawSlug string) Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[rawSlug]
	if !ok {
		return Status{
			Slug:      rawSlug,
			State:     StateStopped,
			UpdatedAt: time.Now().UTC(),
		}
	}
	return cloneStatus(entry.status)
}

// Statuses returns snapshots for all known namespaces sorted by slug.
func (r *Registry) Statuses() []Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Status, 0, len(r.entries))
	for _, entry := range r.entries {
		out = append(out, cloneStatus(entry.status))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out
}

// CloseAll stops every managed namespace and prevents future starts.
func (r *Registry) CloseAll() error {
	r.mu.Lock()
	r.closed = true
	entries := make([]*managedEntry, 0, len(r.entries))
	for _, entry := range r.entries {
		entries = append(entries, entry)
	}
	r.mu.Unlock()

	var firstErr error
	for _, entry := range entries {
		if entry.cancel != nil {
			entry.cancel()
		}
		if entry.runtime != nil {
			if err := entry.runtime.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	for _, entry := range entries {
		if entry.done != nil {
			<-entry.done
		}
	}
	return firstErr
}

func cloneStatus(st Status) Status {
	if len(st.IPs) > 0 {
		st.IPs = append([]string(nil), st.IPs...)
	}
	return st
}

var authURLPattern = regexp.MustCompile(`https://[^\s"'<>]+`)

// ExtractAuthURL extracts an HTTPS Tailscale authentication URL from a log line.
func ExtractAuthURL(line string) string {
	lower := strings.ToLower(line)
	if !strings.Contains(lower, "login.tailscale.com") &&
		!strings.Contains(lower, "authenticate") &&
		!strings.Contains(lower, "auth") &&
		!strings.Contains(lower, "login") {
		return ""
	}
	matches := authURLPattern.FindAllString(line, -1)
	for _, raw := range matches {
		cleaned := strings.TrimRight(raw, ".,);]")
		u, err := url.Parse(cleaned)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
			continue
		}
		return u.String()
	}
	return ""
}
