package web

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/store"
	"github.com/hardiksethi22/tslinks/internal/tsnetmgr"
)

type failingStubManager struct {
	mu       sync.Mutex
	started  []string
	stopped  []string
	stopErr  error
	startErr map[string]error
}

func (m *failingStubManager) StartNamespace(_ context.Context, s string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.started = append(m.started, s)
	if m.startErr != nil {
		if err := m.startErr[s]; err != nil {
			return err
		}
	}
	return nil
}

func (m *failingStubManager) StopNamespace(s string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = append(m.stopped, s)
	return m.stopErr
}

func (m *failingStubManager) Status(s string) tsnetmgr.Status {
	return tsnetmgr.Status{Slug: s, State: tsnetmgr.StateRunning}
}
func (m *failingStubManager) Statuses() []tsnetmgr.Status { return nil }
func (m *failingStubManager) CloseAll() error             { return nil }

func TestNamespaceRenameHandlesErrorsAndMovesDeterministically(t *testing.T) {
	admin := auth.Identity{Login: "alice@example.com", IsAdmin: true}
	setup := func(t *testing.T, mgr *failingStubManager) (*Handler, *store.Store, string, *bytes.Buffer) {
		t.Helper()
		dataDir := t.TempDir()
		st, err := store.Open(filepath.Join(dataDir, "tslinks.db"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })
		for _, slug := range []string{"homelab", "other"} {
			if _, err := st.CreateNamespace(context.Background(), store.Namespace{
				Slug:        slug,
				DisplayName: slug,
				OwnerLogin:  "alice@example.com",
			}); err != nil {
				t.Fatalf("create ns %s: %v", slug, err)
			}
			if err := os.MkdirAll(filepath.Join(dataDir, "tsnet", slug), 0o700); err != nil {
				t.Fatalf("mkdir %s: %v", slug, err)
			}
		}
		var logBuf bytes.Buffer
		h := NewHandler("homelab", Deps{
			Store:    st,
			Manager:  mgr,
			Resolver: auth.StaticResolver{Identity: admin},
			DataDir:  dataDir,
			Logger:   log.New(&logBuf, "", 0),
		})
		t.Cleanup(h.Wait)
		return h, st, dataDir, &logBuf
	}

	t.Run("active namespace rename moves dir and restarts without sleep", func(t *testing.T) {
		mgr := &failingStubManager{}
		h, st, dataDir, _ := setup(t, mgr)
		req := httptest.NewRequest(http.MethodPut, "http://homelab/.api/namespaces/homelab", strings.NewReader(`{"slug":"lab","display_name":"Lab"}`))
		req.Header.Set(csrfHeaderName, "1")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("rename = %d (%s)", rr.Code, rr.Body.String())
		}
		h.Wait()
		if _, err := os.Stat(filepath.Join(dataDir, "tsnet", "lab")); err != nil {
			t.Fatalf("expected moved tsnet dir: %v", err)
		}
		if _, err := st.GetNamespaceBySlug(context.Background(), "lab"); err != nil {
			t.Fatalf("expected renamed DB row: %v", err)
		}
		if len(mgr.stopped) != 1 || mgr.stopped[0] != "homelab" || len(mgr.started) != 1 || mgr.started[0] != "lab" {
			t.Fatalf("unexpected manager calls: stopped=%v started=%v", mgr.stopped, mgr.started)
		}
	})

	t.Run("stop error rolls back DB rename", func(t *testing.T) {
		mgr := &failingStubManager{stopErr: errors.New("stop boom")}
		h, st, dataDir, logBuf := setup(t, mgr)
		req := httptest.NewRequest(http.MethodPut, "http://homelab/.api/namespaces/other", strings.NewReader(`{"slug":"other2","display_name":"Other 2"}`))
		req.Header.Set(csrfHeaderName, "1")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("code = %d, want 500 (body=%s)", rr.Code, rr.Body.String())
		}
		if strings.Contains(rr.Body.String(), "stop boom") {
			t.Fatalf("raw error leaked: %s", rr.Body.String())
		}
		if !strings.Contains(logBuf.String(), "stop boom") {
			t.Fatalf("expected stop error logged, got %q", logBuf.String())
		}
		ns, err := st.GetNamespaceBySlug(context.Background(), "other")
		if err != nil || ns.DisplayName != "other" {
			t.Fatalf("expected DB rolled back to other, got (%+v, %v)", ns, err)
		}
		if _, err := os.Stat(filepath.Join(dataDir, "tsnet", "other")); err != nil {
			t.Fatalf("expected original state dir preserved: %v", err)
		}
	})

	t.Run("start error rolls back state dir and DB rename", func(t *testing.T) {
		mgr := &failingStubManager{startErr: map[string]error{"other2": errors.New("start boom")}}
		h, st, dataDir, _ := setup(t, mgr)
		req := httptest.NewRequest(http.MethodPut, "http://homelab/.api/namespaces/other", strings.NewReader(`{"slug":"other2"}`))
		req.Header.Set(csrfHeaderName, "1")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("code = %d, want 500", rr.Code)
		}
		if _, err := st.GetNamespaceBySlug(context.Background(), "other"); err != nil {
			t.Fatalf("expected DB rolled back to other: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dataDir, "tsnet", "other")); err != nil {
			t.Fatalf("expected state dir rolled back to other: %v", err)
		}
		if len(mgr.started) != 2 || mgr.started[0] != "other2" || mgr.started[1] != "other" {
			t.Fatalf("expected restart of other after rollback, got %v", mgr.started)
		}
	})

	t.Run("existing target state dir fails and rolls back", func(t *testing.T) {
		mgr := &failingStubManager{}
		h, st, dataDir, _ := setup(t, mgr)
		if err := os.MkdirAll(filepath.Join(dataDir, "tsnet", "occupied"), 0o700); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPut, "http://homelab/.api/namespaces/other", strings.NewReader(`{"slug":"occupied"}`))
		req.Header.Set(csrfHeaderName, "1")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("code = %d, want 500", rr.Code)
		}
		if _, err := st.GetNamespaceBySlug(context.Background(), "other"); err != nil {
			t.Fatalf("expected DB rolled back to other: %v", err)
		}
	})
}
