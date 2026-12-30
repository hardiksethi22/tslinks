package health

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

type staticHostResolver struct {
	addrs map[string][]netip.Addr
}

func (s staticHostResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if a, ok := s.addrs[host]; ok {
		return a, nil
	}
	return nil, errors.New("unknown host")
}

func TestCheckIPPolicy(t *testing.T) {
	blocked := []string{
		"169.254.169.254",
		"169.254.0.1",
		"127.0.0.1",
		"127.10.20.30",
		"::1",
		"0.0.0.0",
		"::",
		"fe80::1",
		"::ffff:169.254.169.254",
		"::ffff:127.0.0.1",
		"224.0.0.1",
	}
	for _, raw := range blocked {
		ip := netip.MustParseAddr(raw)
		if err := CheckIPPolicy(ip); !errors.Is(err, ErrBlockedTarget) {
			t.Errorf("CheckIPPolicy(%s) = %v, want ErrBlockedTarget", raw, err)
		}
	}

	allowed := []string{
		"100.64.0.10",
		"100.100.100.100",
		"fd7a:115c:a1e0::1",
		"192.168.1.50",
		"10.0.0.5",
		"172.16.4.2",
		"93.184.216.34",
	}
	for _, raw := range allowed {
		ip := netip.MustParseAddr(raw)
		if err := CheckIPPolicy(ip); err != nil {
			t.Errorf("CheckIPPolicy(%s) unexpected error: %v", raw, err)
		}
	}
}

func TestCheckerBlocksSSRFTargets(t *testing.T) {
	resolver := staticHostResolver{
		addrs: map[string][]netip.Addr{
			"metadata.internal": {netip.MustParseAddr("169.254.169.254")},
			"loopback.internal": {netip.MustParseAddr("127.0.0.1")},
			"ipv6loop.internal": {netip.MustParseAddr("::1")},
			"tailnet.internal":  {netip.MustParseAddr("100.64.0.10")},
		},
	}
	c := NewChecker(resolver, 30*time.Second, 2*time.Second)

	for _, target := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://127.0.0.1:8080/",
		"http://[::1]:8080/",
		"http://metadata.internal/",
		"http://loopback.internal/",
		"http://ipv6loop.internal/",
		"javascript:alert(1)",
	} {
		res := c.Check(context.Background(), target)
		if res.Status != StatusUnknown {
			t.Errorf("Check(%q) status = %q (err=%q), want %q", target, res.Status, res.Error, StatusUnknown)
		}
	}

	// Ensure resolveAndValidate allows Tailscale CGNAT IP.
	got, err := c.resolveAndValidate(context.Background(), "tailnet.internal:80")
	if err != nil || got != "100.64.0.10:80" {
		t.Fatalf("resolveAndValidate tailnet = (%q, %v), want 100.64.0.10:80", got, err)
	}
}

func TestCheckerBoundedCacheDeleteAndPrune(t *testing.T) {
	c := NewCheckerWithLimit(staticHostResolver{}, 30*time.Second, 2*time.Second, 3)

	// Populate using blocked URLs so no network call is made.
	c.store("http://a.example", Result{URL: "http://a.example", Status: StatusUp, CheckedAt: time.Now()})
	c.store("http://b.example", Result{URL: "http://b.example", Status: StatusUp, CheckedAt: time.Now()})
	c.store("http://c.example", Result{URL: "http://c.example", Status: StatusUp, CheckedAt: time.Now()})
	// Touch a so b becomes the oldest entry.
	if _, ok := c.Get("http://a.example"); !ok {
		t.Fatal("expected a in cache")
	}
	c.store("http://d.example", Result{URL: "http://d.example", Status: StatusUp, CheckedAt: time.Now()})

	if c.Len() != 3 {
		t.Fatalf("Len = %d, want 3", c.Len())
	}
	if _, ok := c.Get("http://b.example"); ok {
		t.Fatal("expected least-recently-used entry b to be evicted")
	}
	if _, ok := c.Get("http://a.example"); !ok {
		t.Fatal("expected recently-used entry a to remain")
	}

	c.Delete("http://c.example")
	if _, ok := c.Get("http://c.example"); ok {
		t.Fatal("expected deleted entry c to be gone")
	}

	c.Prune(map[string]struct{}{"http://d.example": {}})
	if c.Len() != 1 {
		t.Fatalf("Len after Prune = %d, want 1", c.Len())
	}
	if _, ok := c.Get("http://d.example"); !ok {
		t.Fatal("expected kept entry d to remain")
	}
}
