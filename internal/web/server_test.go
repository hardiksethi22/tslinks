package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/store"
	"github.com/hardiksethi22/tslinks/internal/tsnetmgr"
)

type stubManager struct {
	started []string
	stopped []string
}

func (m *stubManager) StartNamespace(_ context.Context, slug string) error {
	m.started = append(m.started, slug)
	return nil
}

func (m *stubManager) StopNamespace(slug string) error {
	m.stopped = append(m.stopped, slug)
	return nil
}

func (m *stubManager) Status(slug string) tsnetmgr.Status {
	return tsnetmgr.Status{Slug: slug, State: tsnetmgr.StateRunning}
}

func (m *stubManager) Statuses() []tsnetmgr.Status { return nil }
func (m *stubManager) CloseAll() error             { return nil }

func setupTestServer(t *testing.T, readPolicy, editPolicy string, caller auth.Identity) (*Handler, *store.Store, *stubManager) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "web.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, err = st.CreateNamespace(context.Background(), store.Namespace{
		Slug:        "homelab",
		DisplayName: "Homelab",
		OwnerLogin:  "alice@example.com",
		ReadPolicy:  readPolicy,
		EditPolicy:  editPolicy,
	})
	if err != nil {
		t.Fatalf("create ns: %v", err)
	}
	mgr := &stubManager{}
	h := NewHandler("homelab", Deps{
		Store:            st,
		Manager:          mgr,
		Resolver:         auth.StaticResolver{Identity: caller},
		CanCreateDynamic: true,
	})
	t.Cleanup(h.Wait)
	return h, st, mgr
}

func TestGolinkImportExportRoundtrip(t *testing.T) {
	admin := auth.Identity{Login: "alice@example.com", DisplayName: "Alice", IsAdmin: true}
	h, _, _ := setupTestServer(t, store.ReadPolicyTailnet, store.EditPolicyOwnerOnly, admin)

	// Mix valid standard tailscale/golink JSONL entries, duplicates, and invalid schemes.
	jsonl := strings.Join([]string{
		`{"Short":"gh","Long":"https://github.com","Created":"2025-01-01T00:00:00Z","LastEdit":"2025-01-02T00:00:00Z","Owner":"alice@example.com"}`,
		`{"Short":"badjs","Long":"javascript:alert(1)","Owner":"mallory@example.com"}`,
		`{"Short":"baddata","Long":"data:text/html,hi"}`,
		`{"Short":"badfile","Long":"file:///etc/passwd"}`,
		`{"Short":"gh","Long":"https://github.com/hardiksethi22","Owner":"alice@example.com"}`,
	}, "\n")

	req := httptest.NewRequest(http.MethodPost, "/.api/import", strings.NewReader(jsonl))
	req.Header.Set("X-TSLinks-Request", "1")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("import status = %d body = %s", rr.Code, rr.Body.String())
	}

	var res ImportResult
	if err := json.Unmarshal(rr.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode import result: %v", err)
	}
	if res.Imported != 1 || res.Updated != 1 || res.Skipped != 3 || len(res.Errors) != 3 {
		t.Fatalf("unexpected import result: %+v", res)
	}

	// Export JSON array and verify roundtrip into a second namespace/store.
	expReq := httptest.NewRequest(http.MethodGet, "/.api/export", nil)
	expRR := httptest.NewRecorder()
	h.ServeHTTP(expRR, expReq)
	if expRR.Code != http.StatusOK {
		t.Fatalf("export status = %d", expRR.Code)
	}
	var exported []GolinkRecord
	if err := json.Unmarshal(expRR.Body.Bytes(), &exported); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if len(exported) != 1 || exported[0].Short != "gh" || exported[0].Long != "https://github.com/hardiksethi22" {
		t.Fatalf("unexpected export: %+v", exported)
	}

	// Verify JSONL export format as well.
	jsonlReq := httptest.NewRequest(http.MethodGet, "/.api/export?format=jsonl", nil)
	jsonlRR := httptest.NewRecorder()
	h.ServeHTTP(jsonlRR, jsonlReq)
	if jsonlRR.Code != http.StatusOK || !strings.Contains(jsonlRR.Body.String(), `"Short":"gh"`) {
		t.Fatalf("jsonl export failed: code=%d body=%s", jsonlRR.Code, jsonlRR.Body.String())
	}
}

func TestPermissionsAndCSRFEnforcement(t *testing.T) {
	reader := auth.Identity{Login: "bob@example.com", DisplayName: "Bob", IsAdmin: false}
	h, st, _ := setupTestServer(t, store.ReadPolicyOwnerOnly, store.EditPolicyOwnerOnly, reader)

	// Unauthorized read on dashboard & API & short link returns 403.
	for _, target := range []string{"/", "/.api/links", "/.admin", "/.api/namespaces", "/anything"} {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, target, nil))
		if rr.Code != http.StatusForbidden {
			t.Errorf("GET %s by unauthorized caller = %d, want 403", target, rr.Code)
		}
	}

	// Unauthorized edit returns 403 even with CSRF header.
	req := httptest.NewRequest(http.MethodPost, "/.api/links", strings.NewReader(`{"short_path":"x","target_url":"https://example.com"}`))
	req.Header.Set("X-TSLinks-Request", "1")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("POST /.api/links by reader = %d, want 403", rr.Code)
	}

	// Now test CSRF rejection for an authorized admin.
	admin := auth.Identity{Login: "alice@example.com", IsAdmin: true}
	hAdmin := NewHandler("homelab", Deps{Store: st, Resolver: auth.StaticResolver{Identity: admin}})

	// Missing X-TSLinks-Request and Sec-Fetch-Site.
	reqNoCSRF := httptest.NewRequest(http.MethodPost, "/.api/links", strings.NewReader(`{"short_path":"ok","target_url":"https://example.com"}`))
	rrNoCSRF := httptest.NewRecorder()
	hAdmin.ServeHTTP(rrNoCSRF, reqNoCSRF)
	if rrNoCSRF.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF header = %d, want 403", rrNoCSRF.Code)
	}

	// Cross-site Sec-Fetch-Site.
	reqCross := httptest.NewRequest(http.MethodPost, "/.api/links", strings.NewReader(`{"short_path":"ok","target_url":"https://example.com"}`))
	reqCross.Header.Set("X-TSLinks-Request", "1")
	reqCross.Header.Set("Sec-Fetch-Site", "cross-site")
	rrCross := httptest.NewRecorder()
	hAdmin.ServeHTTP(rrCross, reqCross)
	if rrCross.Code != http.StatusForbidden {
		t.Fatalf("cross-site Sec-Fetch-Site = %d, want 403", rrCross.Code)
	}

	// Mismatched Origin.
	reqOrigin := httptest.NewRequest(http.MethodPost, "http://homelab/.api/links", strings.NewReader(`{"short_path":"ok","target_url":"https://example.com"}`))
	reqOrigin.Header.Set("X-TSLinks-Request", "1")
	reqOrigin.Header.Set("Origin", "https://evil.example")
	rrOrigin := httptest.NewRecorder()
	hAdmin.ServeHTTP(rrOrigin, reqOrigin)
	if rrOrigin.Code != http.StatusForbidden {
		t.Fatalf("mismatched Origin = %d, want 403", rrOrigin.Code)
	}

	// Valid request succeeds and emits strict CSP.
	reqOK := httptest.NewRequest(http.MethodPost, "http://homelab/.api/links", strings.NewReader(`{"short_path":"ok","target_url":"https://example.com"}`))
	reqOK.Header.Set("X-TSLinks-Request", "1")
	reqOK.Header.Set("Origin", "http://homelab")
	rrOK := httptest.NewRecorder()
	hAdmin.ServeHTTP(rrOK, reqOK)
	if rrOK.Code != http.StatusCreated {
		t.Fatalf("valid POST = %d body = %s", rrOK.Code, rrOK.Body.String())
	}
	if csp := rrOK.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("missing strict CSP header: %q", csp)
	}

	// Non-admin cannot create or delete namespaces.
	nsReq := httptest.NewRequest(http.MethodPost, "/.api/namespaces", strings.NewReader(`{"slug":"extra"}`))
	nsReq.Header.Set("X-TSLinks-Request", "1")
	nsRR := httptest.NewRecorder()
	h.ServeHTTP(nsRR, nsReq)
	if nsRR.Code != http.StatusForbidden {
		t.Fatalf("non-admin POST /.api/namespaces = %d, want 403", nsRR.Code)
	}
}

func TestPathAppendUnknownSlugAndProxyMode(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Keep-Alive", "timeout=5")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "proxied:"+r.URL.Path)
	}))
	defer upstream.Close()

	editor := auth.Identity{Login: "alice@example.com", DisplayName: "Alice", IsAdmin: true}
	h, st, _ := setupTestServer(t, store.ReadPolicyTailnet, store.EditPolicyOwnerOnly, editor)
	ns, _ := st.GetNamespaceBySlug(context.Background(), "homelab")

	_, err := st.CreateLink(context.Background(), store.Link{
		NamespaceID:     ns.ID,
		ShortPath:       "gh",
		TargetURL:       "https://github.com",
		Mode:            store.ModeRedirect,
		AllowPathAppend: true,
	})
	if err != nil {
		t.Fatalf("create gh: %v", err)
	}
	_, err = st.CreateLink(context.Background(), store.Link{
		NamespaceID:     ns.ID,
		ShortPath:       "exact",
		TargetURL:       "https://example.com",
		Mode:            store.ModeRedirect,
		AllowPathAppend: false,
	})
	if err != nil {
		t.Fatalf("create exact: %v", err)
	}
	_, err = st.CreateLink(context.Background(), store.Link{
		NamespaceID:     ns.ID,
		ShortPath:       "app",
		TargetURL:       upstream.URL,
		Mode:            store.ModeProxy,
		AllowPathAppend: true,
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}

	// allow_path_append = true preserves case & query string.
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/gh/HardikSethi22/tslinks?tab=code", nil))
	if rr.Code != http.StatusFound || rr.Header().Get("Location") != "https://github.com/HardikSethi22/tslinks?tab=code" {
		t.Fatalf("append redirect = (%d, %q)", rr.Code, rr.Header().Get("Location"))
	}

	// allow_path_append = false returns 404 on subpath.
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, httptest.NewRequest(http.MethodGet, "/exact/extra", nil))
	if rr2.Code != http.StatusNotFound {
		t.Fatalf("non-append subpath = %d, want 404", rr2.Code)
	}

	// Proxy mode forwards and strips hop-by-hop headers.
	reqProxy := httptest.NewRequest(http.MethodGet, "/app/health", nil)
	reqProxy.Header.Set("Connection", "X-Custom-Hop")
	reqProxy.Header.Set("X-Custom-Hop", "drop")
	rrProxy := httptest.NewRecorder()
	h.ServeHTTP(rrProxy, reqProxy)
	if rrProxy.Code != http.StatusOK || !strings.Contains(rrProxy.Body.String(), "proxied:/health") {
		t.Fatalf("proxy = (%d, %q)", rrProxy.Code, rrProxy.Body.String())
	}
	if rrProxy.Header().Get("Keep-Alive") != "" {
		t.Fatalf("Keep-Alive leaked from proxy response")
	}

	// Wait for async click counters before checking.
	h.Wait()
	ghLink, _ := st.GetLinkByPath(context.Background(), ns.ID, "gh")
	if ghLink.ClickCount != 1 {
		t.Fatalf("gh click count = %d, want 1", ghLink.ClickCount)
	}

	// Unknown slug: editor gets pre-filled create form.
	rrCreate := httptest.NewRecorder()
	h.ServeHTTP(rrCreate, httptest.NewRequest(http.MethodGet, "/missing-slug", nil))
	if rrCreate.Code != http.StatusNotFound || !strings.Contains(rrCreate.Body.String(), "create-missing-form") || !strings.Contains(rrCreate.Body.String(), "missing-slug") {
		t.Fatalf("editor unknown slug should render create form: code=%d", rrCreate.Code)
	}

	// Unknown slug: read-only caller gets plain 404 linking back to /.
	viewer := auth.Identity{Login: "bob@example.com"}
	hViewer := NewHandler("homelab", Deps{Store: st, Resolver: auth.StaticResolver{Identity: viewer}})
	rr404 := httptest.NewRecorder()
	hViewer.ServeHTTP(rr404, httptest.NewRequest(http.MethodGet, "/missing-slug", nil))
	if rr404.Code != http.StatusNotFound || strings.Contains(rr404.Body.String(), "create-missing-form") || !bytes.Contains(rr404.Body.Bytes(), []byte(`href="/"`)) {
		t.Fatalf("viewer unknown slug should render plain 404: code=%d", rr404.Code)
	}
}

func TestNamespaceSwitcherAndRenameAPI(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ns1, err := st.CreateNamespace(ctx, store.Namespace{
		Slug:        "homelab",
		DisplayName: "Homelab",
		OwnerLogin:  "alice@example.com",
		ReadPolicy:  store.ReadPolicyTailnet,
		EditPolicy:  store.EditPolicyOwnerOnly,
	})
	if err != nil {
		t.Fatalf("CreateNamespace homelab: %v", err)
	}
	if _, err := st.CreateNamespace(ctx, store.Namespace{
		Slug:        "personal",
		DisplayName: "Personal",
		OwnerLogin:  "alice@example.com",
		ReadPolicy:  store.ReadPolicyTailnet,
		EditPolicy:  store.EditPolicyOwnerOnly,
	}); err != nil {
		t.Fatalf("CreateNamespace personal: %v", err)
	}
	if _, err := st.CreateLink(ctx, store.Link{NamespaceID: ns1.ID, ShortPath: "dns", TargetURL: "http://100.64.0.2:8083"}); err != nil {
		t.Fatalf("CreateLink: %v", err)
	}

	admin := auth.Identity{Login: "alice@example.com", IsAdmin: true}
	hAdmin := NewHandler("homelab", Deps{Store: st, Resolver: auth.StaticResolver{Identity: admin}})

	// Dashboard shows one-click namespace switcher when >1 readable namespace exists.
	rrDash := httptest.NewRecorder()
	hAdmin.ServeHTTP(rrDash, httptest.NewRequest(http.MethodGet, "/", nil))
	if rrDash.Code != http.StatusOK || !strings.Contains(rrDash.Body.String(), `ns-switcher`) || !strings.Contains(rrDash.Body.String(), `http://personal/`) {
		t.Fatalf("expected namespace switcher in dashboard HTML: code=%d", rrDash.Code)
	}

	// Non-admin owner cannot rename namespace slug.
	ownerOnly := auth.Identity{Login: "alice@example.com", IsAdmin: false}
	hOwner := NewHandler("homelab", Deps{Store: st, Resolver: auth.StaticResolver{Identity: ownerOnly}})
	reqDeny := httptest.NewRequest(http.MethodPut, "/.api/namespaces/homelab", strings.NewReader(`{"slug":"lab"}`))
	reqDeny.Header.Set(csrfHeaderName, "1")
	rrDeny := httptest.NewRecorder()
	hOwner.ServeHTTP(rrDeny, reqDeny)
	if rrDeny.Code != http.StatusForbidden {
		t.Fatalf("non-admin rename = %d, want 403", rrDeny.Code)
	}

	// Admin rename succeeds, preserves links, and returns redirect_url for active namespace.
	reqRename := httptest.NewRequest(http.MethodPut, "/.api/namespaces/homelab", strings.NewReader(`{"slug":"lab","display_name":"Lab"}`))
	reqRename.Header.Set(csrfHeaderName, "1")
	rrRename := httptest.NewRecorder()
	hAdmin.ServeHTTP(rrRename, reqRename)
	if rrRename.Code != http.StatusOK || !strings.Contains(rrRename.Body.String(), `"slug":"lab"`) || !strings.Contains(rrRename.Body.String(), `"redirect_url":"http://lab/.admin"`) {
		t.Fatalf("admin rename = (%d, %s)", rrRename.Code, rrRename.Body.String())
	}
	links, err := st.ListLinks(ctx, ns1.ID)
	if err != nil || len(links) != 1 || links[0].ShortPath != "dns" {
		t.Fatalf("links after rename = (%+v, %v), want dns preserved", links, err)
	}
}
