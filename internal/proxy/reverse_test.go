package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReverseProxyStripsHopByHopHeaders(t *testing.T) {
	var seenHeaders http.Header
	var seenPath, seenQuery string

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenHeaders = r.Header.Clone()
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery

		w.Header().Add("Connection", "X-Hop-Resp")
		w.Header().Set("X-Hop-Resp", "drop-me")
		w.Header().Set("Keep-Alive", "timeout=5")
		w.Header().Set("Proxy-Authenticate", "Basic")
		w.Header().Set("X-Upstream-OK", "yes")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("upstream-body"))
	}))
	defer upstream.Close()

	h, err := NewHandler(upstream.URL+"/base", "sub/page")
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "http://homelab/app/sub/page?k=v", nil)
	req.Header.Add("Connection", "X-Hop-Req")
	req.Header.Set("X-Hop-Req", "strip-me")
	req.Header.Set("Keep-Alive", "timeout=10")
	req.Header.Set("Proxy-Authorization", "secret")
	req.Header.Set("Upgrade", "h2c")
	req.Header.Set("X-End-To-End", "keep-me")

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if seenPath != "/base/sub/page" || seenQuery != "k=v" {
		t.Fatalf("upstream got path=%q query=%q", seenPath, seenQuery)
	}
	for _, hdr := range []string{"X-Hop-Req", "Keep-Alive", "Proxy-Authorization", "Upgrade"} {
		if seenHeaders.Get(hdr) != "" {
			t.Errorf("request hop-by-hop header %q leaked to upstream: %q", hdr, seenHeaders.Get(hdr))
		}
	}
	if seenHeaders.Get("X-End-To-End") != "keep-me" {
		t.Errorf("end-to-end header lost: %q", seenHeaders.Get("X-End-To-End"))
	}
	for _, hdr := range []string{"X-Hop-Resp", "Keep-Alive", "Proxy-Authenticate"} {
		if rr.Header().Get(hdr) != "" {
			t.Errorf("response hop-by-hop header %q leaked to client: %q", hdr, rr.Header().Get(hdr))
		}
	}
	if rr.Header().Get("X-Upstream-OK") != "yes" {
		t.Errorf("expected X-Upstream-OK=yes, got %q", rr.Header().Get("X-Upstream-OK"))
	}
}

func TestJoinTargetURLRejectsTraversalAndBadSchemes(t *testing.T) {
	if _, err := JoinTargetURL("https://example.com/root", "../secret"); err == nil {
		t.Fatal("expected traversal error")
	}
	if _, err := JoinTargetURL("javascript:alert(1)", ""); err == nil {
		t.Fatal("expected scheme error")
	}
	u, err := JoinTargetURL("https://example.com/root", "v1/Items")
	if err != nil || u.String() != "https://example.com/root/v1/Items" {
		t.Fatalf("JoinTargetURL = (%v, %v)", u, err)
	}
}
