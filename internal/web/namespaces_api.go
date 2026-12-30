package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/slug"
	"github.com/hardiksethi22/tslinks/internal/store"
	"github.com/hardiksethi22/tslinks/internal/tsnetmgr"
)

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
				h.renameWG.Add(1)
				go func() {
					defer h.renameWG.Done()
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
