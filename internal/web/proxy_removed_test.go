package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/store"
)

func TestLinksAPIRejectsRemovedProxyMode(t *testing.T) {
	admin := auth.Identity{Login: "alice@example.com", DisplayName: "Alice", IsAdmin: true}
	h, st, _ := setupTestServer(t, store.ReadPolicyTailnet, store.EditPolicyOwnerOnly, admin)

	// POST /.api/links with mode=proxy must be rejected.
	req := httptest.NewRequest(http.MethodPost, "http://homelab/.api/links", strings.NewReader(`{"short_path":"p","target_url":"http://127.0.0.1:8080","mode":"proxy"}`))
	req.Header.Set("X-TSLinks-Request", "1")
	req.Header.Set("Origin", "http://homelab")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("POST /.api/links with mode=proxy returned %d (body=%s), want 400", rr.Code, rr.Body.String())
	}

	// Import of legacy record with mode=proxy must only store redirect (and export must omit mode).
	impReq := httptest.NewRequest(http.MethodPost, "http://homelab/.api/import", strings.NewReader(`{"Short":"legacy","Long":"https://example.com","mode":"proxy"}`))
	impReq.Header.Set("X-TSLinks-Request", "1")
	impReq.Header.Set("Origin", "http://homelab")
	impRR := httptest.NewRecorder()
	h.ServeHTTP(impRR, impReq)
	if impRR.Code != http.StatusOK {
		t.Fatalf("import legacy returned %d (body=%s), want 200", impRR.Code, impRR.Body.String())
	}
	ns, _ := st.GetNamespaceBySlug(context.Background(), "homelab")
	got, err := st.GetLinkByPath(context.Background(), ns.ID, "legacy")
	if err != nil {
		t.Fatalf("GetLinkByPath(legacy): %v", err)
	}
	if got.Mode != store.ModeRedirect {
		t.Fatalf("imported legacy link mode = %q, want redirect", got.Mode)
	}

	expRR := httptest.NewRecorder()
	h.ServeHTTP(expRR, httptest.NewRequest(http.MethodGet, "http://homelab/.api/export", nil))
	if strings.Contains(expRR.Body.String(), `"mode"`) {
		t.Fatalf("export unexpectedly included mode field: %s", expRR.Body.String())
	}
}
