package web

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/obs"
	"github.com/hardiksethi22/tslinks/internal/store"
)

func TestMetricsAuthRequestIDAndSlog(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "tslinks.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ns, err := st.EnsureNamespace(context.Background(), "lab", "owner@example.com")
	if err != nil {
		t.Fatalf("ensure ns: %v", err)
	}
	if _, err := st.CreateLink(context.Background(), store.Link{
		NamespaceID: ns.ID,
		ShortPath:   "secret-internal-path",
		TargetURL:   "https://secret.internal/admin",
		Mode:        store.ModeRedirect,
	}); err != nil {
		t.Fatalf("create link: %v", err)
	}

	var logBuf bytes.Buffer
	slogger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	metrics := obs.NewMetrics()
	queueFn := func() obs.QueueStats { return obs.QueueStats{Depth: 7, Dropped: 2, Flushed: 99} }

	makeHandler := func(id auth.Identity) *Handler {
		return NewHandler("lab", Deps{
			Store:      st,
			Metrics:    metrics,
			QueueStats: queueFn,
			DevMode:    true,
			Slog:       slogger,
			Resolver:   auth.StaticResolver{Identity: id},
		})
	}

	// Non-admin and single-namespace owner receive 403 on /.api/metrics.
	for _, tc := range []struct {
		name string
		id   auth.Identity
	}{
		{"member", auth.Identity{Login: "member@example.com"}},
		{"namespace_owner", auth.Identity{Login: "owner@example.com"}},
		{"tagged", auth.Identity{Tagged: true, NodeName: "ci"}},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/.api/metrics", nil)
		makeHandler(tc.id).ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: GET /.api/metrics got %d, want 403", tc.name, rec.Code)
		}
	}

	// Exercise redirect + verify inbound X-Request-Id echoed and sanitized.
	adminH := makeHandler(auth.Identity{Login: "admin@example.com", IsAdmin: true})
	redirRec := httptest.NewRecorder()
	redirReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/secret-internal-path", nil)
	redirReq.Header.Set("X-Request-Id", "req-abc-123")
	adminH.ServeHTTP(redirRec, redirReq)
	if redirRec.Header().Get("X-Request-Id") != "req-abc-123" {
		t.Fatalf("expected X-Request-Id echoed, got %q", redirRec.Header().Get("X-Request-Id"))
	}

	// Malformed inbound X-Request-Id is replaced.
	badRec := httptest.NewRecorder()
	badReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/.healthz", nil)
	badReq.Header.Set("X-Request-Id", "bad id\nwith newline")
	adminH.ServeHTTP(badRec, badReq)
	if got := badRec.Header().Get("X-Request-Id"); got == "" || strings.ContainsAny(got, " \n") {
		t.Fatalf("expected sanitized generated X-Request-Id, got %q", got)
	}

	// Global admin gets 200 with low-cardinality routes and queue stats.
	mRec := httptest.NewRecorder()
	mReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/.api/metrics", nil)
	adminH.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK {
		t.Fatalf("admin GET /.api/metrics got %d: %s", mRec.Code, mRec.Body.String())
	}
	raw := mRec.Body.String()
	if strings.Contains(raw, "secret-internal-path") || strings.Contains(raw, "secret.internal") {
		t.Fatalf("metrics leaked high-cardinality link data: %s", raw)
	}
	var snap obs.Snapshot
	if err := json.Unmarshal(mRec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}
	if snap.ClickQueue.Depth != 7 || snap.ClickQueue.Dropped != 2 {
		t.Fatalf("unexpected queue stats: %+v", snap.ClickQueue)
	}
	if snap.Routes["redirect"].Count != 1 {
		t.Fatalf("expected redirect count 1, got %+v", snap.Routes)
	}
	if !strings.Contains(logBuf.String(), `"request_id":"req-abc-123"`) || !strings.Contains(logBuf.String(), `"route":"redirect"`) {
		t.Fatalf("expected structured slog entry with request_id and route, got %s", logBuf.String())
	}
}
