// Package web serves the tslinks micro-dashboard, admin UI, REST API, and short-link router.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/brand"
	"github.com/hardiksethi22/tslinks/internal/health"
	"github.com/hardiksethi22/tslinks/internal/proxy"
	"github.com/hardiksethi22/tslinks/internal/slug"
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
	nsSlug    string
	deps      Deps
	staticFS  fs.FS
	templates *template.Template
	clickWG   sync.WaitGroup
}

// NewHandler builds an HTTP handler parameterized by namespaceSlug.
func NewHandler(namespaceSlug string, deps Deps) *Handler {
	return &Handler{
		nsSlug:    namespaceSlug,
		deps:      deps,
		staticFS:  loadStaticFS(),
		templates: loadTemplates(),
	}
}

// Wait blocks until all in-flight asynchronous click counter increments complete.
func (h *Handler) Wait() {
	h.clickWG.Wait()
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

func (h *Handler) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeMethodNotAllowed(w, "GET, HEAD")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":    "ok",
		"namespace": h.nsSlug,
		"version":   brand.Version,
	})
}

func (h *Handler) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeMethodNotAllowed(w, "GET, HEAD")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/.static/")
	if name == "" || strings.Contains(name, "..") || strings.Contains(name, "/") {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(h.staticFS, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch {
	case strings.HasSuffix(name, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case strings.HasSuffix(name, ".js"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case strings.HasSuffix(name, ".svg"):
		w.Header().Set("Content-Type", "image/svg+xml")
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) isAllowedHost(r *http.Request) bool {
	if hosts := r.Header.Values("Host"); len(hosts) > 1 {
		return false
	}
	reqHost, ok := normalizeHost(r.Host)
	if !ok {
		return false
	}

	if slugHost, ok := normalizeHost(h.nsSlug); ok && reqHost == slugHost {
		return true
	}
	if h.deps.DevMode {
		switch reqHost {
		case "localhost", "127.0.0.1", "::1":
			return true
		}
	}
	for _, raw := range h.deps.ExtraHosts {
		if allowed, ok := normalizeHost(raw); ok && reqHost == allowed {
			return true
		}
	}
	if h.deps.Manager != nil {
		st := h.deps.Manager.Status(h.nsSlug)
		if suffix := strings.Trim(strings.ToLower(strings.TrimSpace(st.MagicDNSSuffix)), "."); suffix != "" {
			fqdn := strings.ToLower(h.nsSlug) + "." + suffix
			if reqHost == fqdn {
				return true
			}
		}
		for _, rawIP := range st.IPs {
			if ipHost, ok := normalizeHost(rawIP); ok && reqHost == ipHost {
				return true
			}
		}
	}
	return false
}

// normalizeHost strips an optional port, IPv6 brackets, trailing dot, and lowercases host.
func normalizeHost(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	if strings.ContainsAny(s, " \t\r\n/\\?#@") {
		return "", false
	}
	var host string
	switch {
	case strings.HasPrefix(s, "["):
		if idx := strings.LastIndex(s, "]:"); idx != -1 {
			h, p, err := net.SplitHostPort(s)
			if err != nil || !isValidPort(p) {
				return "", false
			}
			host = h
		} else if strings.HasSuffix(s, "]") {
			host = s[1 : len(s)-1]
		} else {
			return "", false
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return "", false
		}
		return ip.Unmap().String(), true
	case strings.Count(s, ":") == 1:
		h, p, err := net.SplitHostPort(s)
		if err != nil || !isValidPort(p) {
			return "", false
		}
		host = h
	case strings.Count(s, ":") > 1:
		ip, err := netip.ParseAddr(s)
		if err != nil {
			return "", false
		}
		return ip.Unmap().String(), true
	default:
		host = s
	}

	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || strings.HasSuffix(host, ".") {
		return "", false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().String(), true
	}
	return host, true
}

func isValidPort(p string) bool {
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535
}

func (h *Handler) logger() *log.Logger {
	if h.deps.Logger != nil {
		return h.deps.Logger
	}
	return log.Default()
}

func (h *Handler) resolveCaller(w http.ResponseWriter, r *http.Request, html bool) (auth.Identity, bool) {
	if h.deps.Resolver == nil {
		if html {
			h.renderError(w, http.StatusForbidden, "Authentication unavailable", "Identity resolver is not configured.")
		} else {
			writeJSONError(w, http.StatusForbidden, "authentication unavailable")
		}
		return auth.Identity{}, false
	}
	id, err := h.deps.Resolver.Resolve(r)
	if err != nil {
		if html {
			h.renderError(w, http.StatusForbidden, "Access denied", "Connect over your tailnet to access this namespace.")
		} else {
			writeJSONError(w, http.StatusForbidden, "unauthenticated caller")
		}
		return auth.Identity{}, false
	}
	return id, true
}

func (h *Handler) currentNamespace(ctx context.Context) (store.Namespace, error) {
	return h.deps.Store.GetNamespaceBySlug(ctx, h.nsSlug)
}

func checkCSRF(r *http.Request) error {
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" && sfs != "same-origin" {
		return fmt.Errorf("cross-site request rejected (Sec-Fetch-Site: %s)", sfs)
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return errors.New("origin mismatch rejected")
		}
	}
	if r.Header.Get(csrfHeaderName) == "1" {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "same-origin") {
		return nil
	}
	return fmt.Errorf("missing %s header", csrfHeaderName)
}

type namespaceSwitchItem struct {
	Slug        string `json:"slug"`
	DisplayName string `json:"display_name"`
	URL         string `json:"url"`
	Active      bool   `json:"active"`
}

type dashboardBootstrap struct {
	Namespace      store.Namespace          `json:"namespace"`
	Namespaces     []namespaceSwitchItem    `json:"namespaces,omitempty"`
	Caller         auth.Identity            `json:"caller"`
	CanEdit        bool                     `json:"can_edit"`
	CanAdmin       bool                     `json:"can_admin"`
	Links          []store.Link             `json:"links"`
	Health         map[string]health.Result `json:"health,omitempty"`
	DevMode        bool                     `json:"dev_mode"`
	Version        string                   `json:"version"`
	CurrentBaseURL string                   `json:"base_url"`
}

func (h *Handler) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeMethodNotAllowed(w, "GET, HEAD")
		return
	}
	caller, ok := h.resolveCaller(w, r, true)
	if !ok {
		return
	}
	ns, err := h.currentNamespace(r.Context())
	if err != nil {
		h.renderError(w, http.StatusNotFound, "Namespace not found", fmt.Sprintf("Namespace %q is not configured.", h.nsSlug))
		return
	}
	if !auth.CanRead(ns, caller) {
		h.renderError(w, http.StatusForbidden, "Access denied", fmt.Sprintf("You do not have permission to view %s.", ns.Slug))
		return
	}
	links, err := h.deps.Store.ListLinks(r.Context(), ns.ID)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, "Database error", "Could not load links.")
		return
	}
	if links == nil {
		links = []store.Link{}
	}
	var healthMap map[string]health.Result
	if ns.ShowHealthDots && h.deps.Health != nil {
		urls := make([]string, 0, len(links))
		for _, l := range links {
			urls = append(urls, l.TargetURL)
		}
		healthMap = h.deps.Health.Snapshot(urls)
	}
	canAdmin := h.canViewAdmin(r.Context(), caller)
	switcher := h.readableNamespaceLinks(r.Context(), r, caller, ns.Slug)

	boot := dashboardBootstrap{
		Namespace:      ns,
		Namespaces:     switcher,
		Caller:         caller,
		CanEdit:        auth.CanEdit(ns, caller),
		CanAdmin:       canAdmin,
		Links:          links,
		Health:         healthMap,
		DevMode:        h.deps.DevMode,
		Version:        brand.Version,
		CurrentBaseURL: h.baseDisplayPrefix(r),
	}
	bootJSON, err := marshalSafeJSON(boot)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, "Render error", "Could not serialize dashboard state.")
		return
	}

	data := struct {
		Namespace     store.Namespace
		Namespaces    []namespaceSwitchItem
		Caller        auth.Identity
		CanEdit       bool
		CanAdmin      bool
		LinkCount     int
		DevMode       bool
		BootstrapJSON template.JS
	}{
		Namespace:     ns,
		Namespaces:    switcher,
		Caller:        caller,
		CanEdit:       boot.CanEdit,
		CanAdmin:      canAdmin,
		LinkCount:     len(links),
		DevMode:       h.deps.DevMode,
		BootstrapJSON: template.JS(bootJSON),
	}
	h.renderTemplate(w, http.StatusOK, "dashboard.html", data)
}

func (h *Handler) namespaceBaseURL(r *http.Request, nsSlug string) string {
	scheme := "http"
	if r != nil && r.TLS != nil {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/", scheme, nsSlug)
}

func (h *Handler) readableNamespaceLinks(ctx context.Context, r *http.Request, caller auth.Identity, activeSlug string) []namespaceSwitchItem {
	all, err := h.deps.Store.ListNamespaces(ctx)
	if err != nil {
		return nil
	}
	items := make([]namespaceSwitchItem, 0, len(all))
	for _, item := range all {
		if !auth.CanRead(item, caller) {
			continue
		}
		target := h.namespaceBaseURL(r, item.Slug)
		if h.deps.DevMode {
			if item.Slug == activeSlug {
				target = "/"
			} else {
				target = "/.admin"
			}
		}
		items = append(items, namespaceSwitchItem{
			Slug:        item.Slug,
			DisplayName: item.DisplayName,
			URL:         target,
			Active:      item.Slug == activeSlug,
		})
	}
	return items
}

type adminNamespaceItem struct {
	Namespace store.Namespace `json:"namespace"`
	Status    tsnetmgr.Status `json:"status"`
	CanManage bool            `json:"can_manage"`
}

type adminBootstrap struct {
	CurrentNamespace string               `json:"current_namespace"`
	Caller           auth.Identity        `json:"caller"`
	CanCreateDynamic bool                 `json:"can_create_dynamic"`
	IsGlobalAdmin    bool                 `json:"is_global_admin"`
	Namespaces       []adminNamespaceItem `json:"namespaces"`
	Version          string               `json:"version"`
}

func (h *Handler) handleAdminPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeMethodNotAllowed(w, "GET, HEAD")
		return
	}
	caller, ok := h.resolveCaller(w, r, true)
	if !ok {
		return
	}
	items, allowed := h.manageableNamespaces(r.Context(), caller)
	if !allowed {
		h.renderError(w, http.StatusForbidden, "Access denied", "Only admins or namespace owners can access namespace settings.")
		return
	}
	boot := adminBootstrap{
		CurrentNamespace: h.nsSlug,
		Caller:           caller,
		CanCreateDynamic: h.deps.CanCreateDynamic,
		IsGlobalAdmin:    auth.CanManageGlobalNamespaces(caller),
		Namespaces:       items,
		Version:          brand.Version,
	}
	bootJSON, err := marshalSafeJSON(boot)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, "Render error", "Could not serialize admin state.")
		return
	}
	h.renderTemplate(w, http.StatusOK, "admin.html", struct {
		CurrentNamespace string
		Caller           auth.Identity
		IsGlobalAdmin    bool
		BootstrapJSON    template.JS
	}{
		CurrentNamespace: h.nsSlug,
		Caller:           caller,
		IsGlobalAdmin:    boot.IsGlobalAdmin,
		BootstrapJSON:    template.JS(bootJSON),
	})
}

func (h *Handler) canViewAdmin(ctx context.Context, caller auth.Identity) bool {
	if auth.CanManageGlobalNamespaces(caller) {
		return true
	}
	all, err := h.deps.Store.ListNamespaces(ctx)
	if err != nil {
		return false
	}
	for _, ns := range all {
		if auth.CanManageNamespace(ns, caller) {
			return true
		}
	}
	return false
}

func (h *Handler) manageableNamespaces(ctx context.Context, caller auth.Identity) ([]adminNamespaceItem, bool) {
	all, err := h.deps.Store.ListNamespaces(ctx)
	if err != nil {
		return nil, false
	}
	isGlobal := auth.CanManageGlobalNamespaces(caller)
	items := make([]adminNamespaceItem, 0, len(all))
	for _, ns := range all {
		canManage := auth.CanManageNamespace(ns, caller)
		if !isGlobal && !canManage {
			continue
		}
		var st tsnetmgr.Status
		if h.deps.Manager != nil {
			st = h.deps.Manager.Status(ns.Slug)
		} else {
			st = tsnetmgr.Status{Slug: ns.Slug, State: tsnetmgr.StateRunning}
		}
		items = append(items, adminNamespaceItem{
			Namespace: ns,
			Status:    st,
			CanManage: canManage,
		})
	}
	return items, isGlobal || len(items) > 0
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

func (h *Handler) handleAPILinks(w http.ResponseWriter, r *http.Request, caller auth.Identity) {
	ns, err := h.currentNamespace(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "namespace not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		if !auth.CanRead(ns, caller) {
			writeJSONError(w, http.StatusForbidden, "forbidden")
			return
		}
		links, err := h.deps.Store.ListLinks(r.Context(), ns.ID)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "could not list links")
			return
		}
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		tag := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("tag")))
		filtered := make([]store.Link, 0, len(links))
		for _, l := range links {
			if q != "" && !matchesQuery(l, q) {
				continue
			}
			if tag != "" && !hasTag(l.Tags, tag) {
				continue
			}
			filtered = append(filtered, l)
		}
		var healthMap map[string]health.Result
		if ns.ShowHealthDots && h.deps.Health != nil {
			urls := make([]string, 0, len(filtered))
			for _, l := range filtered {
				urls = append(urls, l.TargetURL)
			}
			healthMap = h.deps.Health.Snapshot(urls)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"namespace": ns.Slug,
			"links":     filtered,
			"health":    healthMap,
		})

	case http.MethodPost:
		if !auth.CanEdit(ns, caller) {
			writeJSONError(w, http.StatusForbidden, "forbidden")
			return
		}
		var req linkPayload
		if err := decodeJSONBody(w, r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		created, err := h.deps.Store.CreateLink(r.Context(), store.Link{
			NamespaceID:     ns.ID,
			ShortPath:       req.ShortPath,
			TargetURL:       req.TargetURL,
			Title:           req.Title,
			Description:     req.Description,
			Tags:            req.Tags,
			AllowPathAppend: req.AllowPathAppend,
			CreatedBy:       caller.Login,
			UpdatedBy:       caller.Login,
		})
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, created)

	default:
		writeMethodNotAllowed(w, "GET, POST")
	}
}

func (h *Handler) handleAPILinkByID(w http.ResponseWriter, r *http.Request, caller auth.Identity, idStr string) {
	ns, err := h.currentNamespace(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "namespace not found")
		return
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		writeJSONError(w, http.StatusBadRequest, "invalid link id")
		return
	}
	switch r.Method {
	case http.MethodPut:
		if !auth.CanEdit(ns, caller) {
			writeJSONError(w, http.StatusForbidden, "forbidden")
			return
		}
		var req linkPayload
		if err := decodeJSONBody(w, r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		updated, err := h.deps.Store.UpdateLink(r.Context(), store.Link{
			ID:              id,
			NamespaceID:     ns.ID,
			ShortPath:       req.ShortPath,
			TargetURL:       req.TargetURL,
			Title:           req.Title,
			Description:     req.Description,
			Tags:            req.Tags,
			AllowPathAppend: req.AllowPathAppend,
			UpdatedBy:       caller.Login,
		})
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		h.pruneHealthCache(r.Context())
		writeJSON(w, http.StatusOK, updated)

	case http.MethodDelete:
		if !auth.CanEdit(ns, caller) {
			writeJSONError(w, http.StatusForbidden, "forbidden")
			return
		}
		if err := h.deps.Store.DeleteLink(r.Context(), ns.ID, id); err != nil {
			h.writeStoreError(w, err)
			return
		}
		h.pruneHealthCache(r.Context())
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})

	default:
		writeMethodNotAllowed(w, "PUT, DELETE")
	}
}

func (h *Handler) handleAPIExport(w http.ResponseWriter, r *http.Request, caller auth.Identity) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, "GET")
		return
	}
	ns, err := h.currentNamespace(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "namespace not found")
		return
	}
	if !auth.CanRead(ns, caller) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	links, err := h.deps.Store.ListLinks(r.Context(), ns.ID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not export links")
		return
	}
	records := ExportGolinks(links)
	if strings.EqualFold(r.URL.Query().Get("format"), "jsonl") {
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", ns.Slug+"-links.jsonl"))
		w.WriteHeader(http.StatusOK)
		_ = WriteGolinkJSONL(w, records)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", ns.Slug+"-links.json"))
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(records)
}

func (h *Handler) handleAPIImport(w http.ResponseWriter, r *http.Request, caller auth.Identity) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, "POST")
		return
	}
	ns, err := h.currentNamespace(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "namespace not found")
		return
	}
	if !auth.CanEdit(ns, caller) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxImportBytes))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "import payload too large or unreadable")
		return
	}
	result, err := ImportGolinks(r.Context(), h.deps.Store, ns.ID, caller.Login, body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleAPIHealth(w http.ResponseWriter, r *http.Request, caller auth.Identity) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, "GET")
		return
	}
	ns, err := h.currentNamespace(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "namespace not found")
		return
	}
	if !auth.CanRead(ns, caller) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	if !ns.ShowHealthDots || h.deps.Health == nil {
		writeJSON(w, http.StatusOK, map[string]health.Result{})
		return
	}
	links, err := h.deps.Store.ListLinks(r.Context(), ns.ID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not load links")
		return
	}
	urls := make([]string, 0, len(links))
	for _, l := range links {
		urls = append(urls, l.TargetURL)
	}
	writeJSON(w, http.StatusOK, h.deps.Health.Snapshot(urls))
}

func (h *Handler) handleAPINamespaces(w http.ResponseWriter, r *http.Request, caller auth.Identity) {
	switch r.Method {
	case http.MethodGet:
		items, allowed := h.manageableNamespaces(r.Context(), caller)
		if !allowed {
			writeJSONError(w, http.StatusForbidden, "forbidden")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"namespaces":         items,
			"can_create_dynamic": h.deps.CanCreateDynamic,
		})

	case http.MethodPost:
		if !auth.CanManageGlobalNamespaces(caller) {
			writeJSONError(w, http.StatusForbidden, "admin permission required")
			return
		}
		var req namespacePayload
		if err := decodeJSONBody(w, r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.OwnerLogin == "" {
			req.OwnerLogin = caller.Login
		}
		created, err := h.deps.Store.CreateNamespace(r.Context(), store.Namespace{
			Slug:           req.Slug,
			DisplayName:    req.DisplayName,
			Description:    req.Description,
			OwnerLogin:     req.OwnerLogin,
			ReadPolicy:     req.ReadPolicy,
			EditPolicy:     req.EditPolicy,
			Allowlist:      req.Allowlist,
			ShowHealthDots: req.ShowHealthDots,
		})
		if err != nil {
			h.writeStoreError(w, err)
			return
		}
		var st tsnetmgr.Status
		if h.deps.Manager != nil {
			if err := h.deps.Manager.StartNamespace(context.Background(), created.Slug); err != nil {
				h.logger().Printf("start namespace %q failed: %v", created.Slug, err)
				st = tsnetmgr.Status{Slug: created.Slug, State: tsnetmgr.StateError, Err: "failed to start namespace", UpdatedAt: time.Now().UTC()}
			} else {
				st = h.deps.Manager.Status(created.Slug)
			}
		} else {
			st = tsnetmgr.Status{Slug: created.Slug, State: tsnetmgr.StateRunning, UpdatedAt: time.Now().UTC()}
		}
		writeJSON(w, http.StatusCreated, adminNamespaceItem{
			Namespace: created,
			Status:    st,
			CanManage: true,
		})

	default:
		writeMethodNotAllowed(w, "GET, POST")
	}
}

func (h *Handler) handleAPINamespaceBySlug(w http.ResponseWriter, r *http.Request, caller auth.Identity, rawSlug string) {
	cleanSlug, err := slug.ValidateNamespace(rawSlug)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	ns, err := h.deps.Store.GetNamespaceBySlug(r.Context(), cleanSlug)
	if err != nil {
		h.writeStoreError(w, err)
		return
	}
	switch r.Method {
	case http.MethodPut:
		if !auth.CanManageNamespace(ns, caller) {
			writeJSONError(w, http.StatusForbidden, "forbidden")
			return
		}
		var req namespacePayload
		if err := decodeJSONBody(w, r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		targetSlug := cleanSlug
		renamed := false
		if trimmed := strings.TrimSpace(req.Slug); trimmed != "" {
			nextSlug, err := slug.ValidateNamespace(trimmed)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			if nextSlug != cleanSlug {
				if !auth.CanManageGlobalNamespaces(caller) {
					writeJSONError(w, http.StatusForbidden, "admin permission required to rename a namespace")
					return
				}
				targetSlug = nextSlug
				renamed = true
			}
		}

		origNS := ns
		nextNS := ns
		if req.DisplayName != "" {
			nextNS.DisplayName = req.DisplayName
		} else if renamed && nextNS.DisplayName == cleanSlug {
			nextNS.DisplayName = targetSlug
		}
		nextNS.Description = req.Description
		if req.ReadPolicy != "" {
			nextNS.ReadPolicy = req.ReadPolicy
		}
		if req.EditPolicy != "" {
			nextNS.EditPolicy = req.EditPolicy
		}
		if req.Allowlist != nil {
			nextNS.Allowlist = req.Allowlist
		}
		if auth.CanManageGlobalNamespaces(caller) && strings.TrimSpace(req.OwnerLogin) != "" {
			nextNS.OwnerLogin = req.OwnerLogin
		}
		nextNS.ShowHealthDots = req.ShowHealthDots

		if !store.ValidateReadPolicy(nextNS.ReadPolicy) {
			h.writeStoreError(w, fmt.Errorf("%w %q", store.ErrInvalidReadPolicy, nextNS.ReadPolicy))
			return
		}
		if !store.ValidateEditPolicy(nextNS.EditPolicy) {
			h.writeStoreError(w, fmt.Errorf("%w %q", store.ErrInvalidEditPolicy, nextNS.EditPolicy))
			return
		}

		if renamed {
			renamedNS, err := h.deps.Store.RenameNamespace(r.Context(), cleanSlug, targetSlug)
			if err != nil {
				h.writeStoreError(w, err)
				return
			}
			nextNS.ID = renamedNS.ID
			nextNS.Slug = renamedNS.Slug
		}

		updated, err := h.deps.Store.UpdateNamespace(r.Context(), nextNS)
		if err != nil {
			if renamed {
				if _, rbErr := h.deps.Store.RenameNamespace(context.Background(), targetSlug, cleanSlug); rbErr != nil {
					h.logger().Printf("rollback namespace rename %q -> %q failed: %v", targetSlug, cleanSlug, rbErr)
				}
			}
			h.writeStoreError(w, err)
			return
		}

		resp := struct {
			adminNamespaceItem
			RenamedFrom string `json:"renamed_from,omitempty"`
			RedirectURL string `json:"redirect_url,omitempty"`
		}{
			adminNamespaceItem: adminNamespaceItem{
				Namespace: updated,
				CanManage: true,
			},
		}

		if renamed {
			resp.RenamedFrom = cleanSlug
			if !h.deps.DevMode && cleanSlug == h.nsSlug {
				resp.RedirectURL = h.namespaceBaseURL(r, targetSlug) + ".admin"
				if h.deps.Manager != nil {
					resp.Status = h.deps.Manager.Status(cleanSlug)
				}
				// Wait deterministically on respWritten so the response is written and
				// flushed before StopNamespace calls http.Server.Shutdown.
				respWritten := make(chan struct{})
				h.clickWG.Add(1)
				go func() {
					defer h.clickWG.Done()
					<-respWritten
					if err := h.moveNamespaceRuntime(cleanSlug, targetSlug); err != nil {
						h.logger().Printf("active namespace rename %q -> %q failed: %v", cleanSlug, targetSlug, err)
						h.rollbackNamespaceDB(targetSlug, origNS)
					}
				}()
				writeJSON(w, http.StatusOK, resp)
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				close(respWritten)
				return
			}
			if err := h.moveNamespaceRuntime(cleanSlug, targetSlug); err != nil {
				h.logger().Printf("namespace rename %q -> %q failed: %v", cleanSlug, targetSlug, err)
				h.rollbackNamespaceDB(targetSlug, origNS)
				writeJSONError(w, http.StatusInternalServerError, "failed to move namespace runtime")
				return
			}
		}

		if h.deps.Manager != nil {
			resp.Status = h.deps.Manager.Status(updated.Slug)
		}
		writeJSON(w, http.StatusOK, resp)

	case http.MethodDelete:
		if !auth.CanManageGlobalNamespaces(caller) {
			writeJSONError(w, http.StatusForbidden, "admin permission required")
			return
		}
		if h.deps.Manager != nil {
			if err := h.deps.Manager.StopNamespace(cleanSlug); err != nil {
				h.logger().Printf("stop namespace %q before delete failed: %v", cleanSlug, err)
			}
		}
		if err := h.deps.Store.DeleteNamespace(r.Context(), cleanSlug); err != nil {
			h.writeStoreError(w, err)
			return
		}
		h.pruneHealthCache(r.Context())
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})

	default:
		writeMethodNotAllowed(w, "PUT, DELETE")
	}
}

func (h *Handler) moveNamespaceRuntime(oldSlug, newSlug string) error {
	if h.deps.Manager != nil {
		if err := h.deps.Manager.StopNamespace(oldSlug); err != nil {
			return fmt.Errorf("stop %s: %w", oldSlug, err)
		}
	}

	movedDir := false
	var oldDir, newDir string
	if h.deps.DataDir != "" {
		oldDir = filepath.Join(h.deps.DataDir, "tsnet", oldSlug)
		newDir = filepath.Join(h.deps.DataDir, "tsnet", newSlug)
		_, statErr := os.Stat(oldDir)
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			h.tryStartNamespace(oldSlug)
			return fmt.Errorf("stat %s: %w", oldDir, statErr)
		}
		if statErr == nil {
			if _, dstErr := os.Stat(newDir); dstErr == nil {
				h.tryStartNamespace(oldSlug)
				return fmt.Errorf("target state directory %s already exists", newDir)
			} else if !errors.Is(dstErr, os.ErrNotExist) {
				h.tryStartNamespace(oldSlug)
				return fmt.Errorf("stat target %s: %w", newDir, dstErr)
			}
			if err := os.Rename(oldDir, newDir); err != nil {
				h.tryStartNamespace(oldSlug)
				return fmt.Errorf("rename state dir %s -> %s: %w", oldDir, newDir, err)
			}
			movedDir = true
		}
	}

	if h.deps.Manager != nil {
		if err := h.deps.Manager.StartNamespace(context.Background(), newSlug); err != nil {
			if movedDir {
				if rbErr := os.Rename(newDir, oldDir); rbErr != nil {
					h.logger().Printf("rollback state dir %q -> %q failed: %v", newDir, oldDir, rbErr)
				}
			}
			h.tryStartNamespace(oldSlug)
			return fmt.Errorf("start %s: %w", newSlug, err)
		}
	}
	return nil
}

func (h *Handler) tryStartNamespace(nsSlug string) {
	if h.deps.Manager == nil {
		return
	}
	if err := h.deps.Manager.StartNamespace(context.Background(), nsSlug); err != nil {
		h.logger().Printf("restart namespace %q after rollback failed: %v", nsSlug, err)
	}
}

func (h *Handler) rollbackNamespaceDB(currentSlug string, orig store.Namespace) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := h.deps.Store.RenameNamespace(ctx, currentSlug, orig.Slug); err != nil {
		h.logger().Printf("rollback namespace rename %q -> %q failed: %v", currentSlug, orig.Slug, err)
		return
	}
	if _, err := h.deps.Store.UpdateNamespace(ctx, orig); err != nil {
		h.logger().Printf("rollback namespace metadata %q failed: %v", orig.Slug, err)
	}
}

func (h *Handler) handleShortLink(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeMethodNotAllowed(w, "GET, HEAD")
		return
	}
	caller, ok := h.resolveCaller(w, r, true)
	if !ok {
		return
	}
	ns, err := h.currentNamespace(r.Context())
	if err != nil {
		h.renderError(w, http.StatusNotFound, "Namespace not found", fmt.Sprintf("Namespace %q is not configured.", h.nsSlug))
		return
	}
	if !auth.CanRead(ns, caller) {
		h.renderError(w, http.StatusForbidden, "Access denied", fmt.Sprintf("You do not have permission to use %s links.", ns.Slug))
		return
	}

	rawTrimmed := strings.Trim(r.URL.Path, "/")
	if rawTrimmed == "" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	// Reject malformed or reserved short paths cleanly.
	if _, err := slug.NormalizeShortPath(rawTrimmed); err != nil {
		h.renderError(w, http.StatusNotFound, "Not found", "That short link path is invalid or reserved.")
		return
	}

	// 1. Exact path match.
	if link, err := h.deps.Store.GetLinkByPath(r.Context(), ns.ID, rawTrimmed); err == nil {
		h.dispatchLink(w, r, link, "")
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		h.renderError(w, http.StatusInternalServerError, "Database error", "Could not resolve short link.")
		return
	}

	// 2. Prefix match for allow_path_append (longest prefix first), preserving rest case.
	segments := strings.Split(rawTrimmed, "/")
	for i := len(segments) - 1; i >= 1; i-- {
		prefix := strings.Join(segments[:i], "/")
		rest := strings.Join(segments[i:], "/")
		link, err := h.deps.Store.GetLinkByPath(r.Context(), ns.ID, prefix)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			h.renderError(w, http.StatusInternalServerError, "Database error", "Could not resolve short link.")
			return
		}
		if !link.AllowPathAppend {
			h.renderError(w, http.StatusNotFound, "Link path not enabled",
				fmt.Sprintf("%s/%s does not allow extra path segments.", ns.Slug, link.ShortPath))
			return
		}
		h.dispatchLink(w, r, link, rest)
		return
	}

	// 3. Unknown short path: offer creation form to editors, clean 404 to readers.
	normalized, _ := slug.NormalizeShortPath(rawTrimmed)
	if auth.CanEdit(ns, caller) {
		h.renderTemplate(w, http.StatusNotFound, "create_missing.html", struct {
			Namespace store.Namespace
			ShortPath string
			BaseURL   string
		}{
			Namespace: ns,
			ShortPath: normalized,
			BaseURL:   h.baseDisplayPrefix(r),
		})
		return
	}
	h.renderError(w, http.StatusNotFound, "Short link not found",
		fmt.Sprintf("No link exists at %s/%s.", ns.Slug, normalized))
}

func (h *Handler) dispatchLink(w http.ResponseWriter, r *http.Request, link store.Link, rest string) {
	finalURL, err := proxy.JoinTargetURL(link.TargetURL, rest)
	if err != nil {
		h.renderError(w, http.StatusBadRequest, "Invalid target URL", "This link's target URL is not allowed.")
		return
	}
	// Preserve incoming query parameters on redirect.
	if r.URL.RawQuery != "" {
		if finalURL.RawQuery == "" {
			finalURL.RawQuery = r.URL.RawQuery
		} else {
			finalURL.RawQuery = finalURL.RawQuery + "&" + r.URL.RawQuery
		}
	}

	h.recordClickAsync(link.ID)

	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, finalURL.String(), http.StatusFound)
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

func (h *Handler) recordClickAsync(linkID int64) {
	h.clickWG.Add(1)
	go func() {
		defer h.clickWG.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = h.deps.Store.RecordClick(ctx, linkID)
	}()
}

func (h *Handler) baseDisplayPrefix(r *http.Request) string {
	if h.deps.DevMode && r.Host != "" {
		return r.Host
	}
	return h.nsSlug
}

func (h *Handler) renderTemplate(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := h.templates.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (h *Handler) renderError(w http.ResponseWriter, status int, title, message string) {
	h.renderTemplate(w, status, "error.html", struct {
		Status    int
		Title     string
		Message   string
		Namespace string
	}{
		Status:    status,
		Title:     title,
		Message:   message,
		Namespace: h.nsSlug,
	})
}

type linkPayload struct {
	ShortPath       string   `json:"short_path"`
	TargetURL       string   `json:"target_url"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	Tags            []string `json:"tags"`
	AllowPathAppend bool     `json:"allow_path_append"`
}

type namespacePayload struct {
	Slug           string   `json:"slug"`
	DisplayName    string   `json:"display_name"`
	Description    string   `json:"description"`
	OwnerLogin     string   `json:"owner_login"`
	ReadPolicy     string   `json:"read_policy"`
	EditPolicy     string   `json:"edit_policy"`
	Allowlist      []string `json:"allowlist"`
	ShowHealthDots bool     `json:"show_health_dots"`
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeMethodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
}

func (h *Handler) writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, "resource not found")
	case errors.Is(err, store.ErrConflict):
		writeJSONError(w, http.StatusConflict, "resource already exists")
	case errors.Is(err, store.ErrInvalidReadPolicy),
		errors.Is(err, store.ErrInvalidEditPolicy),
		errors.Is(err, store.ErrInvalidLinkMode),
		errors.Is(err, slug.ErrInvalidNamespace),
		errors.Is(err, slug.ErrReservedNamespace),
		errors.Is(err, slug.ErrInvalidShortPath),
		errors.Is(err, slug.ErrReservedShortPath),
		errors.Is(err, slug.ErrInvalidTargetURL):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	default:
		h.logger().Printf("store error: %v", err)
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
	}
}

func matchesQuery(l store.Link, q string) bool {
	return strings.Contains(strings.ToLower(l.ShortPath), q) ||
		strings.Contains(strings.ToLower(l.TargetURL), q) ||
		strings.Contains(strings.ToLower(l.Title), q) ||
		strings.Contains(strings.ToLower(l.Description), q) ||
		hasTagSubstring(l.Tags, q)
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, want) {
			return true
		}
	}
	return false
}

func hasTagSubstring(tags []string, q string) bool {
	for _, t := range tags {
		if strings.Contains(strings.ToLower(t), q) {
			return true
		}
	}
	return false
}

// marshalSafeJSON escapes sequences that could prematurely close an inline script tag.
func marshalSafeJSON(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	b = bytes.ReplaceAll(b, []byte("</"), []byte("<\\/"))
	b = bytes.ReplaceAll(b, []byte("\u2028"), []byte("\\u2028"))
	b = bytes.ReplaceAll(b, []byte("\u2029"), []byte("\\u2029"))
	return b, nil
}
