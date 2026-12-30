# Redirect Path Benchmarks

## Environment & Command

- **CPU:** Apple M5 (`darwin/arm64`)
- **Go:** `go version go1.27.5 darwin/arm64`
- **Dataset:** 200 seeded links (`item-000`..`item-199`) plus 1 prefix-append link (`docs`) in SQLite WAL mode with `SetMaxOpenConns(1)`. Uses `auth.StaticResolver` (excludes live Tailscale `WhoIs` Unix-socket IPC).
- **Command:**

```bash
go test -run=^$ -bench='BenchmarkRedirect' -benchtime=1s -benchmem ./internal/web/
```

## Baseline Results (Unmodified `main`, `eccbf90`)

| Benchmark | Iterations | Latency (`ns/op`) | Concurrency p50 | Concurrency p99 | Bytes/op | Allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `ExactHit` | 14,250 | 209,359 | — | — | 11,720 | 164 |
| `PrefixHitDepth1` | 6,708 | 195,093 | — | — | 13,787 | 219 |
| `PrefixHitDepth4` | 7,311 | 174,392 | — | — | 19,746 | 379 |
| `MissSingle` | 13,356 | 103,983 | — | — | 15,476 | 170 |
| `MissDepth4` | 6,248 | 182,877 | — | — | 21,433 | 327 |
| `ExactHit_16w` (16 workers) | 11,708 | 92,974 | 1,236 µs | 4,649 µs | 11,886 | 168 |
| `PrefixHitDepth4_16w` (16 workers) | 6,696 | 218,375 | 3,216 µs | 7,939 µs | 20,457 | 394 |
| `MissDepth4_16w` (16 workers) | 8,104 | 125,403 | 1,849 µs | 4,493 µs | 22,169 | 342 |

## Findings & Caching Decision

1. **`MissSingle` (104 µs) is ~2× faster than `ExactHit` (209 µs):** hits spawn a per-redirect click-write goroutine contending for SQLite's single connection (`SetMaxOpenConns(1)`). PR #1 (`fix/batched-click-writer`) removes that per-request write contention directly.
2. **Deep prefixes queue on `SetMaxOpenConns(1)`:** `PrefixHitDepth4_16w` runs 5 sequential `GetLinkByPath` queries per request (`p99 = 7.9 ms` at 16 concurrent workers).
3. **Decision — do not add an in-memory link cache yet:**
   - Even at 16 concurrent workers (far above a homelab/family tailnet's steady load), `ExactHit_16w` p50 is `1.2 ms` and p99 is `4.6 ms` — well inside browser redirect latency and Tailscale `WhoIs`/WireGuard round-trips.
   - An in-memory link cache adds invalidation risk across `CreateLink`, `UpdateLink`, `DeleteLink`, `UpsertLink` (`ImportGolinks`), `UpdateNamespace`, `RenameNamespace`, and `DeleteNamespace`, plus stale reads if anything else modifies the database.
   - Re-evaluate only if real traffic shows SQLite lookup latency dominating `WhoIs` IPC. The two simpler steps to take first would be (a) merging PR #1's batched click writer and (b) replacing the sequential prefix-lookup loop with a single `SELECT ... WHERE namespace_id = ? AND short_path IN (?, ?, ...)` query.
