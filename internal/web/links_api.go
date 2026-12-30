package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/health"
	"github.com/hardiksethi22/tslinks/internal/store"
)

type linkPayload struct {
	ShortPath       string   `json:"short_path"`
	TargetURL       string   `json:"target_url"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	Tags            []string `json:"tags"`
	AllowPathAppend bool     `json:"allow_path_append"`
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
		created, err := h.deps.Store.CreateLinkWithAudit(r.Context(), store.Link{
			NamespaceID:     ns.ID,
			ShortPath:       req.ShortPath,
			TargetURL:       req.TargetURL,
			Title:           req.Title,
			Description:     req.Description,
			Tags:            req.Tags,
			AllowPathAppend: req.AllowPathAppend,
			CreatedBy:       caller.Login,
			UpdatedBy:       caller.Login,
		}, ns.Slug, caller.Login)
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
		updated, err := h.deps.Store.UpdateLinkWithAudit(r.Context(), store.Link{
			ID:              id,
			NamespaceID:     ns.ID,
			ShortPath:       req.ShortPath,
			TargetURL:       req.TargetURL,
			Title:           req.Title,
			Description:     req.Description,
			Tags:            req.Tags,
			AllowPathAppend: req.AllowPathAppend,
			UpdatedBy:       caller.Login,
		}, ns.Slug, caller.Login)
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
		if err := h.deps.Store.DeleteLinkWithAudit(r.Context(), ns.ID, id, ns.Slug, caller.Login); err != nil {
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
