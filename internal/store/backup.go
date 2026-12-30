package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// BackupTo creates a consistent single-file SQLite snapshot at dstPath using VACUUM INTO
// (safe under active WAL mode), verifies PRAGMA integrity_check, fsyncs, and atomically renames.
func (s *Store) BackupTo(ctx context.Context, dstPath string) error {
	cleanDst := filepath.Clean(strings.TrimSpace(dstPath))
	if cleanDst == "" || cleanDst == "." {
		return errors.New("backup destination path is required")
	}
	dir := filepath.Dir(cleanDst)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".tslinks-backup-*.db")
	if err != nil {
		return fmt.Errorf("create temp backup file: %w", err)
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	// VACUUM INTO requires the destination file not to exist yet.
	if err := os.Remove(tmpPath); err != nil {
		return fmt.Errorf("prepare temp backup path: %w", err)
	}
	defer func() { _ = os.Remove(tmpPath) }()

	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, tmpPath); err != nil {
		return fmt.Errorf("vacuum backup: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return fmt.Errorf("chmod backup: %w", err)
	}
	if err := VerifyDatabase(ctx, tmpPath); err != nil {
		return fmt.Errorf("verify backup: %w", err)
	}
	if err := fsyncFile(tmpPath); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, cleanDst); err != nil {
		return fmt.Errorf("commit backup: %w", err)
	}
	return nil
}

// VerifyDatabase checks that path is a readable SQLite database passing PRAGMA integrity_check
// with a valid tslinks schema_migrations table.
func VerifyDatabase(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("stat database %q: %w", path, err)
	}
	dsn := "file:" + filepath.ToSlash(path) + "?mode=ro&_pragma=query_only(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("open database for verify: %w", err)
	}
	defer db.Close()

	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check;`).Scan(&integrity); err != nil {
		return fmt.Errorf("integrity_check failed: %w", err)
	}
	if !strings.EqualFold(integrity, "ok") {
		return fmt.Errorf("integrity_check failed: %s", integrity)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		return fmt.Errorf("missing schema_migrations table: %w", err)
	}
	if count == 0 {
		return errors.New("schema_migrations table is empty")
	}
	return nil
}

// RestoreDatabase validates backupPath offline, writes a verified copy next to dstPath,
// removes stale -wal/-shm sidecars, and atomically replaces dstPath.
// Stop any running tslinks process pointing at dstPath before restoring.
func RestoreDatabase(ctx context.Context, backupPath, dstPath string) error {
	if err := VerifyDatabase(ctx, backupPath); err != nil {
		return fmt.Errorf("backup rejected: %w", err)
	}
	cleanDst := filepath.Clean(strings.TrimSpace(dstPath))
	if cleanDst == "" || cleanDst == "." {
		return errors.New("restore destination path is required")
	}
	dir := filepath.Dir(cleanDst)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create destination dir: %w", err)
	}

	src, err := os.Open(backupPath)
	if err != nil {
		return fmt.Errorf("open backup: %w", err)
	}
	defer src.Close()

	tmp, err := os.CreateTemp(dir, ".tslinks-restore-*.db")
	if err != nil {
		return fmt.Errorf("create temp restore file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("copy backup: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod restore file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync restore file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close restore file: %w", err)
	}
	if err := VerifyDatabase(ctx, tmpPath); err != nil {
		return fmt.Errorf("verify staged restore: %w", err)
	}

	// Remove stale WAL/SHM sidecars so SQLite never replays old frames onto the restored DB.
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(cleanDst + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove sidecar %s%s: %w", cleanDst, suffix, err)
		}
	}
	if err := os.Rename(tmpPath, cleanDst); err != nil {
		return fmt.Errorf("replace database: %w", err)
	}
	return nil
}

func fsyncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
