package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/store"
)

func TestAuditAPIScopingAndMutations(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "tslinks.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	nsA, _ := st.EnsureNamespace(ctx, "alpha", "owner-a@example.com")
	_, _ = st.EnsureNamespace(ctx, "beta", "owner-b@example.com")

	makeH := func(slug string, id auth.Identity) *Handler {
		return NewHandler(slug, Deps{
			Store:    st,
			DevMode:  true,
			Resolver: auth.StaticResolver{Identity: id},
		})
	}

	ownerA := makeH("alpha", auth.Identity{Login: "owner-a@example.com"})
	adminH := makeH("alpha", auth.Identity{Login: "admin@example.com", IsAdmin: true})
	memberH := makeH("alpha", auth.Identity{Login: "member@example.com"})

	// Create link in alpha via API.
	createReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/.api/links", bytes.NewBufferString(`{"short_path":"docs","target_url":"https://example.com/a"}`))
	createReq.Header.Set("X-TSLinks-Request", "1")
	createRec := httptest.NewRecorder()
	ownerA.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST link got %d: %s", createRec.Code, createRec.Body.String())
	}

	// Update namespace policy in beta as admin.
	putNS := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8080/.api/namespaces/beta", bytes.NewBufferString(`{"read_policy":"owner_only","edit_policy":"owner_only"}`))
	putNS.Header.Set("X-TSLinks-Request", "1")
	putNSRec := httptest.NewRecorder()
	adminH.ServeHTTP(putNSRec, putNS)
	if putNSRec.Code != http.StatusOK {
		t.Fatalf("PUT namespace got %d: %s", putNSRec.Code, putNSRec.Body.String())
	}

	// Member denied.
	rec := httptest.NewRecorder()
	memberH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/.api/audit", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("member GET /.api/audit got %d, want 403", rec.Code)
	}

	// Owner A denied cross-namespace audit read.
	rec = httptest.NewRecorder()
	ownerA.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/.api/audit?namespace=beta", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("owner A cross-ns GET /.api/audit got %d, want 403", rec.Code)
	}

	// Owner A sees alpha entries only.
	rec = httptest.NewRecorder()
	ownerA.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/.api/audit", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("owner A GET /.api/audit got %d: %s", rec.Code, rec.Body.String())
	}
	var ownerResp struct {
		Entries []store.AuditEntry `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ownerResp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(ownerResp.Entries) != 1 || ownerResp.Entries[0].NamespaceSlug != nsA.Slug {
		t.Fatalf("expected 1 alpha entry, got %+v", ownerResp.Entries)
	}

	// Global admin sees both alpha link.create and beta namespace.update.
	rec = httptest.NewRecorder()
	adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/.api/audit", nil))
	var adminResp struct {
		Entries []store.AuditEntry `json:"entries"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &adminResp)
	if len(adminResp.Entries) != 2 {
		t.Fatalf("expected 2 global audit entries, got %+v", adminResp.Entries)
	}
}
