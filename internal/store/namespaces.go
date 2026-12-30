package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardiksethi22/tslinks/internal/slug"
)

const (
	ReadPolicyTailnet   = "tailnet"
	ReadPolicyOwnerOnly = "owner_only"
	ReadPolicyAllowlist = "allowlist"

	EditPolicyOwnerOnly     = "owner_only"
	EditPolicySharedTailnet = "shared_tailnet"
	EditPolicyAllowlist     = "allowlist"
)

// Namespace represents a tsnet-backed short-link namespace.
type Namespace struct {
	ID             int64     `json:"id"`
	Slug           string    `json:"slug"`
	DisplayName    string    `json:"display_name"`
	Description    string    `json:"description"`
	OwnerLogin     string    `json:"owner_login"`
	ReadPolicy     string    `json:"read_policy"`
	EditPolicy     string    `json:"edit_policy"`
	Allowlist      []string  `json:"allowlist"`
	ShowHealthDots bool      `json:"show_health_dots"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// ValidateReadPolicy reports whether p is a supported read policy.
func ValidateReadPolicy(p string) bool {
	switch p {
	case ReadPolicyTailnet, ReadPolicyOwnerOnly, ReadPolicyAllowlist:
		return true
	default:
		return false
	}
}

// ValidateEditPolicy reports whether p is a supported edit policy.
func ValidateEditPolicy(p string) bool {
	switch p {
	case EditPolicyOwnerOnly, EditPolicySharedTailnet, EditPolicyAllowlist:
		return true
	default:
		return false
	}
}

// CreateNamespace inserts a new namespace after validating slug and policies.
func (s *Store) CreateNamespace(ctx context.Context, ns Namespace) (Namespace, error) {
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
	now := nowRFC3339()
	healthInt := boolToInt(ns.ShowHealthDots)

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO namespaces (
			slug, display_name, description, owner_login,
			read_policy, edit_policy, allowlist_json, show_health_dots,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, ns.Slug, strings.TrimSpace(ns.DisplayName), strings.TrimSpace(ns.Description), ns.OwnerLogin,
		ns.ReadPolicy, ns.EditPolicy, string(allowJSON), healthInt, now, now)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return Namespace{}, fmt.Errorf("namespace %q: %w", ns.Slug, ErrConflict)
		}
		return Namespace{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Namespace{}, err
	}
	return s.GetNamespaceByID(ctx, id)
}

// EnsureNamespace creates a namespace with defaults if it does not already exist,
// and returns the existing or newly created record.
func (s *Store) EnsureNamespace(ctx context.Context, rawSlug, ownerLogin string) (Namespace, error) {
	ns, err := s.GetNamespaceBySlug(ctx, rawSlug)
	if err == nil {
		return ns, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Namespace{}, err
	}
	created, err := s.CreateNamespace(ctx, Namespace{
		Slug:        rawSlug,
		DisplayName: rawSlug,
		OwnerLogin:  ownerLogin,
		ReadPolicy:  ReadPolicyTailnet,
		EditPolicy:  EditPolicyOwnerOnly,
	})
	if errors.Is(err, ErrConflict) {
		return s.GetNamespaceBySlug(ctx, rawSlug)
	}
	return created, err
}

// GetNamespaceBySlug loads a namespace by its unique slug.
func (s *Store) GetNamespaceBySlug(ctx context.Context, rawSlug string) (Namespace, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, slug, display_name, description, owner_login,
		       read_policy, edit_policy, allowlist_json, show_health_dots,
		       created_at, updated_at
		FROM namespaces WHERE slug = ?
	`, rawSlug)
	return scanNamespace(row)
}

// GetNamespaceByID loads a namespace by primary key.
func (s *Store) GetNamespaceByID(ctx context.Context, id int64) (Namespace, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, slug, display_name, description, owner_login,
		       read_policy, edit_policy, allowlist_json, show_health_dots,
		       created_at, updated_at
		FROM namespaces WHERE id = ?
	`, id)
	return scanNamespace(row)
}

// ListNamespaces returns all namespaces ordered by slug.
func (s *Store) ListNamespaces(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, slug, display_name, description, owner_login,
		       read_policy, edit_policy, allowlist_json, show_health_dots,
		       created_at, updated_at
		FROM namespaces ORDER BY slug ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Namespace
	for rows.Next() {
		ns, err := scanNamespace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ns)
	}
	return out, rows.Err()
}

// UpdateNamespace updates mutable metadata and policy fields for a namespace identified by slug.
func (s *Store) UpdateNamespace(ctx context.Context, ns Namespace) (Namespace, error) {
	if strings.TrimSpace(ns.DisplayName) == "" {
		ns.DisplayName = ns.Slug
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
	res, err := s.db.ExecContext(ctx, `
		UPDATE namespaces
		SET display_name = ?, description = ?, owner_login = ?,
		    read_policy = ?, edit_policy = ?, allowlist_json = ?,
		    show_health_dots = ?, updated_at = ?
		WHERE slug = ?
	`, strings.TrimSpace(ns.DisplayName), strings.TrimSpace(ns.Description), ns.OwnerLogin,
		ns.ReadPolicy, ns.EditPolicy, string(allowJSON),
		boolToInt(ns.ShowHealthDots), nowRFC3339(), ns.Slug)
	if err != nil {
		return Namespace{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Namespace{}, err
	}
	if n == 0 {
		return Namespace{}, ErrNotFound
	}
	return s.GetNamespaceBySlug(ctx, ns.Slug)
}

// RenameNamespace changes a namespace's slug while preserving its numeric ID and all attached links.
func (s *Store) RenameNamespace(ctx context.Context, oldSlug, newSlug string) (Namespace, error) {
	cleanOld, err := slug.ValidateNamespace(oldSlug)
	if err != nil {
		return Namespace{}, fmt.Errorf("current namespace: %w", err)
	}
	cleanNew, err := slug.ValidateNamespace(newSlug)
	if err != nil {
		return Namespace{}, fmt.Errorf("new namespace: %w", err)
	}
	if cleanOld == cleanNew {
		return s.GetNamespaceBySlug(ctx, cleanOld)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE namespaces
		SET slug = ?, updated_at = ?
		WHERE slug = ?
	`, cleanNew, nowRFC3339(), cleanOld)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return Namespace{}, fmt.Errorf("%w: namespace %q already exists", ErrConflict, cleanNew)
		}
		return Namespace{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Namespace{}, err
	}
	if n == 0 {
		return Namespace{}, ErrNotFound
	}
	return s.GetNamespaceBySlug(ctx, cleanNew)
}

// DeleteNamespace deletes a namespace (and cascades to all its links).
func (s *Store) DeleteNamespace(ctx context.Context, rawSlug string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM namespaces WHERE slug = ?`, rawSlug)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanNamespace(r rowScanner) (Namespace, error) {
	var ns Namespace
	var allowJSON, createdAt, updatedAt string
	var healthInt int
	err := r.Scan(
		&ns.ID, &ns.Slug, &ns.DisplayName, &ns.Description, &ns.OwnerLogin,
		&ns.ReadPolicy, &ns.EditPolicy, &allowJSON, &healthInt,
		&createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Namespace{}, ErrNotFound
	}
	if err != nil {
		return Namespace{}, err
	}
	if allowJSON != "" {
		if err := json.Unmarshal([]byte(allowJSON), &ns.Allowlist); err != nil {
			ns.Allowlist = nil
		}
	}
	if ns.Allowlist == nil {
		ns.Allowlist = []string{}
	}
	ns.ShowHealthDots = healthInt != 0
	ns.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	ns.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return ns, nil
}

func normalizeStringList(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, raw := range in {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
