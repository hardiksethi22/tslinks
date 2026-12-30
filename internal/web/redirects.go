package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/proxy"
	"github.com/hardiksethi22/tslinks/internal/slug"
	"github.com/hardiksethi22/tslinks/internal/store"
)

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

func (h *Handler) recordClickAsync(linkID int64) {
	h.clickWG.Add(1)
	go func() {
		defer h.clickWG.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = h.deps.Store.RecordClick(ctx, linkID)
	}()
}
