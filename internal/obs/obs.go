// Package obs provides stdlib-only structured logging helpers (request IDs)
// and low-cardinality atomic runtime metrics for tslinks.
package obs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"sync"
	"sync/atomic"
	"time"
)

type reqIDKey struct{}

var validReqIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// LatencyBucketsMS defines the upper bounds (ms) for fixed latency histograms.
var LatencyBucketsMS = []float64{0.5, 1, 2, 5, 10, 25, 50, 100, 250, 500, 1000}

// ResolveRequestID returns a sanitized inbound X-Request-Id if valid, or generates a fresh 16-hex ID.
func ResolveRequestID(inbound string) string {
	if validReqIDRe.MatchString(inbound) {
		return inbound
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "req-fallback"
	}
	return hex.EncodeToString(b[:])
}

// WithRequestID attaches id to ctx.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, reqIDKey{}, id)
}

// RequestIDFromContext returns the request ID stored in ctx, or "".
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(reqIDKey{}).(string); ok {
		return v
	}
	return ""
}

// QueueStats reports bounded click-writer depth and counters.
type QueueStats struct {
	Depth       int   `json:"depth"`
	Dropped     int64 `json:"dropped"`
	Flushed     int64 `json:"flushed"`
	WriteErrors int64 `json:"write_errors"`
}

// HealthStats reports health-probe totals and errors.
type HealthStats struct {
	ProbesTotal int64 `json:"probes_total"`
	ProbeErrors int64 `json:"probe_errors"`
}

// RouteSummary captures low-cardinality request counts and latency histogram per route template.
type RouteSummary struct {
	Count       int64            `json:"count"`
	Errors      int64            `json:"errors"`
	SumMS       float64          `json:"sum_ms"`
	BucketsMS   map[string]int64 `json:"buckets_ms"`
	StatusClass map[string]int64 `json:"status_class"`
}

// Snapshot is the JSON payload returned by GET /.api/metrics.
type Snapshot struct {
	RequestsTotal int64                   `json:"requests_total"`
	ErrorsTotal   int64                   `json:"errors_total"`
	Routes        map[string]RouteSummary `json:"routes"`
	ClickQueue    QueueStats              `json:"click_queue"`
	HealthProbes  HealthStats             `json:"health_probes"`
}

type routeCounter struct {
	count       int64
	errors      int64
	sumUS       int64
	buckets     []int64 // len(LatencyBucketsMS) + 1 (+Inf)
	statusClass map[string]int64
}

// Metrics collects low-cardinality HTTP latency, error, queue, and health-probe stats.
type Metrics struct {
	requestsTotal atomic.Int64
	errorsTotal   atomic.Int64

	mu     sync.Mutex
	routes map[string]*routeCounter
}

// NewMetrics constructs an empty Metrics registry.
func NewMetrics() *Metrics {
	return &Metrics{routes: make(map[string]*routeCounter)}
}

// Observe records one completed HTTP request under a fixed route template (never raw short_path/target_url).
func (m *Metrics) Observe(route string, status int, dur time.Duration) {
	if m == nil {
		return
	}
	m.requestsTotal.Add(1)
	isErr := status >= 400
	if isErr {
		m.errorsTotal.Add(1)
	}

	class := statusClassLabel(status)
	ms := float64(dur.Microseconds()) / 1000.0
	bucketIdx := len(LatencyBucketsMS)
	for i, bound := range LatencyBucketsMS {
		if ms <= bound {
			bucketIdx = i
			break
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	rc := m.routes[route]
	if rc == nil {
		rc = &routeCounter{
			buckets:     make([]int64, len(LatencyBucketsMS)+1),
			statusClass: make(map[string]int64),
		}
		m.routes[route] = rc
	}
	rc.count++
	if isErr {
		rc.errors++
	}
	rc.sumUS += dur.Microseconds()
	rc.buckets[bucketIdx]++
	rc.statusClass[class]++
}

// Snapshot returns a point-in-time copy of all metrics.
func (m *Metrics) Snapshot(q QueueStats, h HealthStats) Snapshot {
	out := Snapshot{
		Routes:       make(map[string]RouteSummary),
		ClickQueue:   q,
		HealthProbes: h,
	}
	if m == nil {
		return out
	}
	out.RequestsTotal = m.requestsTotal.Load()
	out.ErrorsTotal = m.errorsTotal.Load()

	m.mu.Lock()
	defer m.mu.Unlock()
	for route, rc := range m.routes {
		buckets := make(map[string]int64, len(LatencyBucketsMS)+1)
		var cum int64
		for i, bound := range LatencyBucketsMS {
			cum += rc.buckets[i]
			buckets[formatBound(bound)] = cum
		}
		cum += rc.buckets[len(LatencyBucketsMS)]
		buckets["+Inf"] = cum

		classes := make(map[string]int64, len(rc.statusClass))
		for k, v := range rc.statusClass {
			classes[k] = v
		}
		out.Routes[route] = RouteSummary{
			Count:       rc.count,
			Errors:      rc.errors,
			SumMS:       float64(rc.sumUS) / 1000.0,
			BucketsMS:   buckets,
			StatusClass: classes,
		}
	}
	return out
}

func statusClassLabel(status int) string {
	switch {
	case status >= 500:
		return "5xx"
	case status >= 400:
		return "4xx"
	case status >= 300:
		return "3xx"
	case status >= 200:
		return "2xx"
	default:
		return "other"
	}
}

func formatBound(ms float64) string {
	if ms == 0.5 {
		return "le_0.5"
	}
	return "le_" + trimFloat(ms)
}

func trimFloat(v float64) string {
	switch v {
	case 1:
		return "1"
	case 2:
		return "2"
	case 5:
		return "5"
	case 10:
		return "10"
	case 25:
		return "25"
	case 50:
		return "50"
	case 100:
		return "100"
	case 250:
		return "250"
	case 500:
		return "500"
	case 1000:
		return "1000"
	default:
		return "other"
	}
}
