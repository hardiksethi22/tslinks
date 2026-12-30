package store

import (
	"bytes"
	"context"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClickWriterLogsAndCountsWriteErrors(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "tslinks.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// Close DB before flush so RecordClickBatch deterministically fails.
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	var logBuf bytes.Buffer
	cw := NewClickWriter(st, ClickWriterOptions{
		QueueSize:     16,
		BatchSize:     4,
		FlushInterval: time.Hour,
		Logger:        log.New(&logBuf, "", 0),
	})
	cw.Start()
	for i := 0; i < 4; i++ {
		cw.Enqueue(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := cw.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if cw.WriteErrors() == 0 {
		t.Fatal("expected WriteErrors() > 0 on closed DB")
	}
	if !strings.Contains(logBuf.String(), "click writer flush error") {
		t.Fatalf("expected error logged, got %q", logBuf.String())
	}
}
