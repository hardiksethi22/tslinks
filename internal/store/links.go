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
	ModeRedirect = "redirect"
)

// Link represents a short link belonging to a namespace.
type Link struct {
	ID              int64      `json:"id"`
	NamespaceID     int64      `json:"namespace_id"`
	ShortPath       string     `json:"short_path"`
	TargetURL       string     `json:"target_url"`
	Title           string     `json:"title"`
	Description     string     `json:"description"`
	Tags            []string   `json:"tags"`
	Mode            string     `json:"-"`
	AllowPathAppend bool       `json:"allow_path_append"`
	ClickCount      int64      `json:"click_count"`
	LastClickedAt   *time.Time `json:"last_clicked_at,omitempty"`
	CreatedBy       string     `json:"created_by"`
	UpdatedBy       string     `json:"updated_by"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// ValidateLinkMode reports whether m is a supported link handling mode.
func ValidateLinkMode(m string) bool {
	return m == ModeRedirect
}

func normalizeLinkFields(in *Link) error {
	short, err := slug.NormalizeShortPath(in.ShortPath)
	if err != nil {
		return err
	}
	target, err := slug.ValidateTargetURL(in.TargetURL)
	if err != nil {
		return err
	}
	in.ShortPath = short
	in.TargetURL = target.String()
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	in.Tags = normalizeStringList(in.Tags)
	if in.Mode == "" {
		in.Mode = ModeRedirect
	}
	if !ValidateLinkMode(in.Mode) {
		return fmt.Errorf("%w %q", ErrInvalidLinkMode, in.Mode)
	}
	in.CreatedBy = strings.ToLower(strings.TrimSpace(in.CreatedBy))
	in.UpdatedBy = strings.ToLower(strings.TrimSpace(in.UpdatedBy))
	return nil
}

// CreateLink validates and inserts a new link into a namespace.
func (s *Store) CreateLink(ctx context.Context, link Link) (Link, error) {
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
	res, err := s.db.ExecContext(ctx, `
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
	return s.GetLinkByID(ctx, link.NamespaceID, id)
}

// UpsertLink creates or updates a link keyed by (namespace_id, short_path).
// It reports created=true when a new row was inserted, or false when updated.
func (s *Store) UpsertLink(ctx context.Context, link Link) (saved Link, created bool, err error) {
	if err := normalizeLinkFields(&link); err != nil {
		return Link{}, false, err
	}
	existing, err := s.GetLinkByPath(ctx, link.NamespaceID, link.ShortPath)
	if errors.Is(err, ErrNotFound) {
		saved, err = s.CreateLink(ctx, link)
		return saved, err == nil, err
	}
	if err != nil {
		return Link{}, false, err
	}
	link.ID = existing.ID
	if link.UpdatedBy == "" {
		link.UpdatedBy = existing.UpdatedBy
	}
	saved, err = s.UpdateLink(ctx, link)
	return saved, false, err
}

// GetLinkByID loads a link scoped to namespaceID.
func (s *Store) GetLinkByID(ctx context.Context, namespaceID, id int64) (Link, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, namespace_id, short_path, target_url, title, description,
		       tags_json, mode, allow_path_append, click_count, last_clicked_at,
		       created_by, updated_by, created_at, updated_at
		FROM links WHERE namespace_id = ? AND id = ?
	`, namespaceID, id)
	return scanLink(row)
}

// GetLinkByPath loads a link by its normalized short path within namespaceID.
func (s *Store) GetLinkByPath(ctx context.Context, namespaceID int64, shortPath string) (Link, error) {
	normalized, err := slug.NormalizeShortPath(shortPath)
	if err != nil {
		return Link{}, ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, `
		SELECT id, namespace_id, short_path, target_url, title, description,
		       tags_json, mode, allow_path_append, click_count, last_clicked_at,
		       created_by, updated_by, created_at, updated_at
		FROM links WHERE namespace_id = ? AND short_path = ?
	`, namespaceID, normalized)
	return scanLink(row)
}

// ListLinks returns all links in a namespace ordered by click count desc then short_path asc.
func (s *Store) ListLinks(ctx context.Context, namespaceID int64) ([]Link, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, namespace_id, short_path, target_url, title, description,
		       tags_json, mode, allow_path_append, click_count, last_clicked_at,
		       created_by, updated_by, created_at, updated_at
		FROM links
		WHERE namespace_id = ?
		ORDER BY click_count DESC, short_path ASC
	`, namespaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Link
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// UpdateLink updates an existing link scoped to link.NamespaceID and link.ID.
func (s *Store) UpdateLink(ctx context.Context, link Link) (Link, error) {
	if err := normalizeLinkFields(&link); err != nil {
		return Link{}, err
	}
	tagsJSON, err := json.Marshal(link.Tags)
	if err != nil {
		return Link{}, err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE links
		SET short_path = ?, target_url = ?, title = ?, description = ?,
		    tags_json = ?, mode = ?, allow_path_append = ?,
		    updated_by = ?, updated_at = ?
		WHERE namespace_id = ? AND id = ?
	`, link.ShortPath, link.TargetURL, link.Title, link.Description,
		string(tagsJSON), link.Mode, boolToInt(link.AllowPathAppend),
		link.UpdatedBy, nowRFC3339(), link.NamespaceID, link.ID)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return Link{}, fmt.Errorf("short path %q: %w", link.ShortPath, ErrConflict)
		}
		return Link{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Link{}, err
	}
	if n == 0 {
		return Link{}, ErrNotFound
	}
	return s.GetLinkByID(ctx, link.NamespaceID, link.ID)
}

// DeleteLink deletes a link scoped to namespaceID and id.
func (s *Store) DeleteLink(ctx context.Context, namespaceID, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM links WHERE namespace_id = ? AND id = ?`, namespaceID, id)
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

// ListAllTargetURLs returns the distinct set of target URLs across all namespaces.
func (s *Store) ListAllTargetURLs(ctx context.Context) (map[string]struct{}, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT target_url FROM links`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]struct{})
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		out[u] = struct{}{}
	}
	return out, rows.Err()
}

// RecordClick atomically increments click_count and refreshes last_clicked_at.
func (s *Store) RecordClick(ctx context.Context, linkID int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE links
		SET click_count = click_count + 1, last_clicked_at = ?
		WHERE id = ?
	`, nowRFC3339(), linkID)
	return err
}

// RecordClickBatch applies aggregated click increments for multiple links in a single transaction.
func (s *Store) RecordClickBatch(ctx context.Context, counts map[int64]int64) error {
	if len(counts) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `
		UPDATE links
		SET click_count = click_count + ?, last_clicked_at = ?
		WHERE id = ?
	`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	ts := nowRFC3339()
	for linkID, delta := range counts {
		if delta <= 0 {
			continue
		}
		if _, err := stmt.ExecContext(ctx, delta, ts, linkID); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func scanLink(r rowScanner) (Link, error) {
	var l Link
	var tagsJSON, createdAt, updatedAt string
	var lastClicked sql.NullString
	var allowAppend int
	err := r.Scan(
		&l.ID, &l.NamespaceID, &l.ShortPath, &l.TargetURL, &l.Title, &l.Description,
		&tagsJSON, &l.Mode, &allowAppend, &l.ClickCount, &lastClicked,
		&l.CreatedBy, &l.UpdatedBy, &createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, ErrNotFound
	}
	if err != nil {
		return Link{}, err
	}
	if tagsJSON != "" {
		if err := json.Unmarshal([]byte(tagsJSON), &l.Tags); err != nil {
			l.Tags = nil
		}
	}
	if l.Tags == nil {
		l.Tags = []string{}
	}
	l.AllowPathAppend = allowAppend != 0
	if lastClicked.Valid && lastClicked.String != "" {
		t, err := time.Parse(time.RFC3339Nano, lastClicked.String)
		if err == nil {
			l.LastClickedAt = &t
		}
	}
	l.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	l.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return l, nil
}
