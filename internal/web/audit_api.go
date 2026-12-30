package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/store"
)

func (h *Handler) handleAPIAudit(w http.ResponseWriter, r *http.Request, caller auth.Identity) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, "GET")
		return
	}

	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 200 {
			limit = n
		}
	}
	requestedNS := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("namespace")))

	if auth.CanManageGlobalNamespaces(caller) {
		entries, err := h.deps.Store.ListAudit(r.Context(), requestedNS, limit)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "could not load audit log")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
		return
	}

	// Non-admin callers may view audit rows only for namespaces they own.
	targetNS := requestedNS
	if targetNS == "" {
		targetNS = h.nsSlug
	}
	ns, err := h.deps.Store.GetNamespaceBySlug(r.Context(), targetNS)
	if err != nil {
		if err == store.ErrNotFound {
			writeJSONError(w, http.StatusForbidden, "forbidden")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "could not verify namespace access")
		return
	}
	if !auth.CanManageNamespace(ns, caller) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	entries, err := h.deps.Store.ListAudit(r.Context(), ns.Slug, limit)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not load audit log")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}
