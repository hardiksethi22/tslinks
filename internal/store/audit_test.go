package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditLogAppendOnlyAndTransactionalRollback(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "tslinks.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	ns, err := st.CreateNamespaceWithAudit(ctx, Namespace{
		Slug:       "lab",
		OwnerLogin: "owner@example.com",
	}, "admin@example.com")
	if err != nil {
		t.Fatalf("CreateNamespaceWithAudit: %v", err)
	}

	link, err := st.CreateLinkWithAudit(ctx, Link{
		NamespaceID: ns.ID,
		ShortPath:   "docs",
		TargetURL:   "https://example.com/v1",
		Mode:        ModeRedirect,
	}, ns.Slug, "owner@example.com")
	if err != nil {
		t.Fatalf("CreateLinkWithAudit: %v", err)
	}

	link.TargetURL = "https://example.com/v2"
	if _, err := st.UpdateLinkWithAudit(ctx, link, ns.Slug, "owner@example.com"); err != nil {
		t.Fatalf("UpdateLinkWithAudit: %v", err)
	}

	// Append-only triggers reject UPDATE and DELETE on audit_log.
	if _, err := st.db.ExecContext(ctx, `UPDATE audit_log SET actor = 'mallory' WHERE id = 1`); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("expected append-only error on UPDATE, got %v", err)
	}
	if _, err := st.db.ExecContext(ctx, `DELETE FROM audit_log WHERE id = 1`); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("expected append-only error on DELETE, got %v", err)
	}

	// Forced audit_log insert failure rolls back the link mutation atomically.
	if _, err := st.db.ExecContext(ctx, `
		CREATE TRIGGER fail_audit_test BEFORE INSERT ON audit_log
		BEGIN SELECT RAISE(ABORT, 'simulated audit failure'); END;
	`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	_, err = st.CreateLinkWithAudit(ctx, Link{
		NamespaceID: ns.ID,
		ShortPath:   "rolledback",
		TargetURL:   "https://example.com/no",
		Mode:        ModeRedirect,
	}, ns.Slug, "owner@example.com")
	if err == nil || !strings.Contains(err.Error(), "simulated audit failure") {
		t.Fatalf("expected simulated audit failure, got %v", err)
	}
	if _, err := st.GetLinkByPath(ctx, ns.ID, "rolledback"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("link mutation must roll back when audit insert fails, got err=%v", err)
	}
	if _, err := st.db.ExecContext(ctx, `DROP TRIGGER fail_audit_test`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}

	// Deleting the namespace preserves its audit history via namespace_slug snapshot.
	if err := st.DeleteNamespaceWithAudit(ctx, ns.Slug, "admin@example.com"); err != nil {
		t.Fatalf("DeleteNamespaceWithAudit: %v", err)
	}
	entries, err := st.ListAudit(ctx, "lab", 20)
	if err != nil {
		t.Fatalf("ListAudit: %v", err)
	}
	if len(entries) != 4 {
		t.Fatalf("expected 4 preserved audit rows (ns.create, link.create, link.update, ns.delete), got %d", len(entries))
	}
	if entries[0].Action != "namespace.delete" || entries[2].Action != "link.create" {
		t.Fatalf("unexpected audit ordering/actions: %+v", entries)
	}
	if !strings.Contains(entries[1].BeforeJSON, "example.com/v1") || !strings.Contains(entries[1].AfterJSON, "example.com/v2") {
		t.Fatalf("expected before/after URLs in update entry: before=%s after=%s", entries[1].BeforeJSON, entries[1].AfterJSON)
	}
}
