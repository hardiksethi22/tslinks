# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Removed

- **Security:** Removed reverse-proxy mode (`mode: proxy`) because proxied content was served on the same origin as `/.api/*` and targets were not blocked against loopback or link-local addresses. Removed the HTTP reverse proxy from `internal/proxy` (retaining `JoinTargetURL`), removed the `mode` option from the links API, UI, import/export, and demo, and added SQLite migration `002_remove_proxy_mode.sql` to convert existing `proxy` links to `redirect` and enforce `CHECK (mode = 'redirect')`.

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
