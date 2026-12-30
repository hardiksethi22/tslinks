package web

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/health"
	"github.com/hardiksethi22/tslinks/internal/store"
)

func TestDeleteAndUpdateLinkPruneHealthCache(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "prune.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ns, err := st.CreateNamespace(ctx, store.Namespace{
		Slug:           "homelab",
		DisplayName:    "Homelab",
		OwnerLogin:     "alice@example.com",
		ShowHealthDots: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	l1, err := st.CreateLink(ctx, store.Link{NamespaceID: ns.ID, ShortPath: "one", TargetURL: "http://127.0.0.1:9001"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateLink(ctx, store.Link{NamespaceID: ns.ID, ShortPath: "two", TargetURL: "http://127.0.0.1:9002"}); err != nil {
		t.Fatal(err)
	}

	checker := health.NewChecker(nil, time.Minute, time.Second)
	checker.Check(ctx, "http://127.0.0.1:9001")
	checker.Check(ctx, "http://127.0.0.1:9002")
	if checker.Len() != 2 {
		t.Fatalf("expected 2 cached health entries, got %d", checker.Len())
	}

	h := NewHandler("homelab", Deps{
		Store:    st,
		Resolver: auth.StaticResolver{Identity: auth.Identity{Login: "alice@example.com", IsAdmin: true}},
		Health:   checker,
	})

	req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("http://homelab/.api/links/%d", l1.ID), nil)
	req.Header.Set(csrfHeaderName, "1")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE link = %d (%s)", rr.Code, rr.Body.String())
	}

	if _, ok := checker.Get("http://127.0.0.1:9001"); ok {
		t.Fatal("deleted link URL stayed in health cache")
	}
	if _, ok := checker.Get("http://127.0.0.1:9002"); !ok {
		t.Fatal("active link URL was unexpectedly pruned from health cache")
	}

	// Updating a link's URL prunes the superseded target URL from the health cache.
	updateReq := httptest.NewRequest(
		http.MethodPut,
		fmt.Sprintf("http://homelab/.api/links/%d", l2ID(t, ctx, st, ns.ID)),
		bytes.NewBufferString(`{"short_path":"two","target_url":"http://127.0.0.1:9003"}`),
	)
	updateReq.Header.Set(csrfHeaderName, "1")
	updateRR := httptest.NewRecorder()
	h.ServeHTTP(updateRR, updateReq)
	if updateRR.Code != http.StatusOK {
		t.Fatalf("PUT link = %d (%s)", updateRR.Code, updateRR.Body.String())
	}
	if _, ok := checker.Get("http://127.0.0.1:9002"); ok {
		t.Fatal("superseded target URL stayed in health cache after PUT update")
	}
}

func l2ID(t *testing.T, ctx context.Context, st *store.Store, nsID int64) int64 {
	t.Helper()
	l, err := st.GetLinkByPath(ctx, nsID, "two")
	if err != nil {
		t.Fatal(err)
	}
	return l.ID
}
