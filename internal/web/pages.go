package web

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strings"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/brand"
	"github.com/hardiksethi22/tslinks/internal/health"
	"github.com/hardiksethi22/tslinks/internal/store"
	"github.com/hardiksethi22/tslinks/internal/tsnetmgr"
)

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
