package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/store"
)

func setupRedirectBenchHandler(t testing.TB) *Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "bench.db"))
	if err != nil {
		t.Fatalf("open bench db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	ns, err := st.EnsureNamespace(ctx, "lab", "admin@example.com")
	if err != nil {
		t.Fatalf("ensure ns: %v", err)
	}
	// Seed 200 links so the SQLite B-tree is non-trivial.
	for i := 0; i < 200; i++ {
		if _, err := st.CreateLink(ctx, store.Link{
			NamespaceID: ns.ID,
			ShortPath:   fmt.Sprintf("item-%03d", i),
			TargetURL:   fmt.Sprintf("https://example.com/item/%d", i),
			Mode:        store.ModeRedirect,
		}); err != nil {
			t.Fatalf("seed link %d: %v", i, err)
		}
	}
	if _, err := st.CreateLink(ctx, store.Link{
		NamespaceID:     ns.ID,
		ShortPath:       "docs",
		TargetURL:       "https://example.com/docs",
		Mode:            store.ModeRedirect,
		AllowPathAppend: true,
	}); err != nil {
		t.Fatalf("seed prefix link: %v", err)
	}

	h := NewHandler("lab", Deps{
		Store:    st,
		DevMode:  true,
		Resolver: auth.StaticResolver{Identity: auth.Identity{Login: "member@example.com"}},
	})
	t.Cleanup(h.Wait)
	return h
}

func BenchmarkRedirectPaths(b *testing.B) {
	h := setupRedirectBenchHandler(b)

	cases := []struct {
		name string
		path string
		want int
	}{
		{"ExactHit", "/item-100", http.StatusFound},
		{"PrefixHitDepth1", "/docs/getting-started", http.StatusFound},
		{"PrefixHitDepth4", "/docs/a/b/c/d", http.StatusFound},
		{"MissSingle", "/nonexistent", http.StatusNotFound},
		{"MissDepth4", "/no/such/deep/path", http.StatusNotFound},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+tc.path, nil)
				h.ServeHTTP(rec, req)
				if rec.Code != tc.want {
					b.Fatalf("%s got %d, want %d", tc.path, rec.Code, tc.want)
				}
			}
		})
	}
}

func BenchmarkRedirectConcurrency(b *testing.B) {
	h := setupRedirectBenchHandler(b)
	const workers = 16

	cases := []struct {
		name string
		path string
		want int
	}{
		{"ExactHit_16w", "/item-100", http.StatusFound},
		{"PrefixHitDepth4_16w", "/docs/a/b/c/d", http.StatusFound},
		{"MissDepth4_16w", "/no/such/deep/path", http.StatusNotFound},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			samples := make([]time.Duration, b.N)
			var mu sync.Mutex
			idx := 0

			b.ResetTimer()
			var wg sync.WaitGroup
			perWorker := b.N / workers
			rem := b.N % workers
			for w := 0; w < workers; w++ {
				n := perWorker
				if w < rem {
					n++
				}
				wg.Add(1)
				go func(count int) {
					defer wg.Done()
					local := make([]time.Duration, count)
					for i := 0; i < count; i++ {
						start := time.Now()
						rec := httptest.NewRecorder()
						req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+tc.path, nil)
						h.ServeHTTP(rec, req)
						local[i] = time.Since(start)
						if rec.Code != tc.want {
							b.Errorf("%s got %d, want %d", tc.path, rec.Code, tc.want)
						}
					}
					mu.Lock()
					copy(samples[idx:], local)
					idx += count
					mu.Unlock()
				}(n)
			}
			wg.Wait()
			b.StopTimer()

			if len(samples) > 0 {
				slices.Sort(samples)
				p50 := samples[len(samples)*50/100]
				p99 := samples[min(len(samples)-1, len(samples)*99/100)]
				b.ReportMetric(float64(p50.Microseconds()), "p50_us")
				b.ReportMetric(float64(p99.Microseconds()), "p99_us")
			}
		})
	}
}
