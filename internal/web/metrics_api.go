package web

import (
	"net/http"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/obs"
)

// handleAPIMetrics exposes low-cardinality operational metrics strictly to global admins.
// Single-namespace owners and regular members receive 403 because metrics aggregate across
// all namespaces served by this binary.
func (h *Handler) handleAPIMetrics(w http.ResponseWriter, r *http.Request, caller auth.Identity) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, "GET")
		return
	}
	if !auth.CanManageGlobalNamespaces(caller) {
		writeJSONError(w, http.StatusForbidden, "global admin required")
		return
	}

	var q obs.QueueStats
	if h.deps.QueueStats != nil {
		q = h.deps.QueueStats()
	}
	var hs obs.HealthStats
	if h.deps.Health != nil {
		hs.ProbesTotal, hs.ProbeErrors = h.deps.Health.Stats()
	}
	writeJSON(w, http.StatusOK, h.deps.Metrics.Snapshot(q, hs))
}
