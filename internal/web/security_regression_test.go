package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hardiksethi22/tslinks/internal/auth"
	"github.com/hardiksethi22/tslinks/internal/store"
	"github.com/hardiksethi22/tslinks/internal/tsnetmgr"
)

type hostStatusManager struct {
	stubManager
	status tsnetmgr.Status
}

func (m *hostStatusManager) Status(string) tsnetmgr.Status {
	return m.status
}

func TestHostHeaderRejectsUnlistedAndMalformedHosts(t *testing.T) {
	admin := auth.Identity{Login: "alice@example.com", DisplayName: "Alice", IsAdmin: true}
	st, err := store.Open(filepath.Join(t.TempDir(), "host.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.CreateNamespace(context.Background(), store.Namespace{
		Slug:        "homelab",
		DisplayName: "Homelab",
		OwnerLogin:  "alice@example.com",
		ReadPolicy:  store.ReadPolicyTailnet,
		EditPolicy:  store.EditPolicyOwnerOnly,
	}); err != nil {
		t.Fatalf("create ns: %v", err)
	}

	mgr := &hostStatusManager{
		status: tsnetmgr.Status{
			Slug:           "homelab",
			State:          tsnetmgr.StateRunning,
			MagicDNSSuffix: "example.ts.net",
			IPs:            []string{"100.64.0.42", "fd7a:115c:a1e0::42"},
		},
	}

	h := NewHandler("homelab", Deps{
		Store:      st,
		Manager:    mgr,
		Resolver:   auth.StaticResolver{Identity: admin},
		ExtraHosts: []string{"Lab.Internal.:8443"},
	})
	t.Cleanup(h.Wait)

	rejected := []string{
		"attacker.example",
		"attacker.example:80",
		"other.example.ts.net",
		"100.64.0.99",
		"localhost",
		"127.0.0.1:8080",
		"[::1]:8080",
		"homelab..example.ts.net",
		"homelab..",
		"homelab@attacker.example",
		"",
	}
	for _, host := range rejected {
		req := httptest.NewRequest(http.MethodGet, "http://placeholder/", nil)
		req.Host = host
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusMisdirectedRequest {
			t.Errorf("GET / Host=%q = %d, want 421", host, rr.Code)
		}

		reqHealth := httptest.NewRequest(http.MethodGet, "http://placeholder/.healthz", nil)
		reqHealth.Host = host
		rrHealth := httptest.NewRecorder()
		h.ServeHTTP(rrHealth, reqHealth)
		if rrHealth.Code != http.StatusMisdirectedRequest {
			t.Errorf("GET /.healthz Host=%q = %d, want 421", host, rrHealth.Code)
		}

		reqPost := httptest.NewRequest(http.MethodPost, "http://placeholder/.api/links", strings.NewReader(`{"short_path":"evil","target_url":"https://example.com"}`))
		reqPost.Host = host
		if host != "" {
			reqPost.Header.Set("Origin", "http://"+host)
		}
		reqPost.Header.Set("X-TSLinks-Request", "1")
		rrPost := httptest.NewRecorder()
		h.ServeHTTP(rrPost, reqPost)
		if rrPost.Code != http.StatusMisdirectedRequest {
			t.Errorf("POST /.api/links Host=%q (matching Origin) = %d, want 421", host, rrPost.Code)
		}
	}

	// Multiple Host header values must be rejected.
	reqMulti := httptest.NewRequest(http.MethodGet, "http://homelab/", nil)
	reqMulti.Header.Add("Host", "homelab")
	reqMulti.Header.Add("Host", "attacker.example")
	rrMulti := httptest.NewRecorder()
	h.ServeHTTP(rrMulti, reqMulti)
	if rrMulti.Code != http.StatusMisdirectedRequest {
		t.Errorf("multiple Host headers = %d, want 421", rrMulti.Code)
	}

	allowed := []string{
		"homelab",
		"HOMELAB",
		"homelab.",
		"homelab:8080",
		"homelab.example.ts.net",
		"HOMELAB.EXAMPLE.TS.NET.:443",
		"100.64.0.42",
		"100.64.0.42:80",
		"[fd7a:115c:a1e0::42]",
		"[FD7A:115C:A1E0::42]:443",
		"lab.internal",
		"LAB.INTERNAL:8443",
	}
	for _, host := range allowed {
		req := httptest.NewRequest(http.MethodGet, "http://placeholder/.healthz", nil)
		req.Host = host
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Errorf("GET /.healthz Host=%q = %d, want 200", host, rr.Code)
		}
	}

	// DevMode allows loopback names but still rejects foreign hosts.
	hDev := NewHandler("homelab", Deps{
		Store:    st,
		Resolver: auth.StaticResolver{Identity: admin},
		DevMode:  true,
	})
	for _, host := range []string{"localhost", "localhost:8081", "127.0.0.1:8081", "[::1]:8081", "homelab"} {
		req := httptest.NewRequest(http.MethodGet, "http://placeholder/.healthz", nil)
		req.Host = host
		rr := httptest.NewRecorder()
		hDev.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Errorf("dev GET /.healthz Host=%q = %d, want 200", host, rr.Code)
		}
	}
	reqDevBad := httptest.NewRequest(http.MethodGet, "http://attacker.example/", nil)
	rrDevBad := httptest.NewRecorder()
	hDev.ServeHTTP(rrDevBad, reqDevBad)
	if rrDevBad.Code != http.StatusMisdirectedRequest {
		t.Errorf("dev GET / Host=attacker.example = %d, want 421", rrDevBad.Code)
	}
}
