package store

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func TestStoreCRUDSettingsValidationAndConcurrentClicks(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "cov.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	// EnsureNamespace idempotency & ListNamespaces.
	ns, err := st.EnsureNamespace(ctx, "lab", "owner@example.com")
	if err != nil {
		t.Fatalf("EnsureNamespace: %v", err)
	}
	ns2, err := st.EnsureNamespace(ctx, "lab", "other@example.com")
	if err != nil || ns2.ID != ns.ID || ns2.OwnerLogin != "owner@example.com" {
		t.Fatalf("EnsureNamespace should be idempotent, got %+v err=%v", ns2, err)
	}
	allNS, err := st.ListNamespaces(ctx)
	if err != nil || len(allNS) != 1 {
		t.Fatalf("ListNamespaces: %+v err=%v", allNS, err)
	}

	// UpdateNamespace validation sentinel errors.
	bad := ns
	bad.ReadPolicy = "bogus"
	if _, err := st.UpdateNamespace(ctx, bad); !errors.Is(err, ErrInvalidReadPolicy) {
		t.Fatalf("expected ErrInvalidReadPolicy, got %v", err)
	}
	bad = ns
	bad.EditPolicy = "bogus"
	if _, err := st.UpdateNamespace(ctx, bad); !errors.Is(err, ErrInvalidEditPolicy) {
		t.Fatalf("expected ErrInvalidEditPolicy, got %v", err)
	}
	ns.Description = "Updated"
	ns.ShowHealthDots = true
	if _, err := st.UpdateNamespace(ctx, ns); err != nil {
		t.Fatalf("UpdateNamespace: %v", err)
	}

	// UpsertLink create + update + ErrInvalidLinkMode.
	if _, _, err := st.UpsertLink(ctx, Link{
		NamespaceID: ns.ID,
		ShortPath:   "bad",
		TargetURL:   "https://example.com",
		Mode:        "proxy",
	}); !errors.Is(err, ErrInvalidLinkMode) {
		t.Fatalf("expected ErrInvalidLinkMode, got %v", err)
	}
	saved, created, err := st.UpsertLink(ctx, Link{
		NamespaceID: ns.ID,
		ShortPath:   "docs",
		TargetURL:   "https://example.com/1",
		Mode:        ModeRedirect,
	})
	if err != nil || !created {
		t.Fatalf("UpsertLink create: created=%v err=%v", created, err)
	}
	saved.TargetURL = "https://example.com/2"
	saved2, created2, err := st.UpsertLink(ctx, saved)
	if err != nil || created2 || saved2.TargetURL != "https://example.com/2" {
		t.Fatalf("UpsertLink update: created=%v link=%+v err=%v", created2, saved2, err)
	}

	// Concurrent RecordClick race safety.
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := st.RecordClick(ctx, saved.ID); err != nil {
				t.Errorf("RecordClick: %v", err)
			}
		}()
	}
	wg.Wait()
	after, err := st.GetLinkByID(ctx, ns.ID, saved.ID)
	if err != nil || after.ClickCount != 12 {
		t.Fatalf("expected 12 clicks, got %d (err=%v)", after.ClickCount, err)
	}

	// ListAllTargetURLs, DeleteLink (found + ErrNotFound), and Settings.
	urls, err := st.ListAllTargetURLs(ctx)
	if err != nil {
		t.Fatalf("ListAllTargetURLs: %v", err)
	}
	if _, ok := urls["https://example.com/2"]; !ok {
		t.Fatalf("missing URL in %+v", urls)
	}
	if err := st.DeleteLink(ctx, ns.ID, saved.ID); err != nil {
		t.Fatalf("DeleteLink: %v", err)
	}
	if err := st.DeleteLink(ctx, ns.ID, saved.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound deleting missing link, got %v", err)
	}
	if _, err := st.GetSetting(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing setting, got %v", err)
	}
	if err := st.SetSetting(ctx, "k", "v"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if got, err := st.GetSetting(ctx, "k"); err != nil || got != "v" {
		t.Fatalf("GetSetting: got (%q, %v)", got, err)
	}
}
