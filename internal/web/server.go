// Package web serves the tslinks micro-dashboard, admin UI, REST API, and short-link router.
package web

import (
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/health"
	"github.com/hardiksethi22/tslinks/internal/store"
	"github.com/hardiksethi22/tslinks/internal/tsnetmgr"
)

const (
	cspHeader        = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
	csrfHeaderName   = "X-TSLinks-Request"
	maxImportBytes   = 5 << 20 // 5 MiB
	maxJSONBodyBytes = 1 << 20 // 1 MiB
)

// Deps supplies shared dependencies for a namespace HTTP handler.
type Deps struct {
	Store            *store.Store
	Clicks           *store.ClickWriter
	Manager          tsnetmgr.NamespaceManager
	Resolver         auth.Resolver
	Health           *health.Checker
	DataDir          string
	ExtraHosts       []string
	CanCreateDynamic bool
	DevMode          bool
	Logger           *log.Logger
}

// Handler serves all routes for a single namespace.
type Handler struct {
	nsSlug     string
	deps       Deps
	staticFS   fs.FS
	templates  *template.Template
	renameWG   sync.WaitGroup
	ownsClicks bool
}

// NewHandler builds an HTTP handler parameterized by namespaceSlug.
func NewHandler(namespaceSlug string, deps Deps) *Handler {
	ownsClicks := false
	if deps.Clicks == nil && deps.Store != nil {
		deps.Clicks = store.NewClickWriter(deps.Store, store.ClickWriterOptions{Logger: deps.Logger})
		deps.Clicks.Start()
		ownsClicks = true
	}
	return &Handler{
		nsSlug:     namespaceSlug,
		deps:       deps,
		staticFS:   loadStaticFS(),
		templates:  loadTemplates(),
		ownsClicks: ownsClicks,
	}
}

// Wait blocks until deferred namespace restarts and any handler-owned click writer finish.
func (h *Handler) Wait() {
	h.renameWG.Wait()
	if h.ownsClicks && h.deps.Clicks != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = h.deps.Clicks.Close(ctx)
	}
}

// ServeHTTP dispatches health, static assets, API routes, dashboard, admin, and short links.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", cspHeader)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")

	if !h.isAllowedHost(r) {
		writeJSONError(w, http.StatusMisdirectedRequest, "misdirected request")
		return
	}

	path := r.URL.Path
	switch {
	case path == "/.healthz":
		h.handleHealthz(w, r)
	case strings.HasPrefix(path, "/.static/"):
		h.handleStatic(w, r)
	case strings.HasPrefix(path, "/.api/"):
		h.handleAPI(w, r)
	case path == "/.admin":
		h.handleAdminPage(w, r)
	case path == "/":
		h.handleDashboard(w, r)
	default:
		h.handleShortLink(w, r)
	}
}

func (h *Handler) handleAPI(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.resolveCaller(w, r, false)
	if !ok {
		return
	}

	if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete {
		if err := checkCSRF(r); err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
	}

	rest := strings.TrimPrefix(r.URL.Path, "/.api/")
	switch {
	case rest == "links":
		h.handleAPILinks(w, r, caller)
	case strings.HasPrefix(rest, "links/"):
		h.handleAPILinkByID(w, r, caller, strings.TrimPrefix(rest, "links/"))
	case rest == "export":
		h.handleAPIExport(w, r, caller)
	case rest == "import":
		h.handleAPIImport(w, r, caller)
	case rest == "health":
		h.handleAPIHealth(w, r, caller)
	case rest == "namespaces":
		h.handleAPINamespaces(w, r, caller)
	case strings.HasPrefix(rest, "namespaces/"):
		h.handleAPINamespaceBySlug(w, r, caller, strings.TrimPrefix(rest, "namespaces/"))
	default:
		writeJSONError(w, http.StatusNotFound, "unknown API endpoint")
	}
}

func (h *Handler) logger() *log.Logger {
	if h.deps.Logger != nil {
		return h.deps.Logger
	}
	return log.Default()
}

func (h *Handler) currentNamespace(ctx context.Context) (store.Namespace, error) {
	return h.deps.Store.GetNamespaceBySlug(ctx, h.nsSlug)
}

func (h *Handler) namespaceBaseURL(r *http.Request, nsSlug string) string {
	scheme := "http"
	if r != nil && r.TLS != nil {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/", scheme, nsSlug)
}

func (h *Handler) baseDisplayPrefix(r *http.Request) string {
	if h.deps.DevMode && r.Host != "" {
		return r.Host
	}
	return h.nsSlug
}

func (h *Handler) pruneHealthCache(ctx context.Context) {
	if h.deps.Health == nil {
		return
	}
	active, err := h.deps.Store.ListAllTargetURLs(ctx)
	if err != nil {
		h.logger().Printf("prune health cache failed: %v", err)
		return
	}
	h.deps.Health.Prune(active)
}
