# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.3.0] - 2026-12-30

### Added

- Transactional append-only `audit_log` table (`003_audit_log.sql` with `BEFORE UPDATE`/`DELETE` triggers and `namespace_slug` snapshots), atomic `*WithAudit` store mutations, scoped `GET /.api/audit`, Admin UI panel, and regenerated `demo/`.
- Structured `log/slog` JSON request logging with sanitized `X-Request-Id`, low-cardinality `internal/obs` latency histograms, health-probe counters, and global-admin-only `GET /.api/metrics`.
- `tslinks backup` (online WAL-safe `VACUUM INTO` + `integrity_check` + `fsync` + atomic rename) and `tslinks restore` (verifies before swapping and removes stale `-wal`/`-shm` sidecars).
- Redirect path benchmarks (`internal/web/redirects_bench_test.go`) and `docs/benchmarks.md` documenting why link caching was deferred.
- 4 Architecture Decision Records under `docs/adr/` and expanded unit tests in `internal/auth`, `internal/store`, and `PUT` health-cache pruning.

### Fixed

- Replaced per-redirect goroutines with a bounded `ClickWriter` (`cap 4096`, batched transactional flushes, dropped/error counters, logged errors, graceful shutdown drain), kept `synchronous(NORMAL)` in DSN, separated `renameWG`, and waited on `runHealthLoop` before closing SQLite.
- Fixed typo in `docs/threat-model.md`.

### Changed

- Moved `JoinTargetURL` into `internal/slug/join.go` and removed the obsolete `internal/proxy` package.
- Tightened `README.md` top screen (one screenshot, one command), moved test names out to `SECURITY.md`/`docs/threat-model.md`, and renamed the 4 `TestP0*` tests to describe behavior.

## [0.2.0] - 2026-12-30

### Security

- Removed reverse-proxy mode (`mode: proxy`) because proxied content shared the same origin as `/.api/*` and targets were not checked against loopback or link-local addresses. Retained `proxy.JoinTargetURL`, removed `mode` from the links API, UI, import/export, and demo, and added SQLite migration `002_remove_proxy_mode.sql` to convert existing `proxy` links to `redirect` and enforce `CHECK (mode = 'redirect')`.
- Validated the `Host` header on every route (including `/.healthz` and `/.static/*`), allowing only the namespace slug, MagicDNS FQDN, tailnet IPs, `TSLINKS_EXTRA_HOSTS` (`extra_hosts`), and loopback names in `--listen-dev` mode; rejected others (including malformed or repeated headers) with HTTP `421`.
- Removed first-visitor admin bootstrap. New installs require `TSLINKS_ADMIN_LOGIN` (existing `admin_login` stored in SQLite is preserved); when unset, admin actions are denied and setup instructions are logged once.
- Denied cross-tailnet shared nodes (via `Hostinfo.ShareeNode()`, non-zero `Node.Sharer`, or foreign `MagicDNSSuffix`) under `tailnet` and `shared_tailnet` policies, blocked them from admin/owner rights and `tag:` allowlist matches, and permitted them only when explicitly allowlisted by login.
- Added `docs/threat-model.md`, aligned `README.md`/`SECURITY.md` with test-proven claims, and added `govulncheck@v1.11.0` to CI.

### Fixed

- Added typed store sentinel errors (`ErrInvalidReadPolicy`, `ErrInvalidEditPolicy`, `ErrInvalidLinkMode`) and sanitized unexpected `500` errors (logging raw details server-side).
- Handled namespace rename errors from `StopNamespace`, `os.Rename`, and `StartNamespace` with DB/directory rollback and replaced the fixed `250ms` sleep with deterministic response-flush synchronization.
- Bounded the health checker cache with O(1) LRU eviction (`defaultMaxEntries = 1024`) and pruned entries on link update/delete, namespace delete, and each health loop cycle.

### Changed

- Split `internal/web/server.go` into focused files (`server`, `middleware`, `pages`, `links_api`, `namespaces_api`, `redirects`).
- Generated `demo/` directly from `internal/web/templates/` and `internal/web/static/` via `scripts/build-demo` with a `localStorage`-backed `fetch()` mock, deleted hand-maintained `demo/demo.js`, and added a drift check in CI.
- Added 510 table-driven authorization matrix subtests in `internal/web/authz_test.go`.

## [0.1.3] - 2026-12-30

### Fixed

- Added global `[hidden] { display: none !important; }` rule in `app.css` and `demo/app.css` so `.notice` banners (`#proxy-warning`, `#link-error`, `#ns-error`, `#import-result`, `#oauth-note`) stay hidden when the HTML `hidden` attribute is set instead of being overridden by `display: flex`.

## [0.1.2] - 2026-12-30

### Added

- One-click namespace switcher in the dashboard header across all readable namespaces, plus direct **Open** links on every card in `/.admin`.
- Admin namespace slug renaming (`PUT /.api/namespaces/{slug}` with a new `slug`): preserves all links via numeric namespace ID, moves saved `tsnet` state directories, restarts the namespace runtime cleanly after flushing the HTTP response, and redirects to the new MagicDNS hostname.

## [0.1.1] - 2026-12-30

### Security

- Upgraded `golang.org/x/net` from `v0.62.0` to `v0.64.0` to fix `CVE-2026-97044` (HIGH, DoS via unrestricted DNS label length) flagged by Trivy container scanning.
- Upgraded `golang.org/x/crypto` from `v0.59.0` to `v0.60.0` (indirect).

## [0.1.0] - 2026-12-30

### Added

- Multi-namespace `tailscale.com/tsnet` short-link server in a single `CGO_ENABLED=0` static binary with centralized branding in `internal/brand/brand.go`.
- Pure-Go SQLite storage (`modernc.org/sqlite`) with WAL mode, foreign keys, embedded schema migrations, and single-writer connection pooling.
- Server-side Tailscale `WhoIs` identity resolution with automatic first-user admin bootstrap (or explicit `TSLINKS_ADMIN_LOGIN`) and per-namespace `read_policy` (`tailnet`, `owner_only`, `allowlist`) and `edit_policy` (`owner_only`, `shared_tailnet`, `allowlist`).
- Dynamic namespace lifecycle management (`internal/tsnetmgr`) with optional Tailscale OAuth (`TS_CLIENT_SECRET`, `TS_ADVERTISE_TAGS`) and interactive `NeedsLogin` URL tracking.
- Embedded zero-CDN micro-dashboard (`/`), namespace admin console (`/.admin`), REST API (`/.api/*`), and missing-link creation prompt for editors.
- Strict target URL validation (`http`/`https` only), CSRF/origin checks, `Content-Security-Policy` hardening, optional per-link `allow_path_append`, and opt-in reverse-proxy mode (`mode: proxy`) with hop-by-hop header stripping.
- Opt-in, SSRF-safe cached health checker (`internal/health`) with DNS-rebinding mitigation, redirect re-validation, bounded concurrency, and configurable interval (`TSLINKS_HEALTH_INTERVAL`, minimum `15s`).
- Lossless `tailscale/golink` JSON/JSONL import and export (`/.api/import`, `/.api/export`).
- Local `--listen-dev` preview mode, YAML + environment variable configuration (`internal/config`), and `config_test.go` coverage.
- Multi-stage distroless non-root `Dockerfile`, hardened `docker-compose.yml`, SHA-pinned GitHub Actions CI/Docker/Release workflows, Dependabot config, issue/PR templates, and documentation.
