package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/store"
)

func TestClickWriterBurstDropsAndShutdownFlush(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "tslinks.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	ns, err := st.EnsureNamespace(context.Background(), "lab", "admin@example.com")
	if err != nil {
		t.Fatalf("ensure ns: %v", err)
	}
	if _, err := st.CreateLink(context.Background(), store.Link{
		NamespaceID: ns.ID,
		ShortPath:   "docs",
		TargetURL:   "https://example.com/docs",
		Mode:        store.ModeRedirect,
	}); err != nil {
		t.Fatalf("create link: %v", err)
	}

	cw := store.NewClickWriter(st, store.ClickWriterOptions{
		QueueSize:     16,
		BatchSize:     8,
		FlushInterval: 10 * time.Second, // force flush to come from batch/shutdown
	})
	cw.Start()

	h := NewHandler("lab", Deps{
		Store:    st,
		Clicks:   cw,
		DevMode:  true,
		Resolver: auth.StaticResolver{Identity: auth.Identity{Login: "admin@example.com", IsAdmin: true}},
	})

	beforeG := runtime.NumGoroutine()
	const burst = 64
	for i := 0; i < burst; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/docs", nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusFound {
			t.Fatalf("redirect %d got %d, want 302", i, rec.Code)
		}
	}
	afterG := runtime.NumGoroutine()
	// Must not spawn one goroutine per redirect.
	if afterG-beforeG > 10 {
		t.Fatalf("goroutines exploded during burst: before=%d after=%d", beforeG, afterG)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := cw.Close(ctx); err != nil {
		t.Fatalf("ClickWriter.Close: %v", err)
	}

	got, err := st.GetLinkByPath(context.Background(), ns.ID, "docs")
	if err != nil {
		t.Fatalf("GetLinkByPath: %v", err)
	}
	dropped := cw.Dropped()
	if got.ClickCount+dropped != burst {
		t.Fatalf("click accounting mismatch: stored=%d dropped=%d sum=%d want=%d", got.ClickCount, dropped, got.ClickCount+dropped, burst)
	}
	if got.ClickCount == 0 {
		t.Fatal("expected queued clicks to flush on shutdown")
	}
}
