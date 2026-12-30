// Package health provides an opt-in, SSRF-safe, bounded cached HTTP health checker.
package health

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hardiksethi22/tslinks/internal/slug"
)

const (
	StatusUp      = "up"
	StatusDown    = "down"
	StatusUnknown = "unknown"

	defaultTimeout    = 3 * time.Second
	defaultTTL        = 60 * time.Second
	defaultMaxEntries = 1024
	maxRedirects      = 5
	maxConcurrent     = 4
)

var (
	// ErrBlockedTarget is returned when a URL or resolved IP violates SSRF policy.
	ErrBlockedTarget = errors.New("health check target blocked by SSRF policy")

	blockedPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"), // IPv4 link-local / cloud metadata
		netip.MustParsePrefix("fe80::/10"),      // IPv6 link-local
		netip.MustParsePrefix("127.0.0.0/8"),    // IPv4 loopback
		netip.MustParsePrefix("::1/128"),        // IPv6 loopback
		netip.MustParsePrefix("0.0.0.0/8"),      // unspecified network
		netip.MustParsePrefix("::/128"),         // IPv6 unspecified
	}
)

// Result caches the outcome of a single target URL health probe.
type Result struct {
	URL       string    `json:"url"`
	Status    string    `json:"status"`
	Code      int       `json:"code,omitempty"`
	LatencyMS int64     `json:"latency_ms,omitempty"`
	Error     string    `json:"error,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

// HostResolver resolves hostnames to IP addresses (mockable in tests).
type HostResolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// CheckIPPolicy permits Tailscale (100.64.0.0/10) and RFC1918 LAN targets while
// blocking loopback, link-local / cloud metadata, unspecified, and multicast addresses.
func CheckIPPolicy(addr netip.Addr) error {
	if !addr.IsValid() {
		return fmt.Errorf("%w: invalid IP", ErrBlockedTarget)
	}
	unmapped := addr.Unmap()
	if unmapped.IsMulticast() {
		return fmt.Errorf("%w: multicast address %s", ErrBlockedTarget, unmapped)
	}
	for _, prefix := range blockedPrefixes {
		if prefix.Contains(unmapped) {
			return fmt.Errorf("%w: disallowed address %s", ErrBlockedTarget, unmapped)
		}
	}
	return nil
}

type cacheEntry struct {
	key string
	res Result
}

// Checker performs SSRF-safe cached health checks with bounded concurrency and cache size.
type Checker struct {
	resolver   HostResolver
	client     *http.Client
	ttl        time.Duration
	maxEntries int
	sem        chan struct{}

	mu    sync.Mutex
	lru   *list.List
	cache map[string]*list.Element

	probesTotal atomic.Int64
	probeErrors atomic.Int64
}

// Stats returns cumulative probe attempts and failed probes (error or non-2xx/3xx).
func (c *Checker) Stats() (probesTotal, probeErrors int64) {
	if c == nil {
		return 0, 0
	}
	return c.probesTotal.Load(), c.probeErrors.Load()
}

// NewChecker constructs a Checker with optional custom HostResolver and the default cache limit.
// Passing nil uses net.DefaultResolver and a standard net.Dialer.
func NewChecker(resolver HostResolver, ttl time.Duration, timeout time.Duration) *Checker {
	return NewCheckerWithLimit(resolver, ttl, timeout, defaultMaxEntries)
}

// NewCheckerWithLimit constructs a Checker whose result cache never exceeds maxEntries.
func NewCheckerWithLimit(resolver HostResolver, ttl time.Duration, timeout time.Duration, maxEntries int) *Checker {
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	if ttl <= 0 {
		ttl = defaultTTL
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if maxEntries <= 0 {
		maxEntries = defaultMaxEntries
	}

	c := &Checker{
		resolver:   resolver,
		ttl:        ttl,
		maxEntries: maxEntries,
		sem:        make(chan struct{}, maxConcurrent),
		lru:        list.New(),
		cache:      make(map[string]*list.Element),
	}

	baseDialer := &net.Dialer{Timeout: timeout}
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			targetAddr, err := c.resolveAndValidate(ctx, addr)
			if err != nil {
				return nil, err
			}
			return baseDialer.DialContext(ctx, network, targetAddr)
		},
	}

	c.client = &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("too many redirects")
			}
			u, err := slug.ValidateTargetURL(req.URL.String())
			if err != nil {
				return fmt.Errorf("%w: redirect %v", ErrBlockedTarget, err)
			}
			if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
				if err := CheckIPPolicy(ip); err != nil {
					return err
				}
			}
			return nil
		},
	}
	return c
}

func (c *Checker) resolveAndValidate(ctx context.Context, hostPort string) (string, error) {
	host, port, err := net.SplitHostPort(hostPort)
	if err != nil {
		return "", fmt.Errorf("%w: invalid address %q", ErrBlockedTarget, hostPort)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if err := CheckIPPolicy(ip); err != nil {
			return "", err
		}
		return net.JoinHostPort(ip.Unmap().String(), port), nil
	}
	addrs, err := c.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return "", err
	}
	if len(addrs) == 0 {
		return "", fmt.Errorf("no IP addresses resolved for %q", host)
	}
	for _, ip := range addrs {
		if err := CheckIPPolicy(ip); err != nil {
			return "", err
		}
	}
	// Dial the validated IP directly to avoid DNS rebinding between check and connect.
	return net.JoinHostPort(addrs[0].Unmap().String(), port), nil
}

// Get returns a cached result for rawURL if available.
func (c *Checker) Get(rawURL string) (Result, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	elem, ok := c.cache[rawURL]
	if !ok {
		return Result{}, false
	}
	c.lru.MoveToFront(elem)
	return elem.Value.(*cacheEntry).res, true
}

// Snapshot returns cached results for the requested URLs.
func (c *Checker) Snapshot(urls []string) map[string]Result {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]Result, len(urls))
	for _, u := range urls {
		if elem, ok := c.cache[u]; ok {
			c.lru.MoveToFront(elem)
			out[u] = elem.Value.(*cacheEntry).res
		}
	}
	return out
}

// Delete removes rawURL from the cache if present.
func (c *Checker) Delete(rawURL string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.cache[rawURL]; ok {
		c.lru.Remove(elem)
		delete(c.cache, rawURL)
	}
}

// Prune drops every cached entry whose URL is not present in keep.
func (c *Checker) Prune(keep map[string]struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, elem := range c.cache {
		if _, ok := keep[k]; !ok {
			c.lru.Remove(elem)
			delete(c.cache, k)
		}
	}
}

// Len reports the current number of cached entries.
func (c *Checker) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.cache)
}

// Check probes rawURL if its cached value is missing or expired.
func (c *Checker) Check(ctx context.Context, rawURL string) Result {
	if cached, ok := c.Get(rawURL); ok && time.Since(cached.CheckedAt) < c.ttl {
		return cached
	}

	u, err := slug.ValidateTargetURL(rawURL)
	if err != nil {
		res := Result{
			URL:       rawURL,
			Status:    StatusUnknown,
			Error:     err.Error(),
			CheckedAt: time.Now().UTC(),
		}
		c.store(rawURL, res)
		return res
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		if err := CheckIPPolicy(ip); err != nil {
			res := Result{
				URL:       rawURL,
				Status:    StatusUnknown,
				Error:     err.Error(),
				CheckedAt: time.Now().UTC(),
			}
			c.store(rawURL, res)
			return res
		}
	}

	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return Result{URL: rawURL, Status: StatusUnknown, Error: ctx.Err().Error(), CheckedAt: time.Now().UTC()}
	}

	res := c.probe(ctx, u.String())
	c.store(rawURL, res)
	return res
}

func (c *Checker) probe(ctx context.Context, target string) Result {
	c.probesTotal.Add(1)
	start := time.Now()
	resp, err := c.doProbe(ctx, http.MethodHead, target)
	if err == nil && (resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented) {
		drainAndClose(resp.Body)
		resp, err = c.doProbe(ctx, http.MethodGet, target)
	}
	latency := time.Since(start).Milliseconds()

	if err != nil {
		c.probeErrors.Add(1)
		status := StatusDown
		if errors.Is(err, ErrBlockedTarget) {
			status = StatusUnknown
		}
		return Result{
			URL:       target,
			Status:    status,
			LatencyMS: latency,
			Error:     err.Error(),
			CheckedAt: time.Now().UTC(),
		}
	}
	defer drainAndClose(resp.Body)

	status := StatusDown
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		status = StatusUp
	} else {
		c.probeErrors.Add(1)
	}
	return Result{
		URL:       target,
		Status:    status,
		Code:      resp.StatusCode,
		LatencyMS: latency,
		CheckedAt: time.Now().UTC(),
	}
}

func (c *Checker) doProbe(ctx context.Context, method, target string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "tslinks-health/0.1")
	return c.client.Do(req)
}

func (c *Checker) store(rawURL string, res Result) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.cache[rawURL]; ok {
		elem.Value.(*cacheEntry).res = res
		c.lru.MoveToFront(elem)
		return
	}
	for len(c.cache) >= c.maxEntries {
		back := c.lru.Back()
		if back == nil {
			break
		}
		entry := back.Value.(*cacheEntry)
		c.lru.Remove(back)
		delete(c.cache, entry.key)
	}
	c.cache[rawURL] = c.lru.PushFront(&cacheEntry{key: rawURL, res: res})
}

func drainAndClose(body io.ReadCloser) {
	if body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 0))
	_ = body.Close()
}
