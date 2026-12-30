package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hardiksethi22/tslinks/internal/slug"
)

// AuditEntry records a single append-only link or namespace/policy mutation.
type AuditEntry struct {
	ID            int64  `json:"id"`
	Actor         string `json:"actor"`
	Action        string `json:"action"`
	ResourceType  string `json:"resource_type"`
	ResourceID    string `json:"resource_id"`
	NamespaceSlug string `json:"namespace_slug"`
	BeforeJSON    string `json:"before_json,omitempty"`
	AfterJSON     string `json:"after_json,omitempty"`
	CreatedAt     string `json:"created_at"`
}

func insertAuditTx(ctx context.Context, tx *sql.Tx, entry AuditEntry) error {
	actor := strings.ToLower(strings.TrimSpace(entry.Actor))
	if actor == "" {
		actor = "system"
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO audit_log (
			actor, action, resource_type, resource_id, namespace_slug,
			before_json, after_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, actor, entry.Action, entry.ResourceType, entry.ResourceID, entry.NamespaceSlug,
		entry.BeforeJSON, entry.AfterJSON, nowRFC3339())
	return err
}

func marshalAuditSnapshot(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ListAudit returns newest-first audit rows. When namespaceSlug is non-empty,
// only rows matching that namespace snapshot are returned.
func (s *Store) ListAudit(ctx context.Context, namespaceSlug string, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var (
		rows *sql.Rows
		err  error
	)
	if clean := strings.TrimSpace(strings.ToLower(namespaceSlug)); clean != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, actor, action, resource_type, resource_id, namespace_slug,
			       before_json, after_json, created_at
			FROM audit_log
			WHERE namespace_slug = ?
			ORDER BY id DESC
			LIMIT ?
		`, clean, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, actor, action, resource_type, resource_id, namespace_slug,
			       before_json, after_json, created_at
			FROM audit_log
			ORDER BY id DESC
			LIMIT ?
		`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AuditEntry, 0)
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.Actor, &e.Action, &e.ResourceType, &e.ResourceID,
			&e.NamespaceSlug, &e.BeforeJSON, &e.AfterJSON, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func getLinkByIDTx(ctx context.Context, tx *sql.Tx, namespaceID, id int64) (Link, error) {
	row := tx.QueryRowContext(ctx, `
		SELECT id, namespace_id, short_path, target_url, title, description,
		       tags_json, mode, allow_path_append, click_count, last_clicked_at,
		       created_by, updated_by, created_at, updated_at
		FROM links WHERE namespace_id = ? AND id = ?
	`, namespaceID, id)
	return scanLink(row)
}

func getLinkByPathTx(ctx context.Context, tx *sql.Tx, namespaceID int64, shortPath string) (Link, error) {
	normalized, err := slug.NormalizeShortPath(shortPath)
	if err != nil {
		return Link{}, ErrNotFound
	}
	row := tx.QueryRowContext(ctx, `
		SELECT id, namespace_id, short_path, target_url, title, description,
		       tags_json, mode, allow_path_append, click_count, last_clicked_at,
		       created_by, updated_by, created_at, updated_at
		FROM links WHERE namespace_id = ? AND short_path = ?
	`, namespaceID, normalized)
	return scanLink(row)
}

func getNamespaceBySlugTx(ctx context.Context, tx *sql.Tx, rawSlug string) (Namespace, error) {
	row := tx.QueryRowContext(ctx, `
		SELECT id, slug, display_name, description, owner_login,
		       read_policy, edit_policy, allowlist_json, show_health_dots,
		       created_at, updated_at
		FROM namespaces WHERE slug = ?
	`, rawSlug)
	return scanNamespace(row)
}

// CreateLinkWithAudit inserts a link and its audit_log entry in one transaction.
func (s *Store) CreateLinkWithAudit(ctx context.Context, link Link, nsSlug, actor string) (Link, error) {
	if err := normalizeLinkFields(&link); err != nil {
		return Link{}, err
	}
	tagsJSON, err := json.Marshal(link.Tags)
	if err != nil {
		return Link{}, err
	}
	now := nowRFC3339()
	createdAt := now
	if !link.CreatedAt.IsZero() {
		createdAt = link.CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	updatedAt := now
	if !link.UpdatedAt.IsZero() {
		updatedAt = link.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Link{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT INTO links (
			namespace_id, short_path, target_url, title, description,
			tags_json, mode, allow_path_append, click_count,
			created_by, updated_by, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, link.NamespaceID, link.ShortPath, link.TargetURL, link.Title, link.Description,
		string(tagsJSON), link.Mode, boolToInt(link.AllowPathAppend), link.ClickCount,
		link.CreatedBy, link.UpdatedBy, createdAt, updatedAt)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return Link{}, fmt.Errorf("short path %q: %w", link.ShortPath, ErrConflict)
		}
		return Link{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Link{}, err
	}
	created, err := getLinkByIDTx(ctx, tx, link.NamespaceID, id)
	if err != nil {
		return Link{}, err
	}
	afterJSON, err := marshalAuditSnapshot(created)
	if err != nil {
		return Link{}, err
	}
	if err := insertAuditTx(ctx, tx, AuditEntry{
		Actor:         actor,
		Action:        "link.create",
		ResourceType:  "link",
		ResourceID:    strconv.FormatInt(created.ID, 10),
		NamespaceSlug: nsSlug,
		AfterJSON:     afterJSON,
	}); err != nil {
		return Link{}, err
	}
	if err := tx.Commit(); err != nil {
		return Link{}, err
	}
	return created, nil
}

// UpdateLinkWithAudit updates a link and writes before/after audit snapshots in one transaction.
func (s *Store) UpdateLinkWithAudit(ctx context.Context, link Link, nsSlug, actor string) (Link, error) {
	if err := normalizeLinkFields(&link); err != nil {
		return Link{}, err
	}
	tagsJSON, err := json.Marshal(link.Tags)
	if err != nil {
		return Link{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Link{}, err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getLinkByIDTx(ctx, tx, link.NamespaceID, link.ID)
	if err != nil {
		return Link{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE links
		SET short_path = ?, target_url = ?, title = ?, description = ?,
		    tags_json = ?, mode = ?, allow_path_append = ?,
		    updated_by = ?, updated_at = ?
		WHERE namespace_id = ? AND id = ?
	`, link.ShortPath, link.TargetURL, link.Title, link.Description,
		string(tagsJSON), link.Mode, boolToInt(link.AllowPathAppend),
		link.UpdatedBy, nowRFC3339(), link.NamespaceID, link.ID); err != nil {
		if isUniqueConstraintErr(err) {
			return Link{}, fmt.Errorf("short path %q: %w", link.ShortPath, ErrConflict)
		}
		return Link{}, err
	}
	after, err := getLinkByIDTx(ctx, tx, link.NamespaceID, link.ID)
	if err != nil {
		return Link{}, err
	}
	beforeJSON, err := marshalAuditSnapshot(before)
	if err != nil {
		return Link{}, err
	}
	afterJSON, err := marshalAuditSnapshot(after)
	if err != nil {
		return Link{}, err
	}
	if err := insertAuditTx(ctx, tx, AuditEntry{
		Actor:         actor,
		Action:        "link.update",
		ResourceType:  "link",
		ResourceID:    strconv.FormatInt(after.ID, 10),
		NamespaceSlug: nsSlug,
		BeforeJSON:    beforeJSON,
		AfterJSON:     afterJSON,
	}); err != nil {
		return Link{}, err
	}
	if err := tx.Commit(); err != nil {
		return Link{}, err
	}
	return after, nil
}

// DeleteLinkWithAudit deletes a link and records its before snapshot in one transaction.
func (s *Store) DeleteLinkWithAudit(ctx context.Context, namespaceID, id int64, nsSlug, actor string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getLinkByIDTx(ctx, tx, namespaceID, id)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM links WHERE namespace_id = ? AND id = ?`, namespaceID, id); err != nil {
		return err
	}
	beforeJSON, err := marshalAuditSnapshot(before)
	if err != nil {
		return err
	}
	if err := insertAuditTx(ctx, tx, AuditEntry{
		Actor:         actor,
		Action:        "link.delete",
		ResourceType:  "link",
		ResourceID:    strconv.FormatInt(before.ID, 10),
		NamespaceSlug: nsSlug,
		BeforeJSON:    beforeJSON,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// UpsertLinkWithAudit atomically creates or updates a link (for imports) and appends an audit row.
func (s *Store) UpsertLinkWithAudit(ctx context.Context, link Link, nsSlug, actor string) (saved Link, created bool, err error) {
	if err := normalizeLinkFields(&link); err != nil {
		return Link{}, false, err
	}
	tagsJSON, err := json.Marshal(link.Tags)
	if err != nil {
		return Link{}, false, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Link{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := getLinkByPathTx(ctx, tx, link.NamespaceID, link.ShortPath)
	if errors.Is(err, ErrNotFound) {
		now := nowRFC3339()
		createdAt := now
		if !link.CreatedAt.IsZero() {
			createdAt = link.CreatedAt.UTC().Format(time.RFC3339Nano)
		}
		updatedAt := now
		if !link.UpdatedAt.IsZero() {
			updatedAt = link.UpdatedAt.UTC().Format(time.RFC3339Nano)
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO links (
				namespace_id, short_path, target_url, title, description,
				tags_json, mode, allow_path_append, click_count,
				created_by, updated_by, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, link.NamespaceID, link.ShortPath, link.TargetURL, link.Title, link.Description,
			string(tagsJSON), link.Mode, boolToInt(link.AllowPathAppend), link.ClickCount,
			link.CreatedBy, link.UpdatedBy, createdAt, updatedAt)
		if err != nil {
			if isUniqueConstraintErr(err) {
				return Link{}, false, fmt.Errorf("short path %q: %w", link.ShortPath, ErrConflict)
			}
			return Link{}, false, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return Link{}, false, err
		}
		saved, err = getLinkByIDTx(ctx, tx, link.NamespaceID, id)
		if err != nil {
			return Link{}, false, err
		}
		afterJSON, err := marshalAuditSnapshot(saved)
		if err != nil {
			return Link{}, false, err
		}
		if err := insertAuditTx(ctx, tx, AuditEntry{
			Actor:         actor,
			Action:        "link.import_create",
			ResourceType:  "link",
			ResourceID:    strconv.FormatInt(saved.ID, 10),
			NamespaceSlug: nsSlug,
			AfterJSON:     afterJSON,
		}); err != nil {
			return Link{}, false, err
		}
		if err := tx.Commit(); err != nil {
			return Link{}, false, err
		}
		return saved, true, nil
	}
	if err != nil {
		return Link{}, false, err
	}

	if link.UpdatedBy == "" {
		link.UpdatedBy = existing.UpdatedBy
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE links
		SET short_path = ?, target_url = ?, title = ?, description = ?,
		    tags_json = ?, mode = ?, allow_path_append = ?,
		    updated_by = ?, updated_at = ?
		WHERE namespace_id = ? AND id = ?
	`, link.ShortPath, link.TargetURL, link.Title, link.Description,
		string(tagsJSON), link.Mode, boolToInt(link.AllowPathAppend),
		link.UpdatedBy, nowRFC3339(), link.NamespaceID, existing.ID); err != nil {
		return Link{}, false, err
	}
	saved, err = getLinkByIDTx(ctx, tx, link.NamespaceID, existing.ID)
	if err != nil {
		return Link{}, false, err
	}
	beforeJSON, err := marshalAuditSnapshot(existing)
	if err != nil {
		return Link{}, false, err
	}
	afterJSON, err := marshalAuditSnapshot(saved)
	if err != nil {
		return Link{}, false, err
	}
	if err := insertAuditTx(ctx, tx, AuditEntry{
		Actor:         actor,
		Action:        "link.import_update",
		ResourceType:  "link",
		ResourceID:    strconv.FormatInt(saved.ID, 10),
		NamespaceSlug: nsSlug,
		BeforeJSON:    beforeJSON,
		AfterJSON:     afterJSON,
	}); err != nil {
		return Link{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Link{}, false, err
	}
	return saved, false, nil
}

// CreateNamespaceWithAudit creates a namespace and logs namespace.create in one transaction.
func (s *Store) CreateNamespaceWithAudit(ctx context.Context, ns Namespace, actor string) (Namespace, error) {
	cleanSlug, err := slug.ValidateNamespace(ns.Slug)
	if err != nil {
		return Namespace{}, err
	}
	ns.Slug = cleanSlug
	if strings.TrimSpace(ns.DisplayName) == "" {
		ns.DisplayName = cleanSlug
	}
	if ns.ReadPolicy == "" {
		ns.ReadPolicy = ReadPolicyTailnet
	}
	if ns.EditPolicy == "" {
		ns.EditPolicy = EditPolicyOwnerOnly
	}
	if !ValidateReadPolicy(ns.ReadPolicy) {
		return Namespace{}, fmt.Errorf("%w %q", ErrInvalidReadPolicy, ns.ReadPolicy)
	}
	if !ValidateEditPolicy(ns.EditPolicy) {
		return Namespace{}, fmt.Errorf("%w %q", ErrInvalidEditPolicy, ns.EditPolicy)
	}
	ns.OwnerLogin = strings.ToLower(strings.TrimSpace(ns.OwnerLogin))
	ns.Allowlist = normalizeStringList(ns.Allowlist)
	allowJSON, err := json.Marshal(ns.Allowlist)
	if err != nil {
		return Namespace{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Namespace{}, err
	}
	defer func() { _ = tx.Rollback() }()

	now := nowRFC3339()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO namespaces (
			slug, display_name, description, owner_login,
			read_policy, edit_policy, allowlist_json, show_health_dots,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, ns.Slug, strings.TrimSpace(ns.DisplayName), strings.TrimSpace(ns.Description), ns.OwnerLogin,
		ns.ReadPolicy, ns.EditPolicy, string(allowJSON), boolToInt(ns.ShowHealthDots), now, now); err != nil {
		if isUniqueConstraintErr(err) {
			return Namespace{}, fmt.Errorf("namespace %q: %w", ns.Slug, ErrConflict)
		}
		return Namespace{}, err
	}
	created, err := getNamespaceBySlugTx(ctx, tx, ns.Slug)
	if err != nil {
		return Namespace{}, err
	}
	afterJSON, err := marshalAuditSnapshot(created)
	if err != nil {
		return Namespace{}, err
	}
	if err := insertAuditTx(ctx, tx, AuditEntry{
		Actor:         actor,
		Action:        "namespace.create",
		ResourceType:  "namespace",
		ResourceID:    strconv.FormatInt(created.ID, 10),
		NamespaceSlug: created.Slug,
		AfterJSON:     afterJSON,
	}); err != nil {
		return Namespace{}, err
	}
	if err := tx.Commit(); err != nil {
		return Namespace{}, err
	}
	return created, nil
}

// SaveNamespaceWithAudit atomically updates namespace metadata/policies (and optional slug rename)
// and appends an audit row in the same transaction.
func (s *Store) SaveNamespaceWithAudit(ctx context.Context, currentSlug string, ns Namespace, actor string) (Namespace, error) {
	cleanOld, err := slug.ValidateNamespace(currentSlug)
	if err != nil {
		return Namespace{}, err
	}
	cleanNew, err := slug.ValidateNamespace(ns.Slug)
	if err != nil {
		return Namespace{}, err
	}
	if strings.TrimSpace(ns.DisplayName) == "" {
		ns.DisplayName = cleanNew
	}
	if !ValidateReadPolicy(ns.ReadPolicy) {
		return Namespace{}, fmt.Errorf("%w %q", ErrInvalidReadPolicy, ns.ReadPolicy)
	}
	if !ValidateEditPolicy(ns.EditPolicy) {
		return Namespace{}, fmt.Errorf("%w %q", ErrInvalidEditPolicy, ns.EditPolicy)
	}
	ns.OwnerLogin = strings.ToLower(strings.TrimSpace(ns.OwnerLogin))
	ns.Allowlist = normalizeStringList(ns.Allowlist)
	allowJSON, err := json.Marshal(ns.Allowlist)
	if err != nil {
		return Namespace{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Namespace{}, err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getNamespaceBySlugTx(ctx, tx, cleanOld)
	if err != nil {
		return Namespace{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE namespaces
		SET slug = ?, display_name = ?, description = ?, owner_login = ?,
		    read_policy = ?, edit_policy = ?, allowlist_json = ?,
		    show_health_dots = ?, updated_at = ?
		WHERE id = ?
	`, cleanNew, strings.TrimSpace(ns.DisplayName), strings.TrimSpace(ns.Description), ns.OwnerLogin,
		ns.ReadPolicy, ns.EditPolicy, string(allowJSON), boolToInt(ns.ShowHealthDots), nowRFC3339(), before.ID); err != nil {
		if isUniqueConstraintErr(err) {
			return Namespace{}, fmt.Errorf("%w: namespace %q already exists", ErrConflict, cleanNew)
		}
		return Namespace{}, err
	}
	after, err := getNamespaceBySlugTx(ctx, tx, cleanNew)
	if err != nil {
		return Namespace{}, err
	}
	beforeJSON, err := marshalAuditSnapshot(before)
	if err != nil {
		return Namespace{}, err
	}
	afterJSON, err := marshalAuditSnapshot(after)
	if err != nil {
		return Namespace{}, err
	}
	action := "namespace.update"
	if cleanOld != cleanNew {
		action = "namespace.rename"
	}
	if err := insertAuditTx(ctx, tx, AuditEntry{
		Actor:         actor,
		Action:        action,
		ResourceType:  "namespace",
		ResourceID:    strconv.FormatInt(after.ID, 10),
		NamespaceSlug: after.Slug,
		BeforeJSON:    beforeJSON,
		AfterJSON:     afterJSON,
	}); err != nil {
		return Namespace{}, err
	}
	if err := tx.Commit(); err != nil {
		return Namespace{}, err
	}
	return after, nil
}

// DeleteNamespaceWithAudit deletes a namespace and preserves its snapshot in audit_log in one transaction.
func (s *Store) DeleteNamespaceWithAudit(ctx context.Context, rawSlug, actor string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getNamespaceBySlugTx(ctx, tx, rawSlug)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM namespaces WHERE id = ?`, before.ID); err != nil {
		return err
	}
	beforeJSON, err := marshalAuditSnapshot(before)
	if err != nil {
		return err
	}
	if err := insertAuditTx(ctx, tx, AuditEntry{
		Actor:         actor,
		Action:        "namespace.delete",
		ResourceType:  "namespace",
		ResourceID:    strconv.FormatInt(before.ID, 10),
		NamespaceSlug: before.Slug,
		BeforeJSON:    beforeJSON,
	}); err != nil {
		return err
	}
	return tx.Commit()
}
