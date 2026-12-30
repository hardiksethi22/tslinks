package store

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestBackupAndRestoreRoundTripAndRejectsCorruptFile(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()
	srcDB := filepath.Join(srcDir, "tslinks.db")
	st, err := Open(srcDB)
	if err != nil {
		t.Fatalf("open src: %v", err)
	}
	defer st.Close()

	ns, err := st.EnsureNamespace(ctx, "homelab", "admin@example.com")
	if err != nil {
		t.Fatalf("ensure ns: %v", err)
	}
	link, err := st.CreateLink(ctx, Link{
		NamespaceID: ns.ID,
		ShortPath:   "photos",
		TargetURL:   "https://photos.example.com",
		Mode:        ModeRedirect,
	})
	if err != nil {
		t.Fatalf("create link: %v", err)
	}
	if err := st.SetSetting(ctx, "admin_login", "admin@example.com"); err != nil {
		t.Fatalf("set setting: %v", err)
	}

	// Run live WAL writes concurrently while taking the online backup.
	backupFile := filepath.Join(t.TempDir(), "backup.db")
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = st.RecordClick(ctx, link.ID)
		}
	}()
	if err := st.BackupTo(ctx, backupFile); err != nil {
		t.Fatalf("BackupTo: %v", err)
	}
	wg.Wait()

	// Restore into a fresh location that has stale -wal/-shm sidecars.
	dstDB := filepath.Join(t.TempDir(), "restored.db")
	_ = os.WriteFile(dstDB+"-wal", []byte("stale-wal"), 0o600)
	_ = os.WriteFile(dstDB+"-shm", []byte("stale-shm"), 0o600)
	if err := RestoreDatabase(ctx, backupFile, dstDB); err != nil {
		t.Fatalf("RestoreDatabase: %v", err)
	}
	if _, err := os.Stat(dstDB + "-wal"); !os.IsNotExist(err) {
		t.Fatal("stale -wal sidecar was not removed")
	}

	restored, err := Open(dstDB)
	if err != nil {
		t.Fatalf("open restored: %v", err)
	}
	defer restored.Close()

	gotNS, err := restored.GetNamespaceBySlug(ctx, "homelab")
	if err != nil {
		t.Fatalf("GetNamespaceBySlug: %v", err)
	}
	gotLink, err := restored.GetLinkByPath(ctx, gotNS.ID, "photos")
	if err != nil || gotLink.TargetURL != "https://photos.example.com" {
		t.Fatalf("restored link mismatch: %+v err=%v", gotLink, err)
	}
	gotAdmin, err := restored.GetSetting(ctx, "admin_login")
	if err != nil || gotAdmin != "admin@example.com" {
		t.Fatalf("restored admin_login mismatch: %q err=%v", gotAdmin, err)
	}

	// Corrupt backup must be rejected without clobbering dstDB.
	corrupt := filepath.Join(t.TempDir(), "corrupt.db")
	_ = os.WriteFile(corrupt, []byte("not a sqlite database"), 0o600)
	if err := RestoreDatabase(ctx, corrupt, dstDB); err == nil {
		t.Fatal("expected corrupt backup to be rejected")
	}
	checkLink, err := restored.GetLinkByPath(ctx, gotNS.ID, "photos")
	if err != nil || checkLink.ShortPath != "photos" {
		t.Fatalf("existing destination DB was damaged after rejected restore: %v", err)
	}
}
