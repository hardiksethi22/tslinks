// Package web serves the tslinks micro-dashboard, admin UI, REST API, and short-link router.
package web

import (
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/health"
	"github.com/hardiksethi22/tslinks/internal/obs"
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
	Metrics          *obs.Metrics
	QueueStats       func() obs.QueueStats
	DataDir          string
	ExtraHosts       []string
	CanCreateDynamic bool
	DevMode          bool
	Logger           *log.Logger
	Slog             *slog.Logger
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
	if deps.Metrics == nil {
		deps.Metrics = obs.NewMetrics()
	}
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

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func classifyRoute(path string) string {
	switch {
	case path == "/.healthz":
		return "healthz"
	case strings.HasPrefix(path, "/.static/"):
		return "static"
	case path == "/.api/metrics":
		return "api_metrics"
	case path == "/.api/audit":
		return "api_audit"
	case path == "/.api/health":
		return "api_health"
	case path == "/.api/import":
		return "api_import"
	case path == "/.api/export":
		return "api_export"
	case path == "/.api/links" || strings.HasPrefix(path, "/.api/links/"):
		return "api_links"
	case path == "/.api/namespaces" || strings.HasPrefix(path, "/.api/namespaces/"):
		return "api_namespaces"
	case strings.HasPrefix(path, "/.api/"):
		return "api_other"
	case path == "/.admin":
		return "admin"
	case path == "/":
		return "dashboard"
	default:
		return "redirect"
	}
}

// ServeHTTP dispatches health, static assets, API routes, dashboard, admin, and short links.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	reqID := obs.ResolveRequestID(r.Header.Get("X-Request-Id"))
	r = r.WithContext(obs.WithRequestID(r.Context(), reqID))
	sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	sr.Header().Set("X-Request-Id", reqID)
	sr.Header().Set("Content-Security-Policy", cspHeader)
	sr.Header().Set("X-Content-Type-Options", "nosniff")
	sr.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")

	route := classifyRoute(r.URL.Path)
	defer func() {
		dur := time.Since(start)
		h.deps.Metrics.Observe(route, sr.status, dur)
		if h.deps.Slog != nil {
			h.deps.Slog.InfoContext(r.Context(), "http_request",
				"request_id", reqID,
				"namespace", h.nsSlug,
				"method", r.Method,
				"route", route,
				"status", sr.status,
				"duration_ms", float64(dur.Microseconds())/1000.0,
			)
		}
	}()

	if !h.isAllowedHost(r) {
		writeJSONError(sr, http.StatusMisdirectedRequest, "misdirected request")
		return
	}

	path := r.URL.Path
	switch {
	case path == "/.healthz":
		h.handleHealthz(sr, r)
	case strings.HasPrefix(path, "/.static/"):
		h.handleStatic(sr, r)
	case strings.HasPrefix(path, "/.api/"):
		h.handleAPI(sr, r)
	case path == "/.admin":
		h.handleAdminPage(sr, r)
	case path == "/":
		h.handleDashboard(sr, r)
	default:
		h.handleShortLink(sr, r)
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
	case rest == "audit":
		h.handleAPIAudit(w, r, caller)
	case rest == "metrics":
		h.handleAPIMetrics(w, r, caller)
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
