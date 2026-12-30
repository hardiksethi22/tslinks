package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/slug"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestStoreWALMigrationsAndCRUD(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	mode, err := s.JournalMode(ctx)
	if err != nil {
		t.Fatalf("JournalMode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}

	ns, err := s.CreateNamespace(ctx, Namespace{
		Slug:           "homelab",
		DisplayName:    "Homelab",
		OwnerLogin:     "Alice@Example.com",
		ReadPolicy:     ReadPolicyTailnet,
		EditPolicy:     EditPolicyOwnerOnly,
		Allowlist:      []string{"Bob@Example.com", "bob@example.com"},
		ShowHealthDots: true,
	})
	if err != nil {
		t.Fatalf("CreateNamespace: %v", err)
	}
	if ns.OwnerLogin != "alice@example.com" || len(ns.Allowlist) != 1 || !ns.ShowHealthDots {
		t.Fatalf("unexpected namespace: %+v", ns)
	}

	if _, err := s.CreateNamespace(ctx, Namespace{Slug: "homelab"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate namespace err = %v, want ErrConflict", err)
	}

	// Reject dangerous URL schemes at the store layer too.
	for _, bad := range []string{"javascript:alert(1)", "data:text/html,hi", "file:///etc/passwd", "vbscript:x"} {
		if _, err := s.CreateLink(ctx, Link{
			NamespaceID: ns.ID,
			ShortPath:   "bad",
			TargetURL:   bad,
		}); !errors.Is(err, slug.ErrInvalidTargetURL) {
			t.Fatalf("CreateLink(%q) err = %v, want ErrInvalidTargetURL", bad, err)
		}
	}

	link, err := s.CreateLink(ctx, Link{
		NamespaceID:     ns.ID,
		ShortPath:       "/Grafana/",
		TargetURL:       "https://grafana.internal",
		Title:           "Grafana",
		Tags:            []string{"ops", "Monitoring", "ops"},
		Mode:            ModeRedirect,
		AllowPathAppend: true,
		CreatedBy:       "alice@example.com",
	})
	if err != nil {
		t.Fatalf("CreateLink: %v", err)
	}
	if link.ShortPath != "grafana" || len(link.Tags) != 2 {
		t.Fatalf("unexpected link: %+v", link)
	}

	if err := s.RecordClick(ctx, link.ID); err != nil {
		t.Fatalf("RecordClick: %v", err)
	}
	if err := s.RecordClick(ctx, link.ID); err != nil {
		t.Fatalf("RecordClick 2: %v", err)
	}

	got, err := s.GetLinkByPath(ctx, ns.ID, "grafana")
	if err != nil {
		t.Fatalf("GetLinkByPath: %v", err)
	}
	if got.ClickCount != 2 || got.LastClickedAt == nil {
		t.Fatalf("click tracking failed: count=%d last=%v", got.ClickCount, got.LastClickedAt)
	}

	got.Title = "Grafana Prod"
	updated, err := s.UpdateLink(ctx, got)
	if err != nil {
		t.Fatalf("UpdateLink: %v", err)
	}
	if updated.Title != "Grafana Prod" {
		t.Fatalf("updated title = %q", updated.Title)
	}

	// Foreign-key ON DELETE CASCADE removes links when namespace is deleted.
	if err := s.DeleteNamespace(ctx, "homelab"); err != nil {
		t.Fatalf("DeleteNamespace: %v", err)
	}
	if _, err := s.GetLinkByID(ctx, ns.ID, link.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("link survived namespace delete: err=%v", err)
	}

	// Settings atomic first-write bootstrap.
	v1, err := s.SetSettingIfUnset(ctx, "admin_login", "first@example.com")
	if err != nil || v1 != "first@example.com" {
		t.Fatalf("SetSettingIfUnset first = (%q, %v)", v1, err)
	}
	v2, err := s.SetSettingIfUnset(ctx, "admin_login", "second@example.com")
	if err != nil || v2 != "first@example.com" {
		t.Fatalf("SetSettingIfUnset second = (%q, %v), want first@example.com", v2, err)
	}
}

func TestRenameNamespacePreservesLinks(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	ns, err := s.CreateNamespace(ctx, Namespace{Slug: "homelab", DisplayName: "Homelab", OwnerLogin: "alice@example.com"})
	if err != nil {
		t.Fatalf("CreateNamespace homelab: %v", err)
	}
	if _, err := s.CreateNamespace(ctx, Namespace{Slug: "personal", DisplayName: "Personal", OwnerLogin: "alice@example.com"}); err != nil {
		t.Fatalf("CreateNamespace personal: %v", err)
	}
	if _, err := s.CreateLink(ctx, Link{NamespaceID: ns.ID, ShortPath: "photos", TargetURL: "http://100.64.0.20:2283"}); err != nil {
		t.Fatalf("CreateLink: %v", err)
	}

	if _, err := s.RenameNamespace(ctx, "homelab", "personal"); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate rename err = %v, want ErrConflict", err)
	}
	if _, err := s.RenameNamespace(ctx, "homelab", "admin"); err == nil {
		t.Fatal("expected reserved slug rename to fail")
	}

	renamed, err := s.RenameNamespace(ctx, "homelab", "lab")
	if err != nil {
		t.Fatalf("RenameNamespace: %v", err)
	}
	if renamed.ID != ns.ID || renamed.Slug != "lab" {
		t.Fatalf("renamed = %+v, want id=%d slug=lab", renamed, ns.ID)
	}
	links, err := s.ListLinks(ctx, renamed.ID)
	if err != nil || len(links) != 1 || links[0].ShortPath != "photos" {
		t.Fatalf("links after rename = (%+v, %v), want photos preserved", links, err)
	}
}

func TestMigration002ConvertsProxyLinksToRedirect(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v1.db")

	db, err := sql.Open("sqlite", buildDSN(dbPath))
	if err != nil {
		t.Fatalf("open v1 db: %v", err)
	}
	v1SQL, err := migrationsFS.ReadFile("migrations/001_init.sql")
	if err != nil {
		_ = db.Close()
		t.Fatalf("read 001_init.sql: %v", err)
	}
	if _, err := db.ExecContext(ctx, string(v1SQL)); err != nil {
		_ = db.Close()
		t.Fatalf("exec 001_init.sql: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (1, '2026-01-01T00:00:00Z')`); err != nil {
		_ = db.Close()
		t.Fatalf("record migration 1: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO namespaces (slug, display_name, owner_login, created_at, updated_at)
		VALUES ('homelab', 'Homelab', 'alice@example.com', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
	`); err != nil {
		_ = db.Close()
		t.Fatalf("seed namespace: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO links (namespace_id, short_path, target_url, mode, click_count, created_at, updated_at)
		VALUES (1, 'app', 'http://100.64.0.10:8080', 'proxy', 7, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
	`); err != nil {
		_ = db.Close()
		t.Fatalf("seed proxy link: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 db: %v", err)
	}

	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open migrated db: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	link, err := s.GetLinkByPath(ctx, 1, "app")
	if err != nil {
		t.Fatalf("GetLinkByPath(app): %v", err)
	}
	if link.Mode != ModeRedirect || link.ClickCount != 7 {
		t.Fatalf("migrated link = %+v, want mode=redirect click_count=7", link)
	}

	if _, err := s.CreateLink(ctx, Link{
		NamespaceID: 1,
		ShortPath:   "badproxy",
		TargetURL:   "https://example.com",
		Mode:        "proxy",
	}); err == nil {
		t.Fatal("expected CreateLink with mode=proxy to fail")
	}

	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO links (namespace_id, short_path, target_url, mode, created_at, updated_at)
		VALUES (1, 'rawproxy', 'https://example.com', 'proxy', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
	`); err == nil {
		t.Fatal("expected SQLite CHECK constraint to reject mode='proxy'")
	}
}
