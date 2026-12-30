package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/hardiksethi22/tslinks/internal/slug"
	"github.com/hardiksethi22/tslinks/internal/store"
)

// GolinkRecord matches the standard tailscale/golink JSON format while preserving
// optional tslinks metadata fields for lossless roundtrip export/import.
type GolinkRecord struct {
	Short           string   `json:"Short"`
	Long            string   `json:"Long"`
	Created         string   `json:"Created,omitempty"`
	LastEdit        string   `json:"LastEdit,omitempty"`
	Owner           string   `json:"Owner,omitempty"`
	Title           string   `json:"title,omitempty"`
	Description     string   `json:"description,omitempty"`
	Tags            []string `json:"tags,omitempty"`
	Mode            string   `json:"mode,omitempty"`
	AllowPathAppend bool     `json:"allow_path_append,omitempty"`
}

// ImportError reports a single rejected entry during import.
type ImportError struct {
	Index  int    `json:"index"`
	Short  string `json:"short,omitempty"`
	Reason string `json:"reason"`
}

// ImportResult summarizes a golink JSON/JSONL import run.
type ImportResult struct {
	Imported int           `json:"imported"`
	Updated  int           `json:"updated"`
	Skipped  int           `json:"skipped"`
	Errors   []ImportError `json:"errors,omitempty"`
}

// ParseGolinkRecords decodes standard tailscale/golink JSONL, JSON arrays, or
// {"links":[...]} wrapper objects.
func ParseGolinkRecords(data []byte) ([]GolinkRecord, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("empty import payload")
	}

	switch trimmed[0] {
	case '[':
		var records []GolinkRecord
		if err := json.Unmarshal(trimmed, &records); err != nil {
			return nil, fmt.Errorf("invalid JSON array: %w", err)
		}
		return records, nil
	case '{':
		// First check if this is a single {"links":[...]} wrapper object.
		var wrapper struct {
			Links json.RawMessage `json:"links"`
		}
		if err := json.Unmarshal(trimmed, &wrapper); err == nil && len(bytes.TrimSpace(wrapper.Links)) > 0 {
			var records []GolinkRecord
			if err := json.Unmarshal(wrapper.Links, &records); err != nil {
				return nil, fmt.Errorf("invalid links array: %w", err)
			}
			return records, nil
		}
		// Otherwise decode as JSONL (tailscale/golink /.export format) or single object.
		return parseJSONL(trimmed)
	default:
		return nil, errors.New("import payload must be a JSON array, JSON object, or JSONL")
	}
}

func parseJSONL(data []byte) ([]GolinkRecord, error) {
	var records []GolinkRecord
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec GolinkRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNum, err)
		}
		records = append(records, rec)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

// ImportGolinks validates and upserts parsed records into namespaceID.
// Invalid records are skipped and returned in ImportResult.Errors without aborting valid rows.
func ImportGolinks(ctx context.Context, s *store.Store, namespaceID int64, actorLogin string, data []byte) (ImportResult, error) {
	records, err := ParseGolinkRecords(data)
	if err != nil {
		return ImportResult{}, err
	}
	res := ImportResult{}
	for idx, rec := range records {
		short, err := slug.NormalizeShortPath(rec.Short)
		if err != nil {
			res.Skipped++
			res.Errors = append(res.Errors, ImportError{
				Index:  idx,
				Short:  rec.Short,
				Reason: err.Error(),
			})
			continue
		}
		target, err := slug.ValidateTargetURL(rec.Long)
		if err != nil {
			res.Skipped++
			res.Errors = append(res.Errors, ImportError{
				Index:  idx,
				Short:  short,
				Reason: err.Error(),
			})
			continue
		}
		mode := strings.ToLower(strings.TrimSpace(rec.Mode))
		if mode == "" {
			mode = store.ModeRedirect
		}
		if !store.ValidateLinkMode(mode) {
			res.Skipped++
			res.Errors = append(res.Errors, ImportError{
				Index:  idx,
				Short:  short,
				Reason: fmt.Sprintf("invalid mode %q", rec.Mode),
			})
			continue
		}

		owner := strings.ToLower(strings.TrimSpace(rec.Owner))
		if owner == "" {
			owner = strings.ToLower(strings.TrimSpace(actorLogin))
		}
		createdAt := parseOptionalTime(rec.Created)
		updatedAt := parseOptionalTime(rec.LastEdit)

		_, created, err := s.UpsertLink(ctx, store.Link{
			NamespaceID:     namespaceID,
			ShortPath:       short,
			TargetURL:       target.String(),
			Title:           rec.Title,
			Description:     rec.Description,
			Tags:            rec.Tags,
			Mode:            mode,
			AllowPathAppend: rec.AllowPathAppend,
			CreatedBy:       owner,
			UpdatedBy:       strings.ToLower(strings.TrimSpace(actorLogin)),
			CreatedAt:       createdAt,
			UpdatedAt:       updatedAt,
		})
		if err != nil {
			res.Skipped++
			res.Errors = append(res.Errors, ImportError{
				Index:  idx,
				Short:  short,
				Reason: err.Error(),
			})
			continue
		}
		if created {
			res.Imported++
		} else {
			res.Updated++
		}
	}
	return res, nil
}

// ExportGolinks converts store links to GolinkRecord values.
func ExportGolinks(links []store.Link) []GolinkRecord {
	out := make([]GolinkRecord, 0, len(links))
	for _, l := range links {
		var created, lastEdit string
		if !l.CreatedAt.IsZero() {
			created = l.CreatedAt.UTC().Format(time.RFC3339)
		}
		if !l.UpdatedAt.IsZero() {
			lastEdit = l.UpdatedAt.UTC().Format(time.RFC3339)
		}
		out = append(out, GolinkRecord{
			Short:           l.ShortPath,
			Long:            l.TargetURL,
			Created:         created,
			LastEdit:        lastEdit,
			Owner:           l.CreatedBy,
			Title:           l.Title,
			Description:     l.Description,
			Tags:            l.Tags,
			Mode:            l.Mode,
			AllowPathAppend: l.AllowPathAppend,
		})
	}
	return out
}

// WriteGolinkJSONL writes records in newline-delimited JSON format matching tailscale/golink.
func WriteGolinkJSONL(w io.Writer, records []GolinkRecord) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, rec := range records {
		if err := enc.Encode(rec); err != nil {
			return err
		}
	}
	return nil
}

func parseOptionalTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Time{}
}
