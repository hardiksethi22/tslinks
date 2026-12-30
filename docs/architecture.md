# Architecture

`tslinks` embeds multiple isolated `tailscale.com/tsnet` nodes in a single Go binary, backed by one pure-Go SQLite database (`modernc.org/sqlite`) and an embedded zero-CDN web UI.

## Request Flow

```mermaid
flowchart LR
    Client["Tailnet Client"] --> TSNet["tsnet.Server (per namespace)"]
    TSNet --> WhoIs["LocalClient.WhoIs"]
    WhoIs --> Auth["internal/auth (Policy & Admin)"]
    Auth --> Web["internal/web (CSP, CSRF, Router)"]
    Web --> Store["internal/store (SQLite WAL)"]
    Web --> Redirect["302 Redirect (no-store)"]
    Web --> Proxy["internal/proxy (Opt-in Reverse Proxy)"]
    Web --> Health["internal/health (Cached Snapshot)"]
    Loop["Background Health Loop"] --> Health
    Health --> Targets["Tailscale / LAN Targets (SSRF-guarded)"]
```

Each namespace runs in its own goroutine inside `internal/tsnetmgr.Registry` with isolated state under `<data_dir>/tsnet/<slug>`. Starting, failing, or stopping one namespace does not interrupt sibling namespaces. Each node serves HTTP on `:80`, and optionally HTTPS on `:443` via `ListenTLS` when `enable_tls` is enabled (falling back to `:80` if TLS is unavailable).

## Package Layout

| Package | Responsibility |
| --- | --- |
| `cmd/tslinks` | CLI flags (`--config`, `--listen-dev`, `--version`), startup, health loop, graceful shutdown |
| `internal/brand` | Single source of truth for binary/display name, module path, image slug, and `Version` |
| `internal/config` | YAML loading, environment variable overrides, interval clamping, namespace validation/deduplication |
| `internal/slug` | RFC-1123 namespace validation, short-path normalization, reserved name/prefix checks, `http`/`https` URL validation |
| `internal/store` | Pure-Go SQLite (`WAL`, `busy_timeout=5000`, `foreign_keys=ON`, `synchronous=NORMAL`, `MaxOpenConns(1)`), embedded migrations |
| `internal/auth` | `TailscaleResolver` (`WhoIs` + admin bootstrap), `StaticResolver` (`--listen-dev`/tests), `CanRead`/`CanEdit`/`CanManage*` |
| `internal/tsnetmgr` | Isolated per-namespace `tsnet.Server` lifecycle registry, status tracking, login URL extraction |
| `internal/health` | Opt-in SSRF-safe cached `HEAD` (fallback `GET` on `405`/`501`) probes with DNS-rebinding mitigation |
| `internal/proxy` | Opt-in per-link reverse proxy with hop-by-hop header stripping and `X-Forwarded-*` headers |
| `internal/web` | Embedded templates/static assets, CSP/CSRF middleware, REST API, `golink` JSON/JSONL import/export, short-link dispatch |

## SQLite Schema

Migrations live in `internal/store/migrations/` (currently `001_init.sql`):

- **`schema_migrations`**: `version` (`INTEGER PRIMARY KEY`), `applied_at` (`TEXT NOT NULL`).
- **`namespaces`**: `id` (`INTEGER PRIMARY KEY AUTOINCREMENT`), `slug` (`TEXT NOT NULL UNIQUE`), `display_name` (`TEXT NOT NULL`), `description`, `owner_login`, `read_policy` (`CHECK IN ('tailnet', 'owner_only', 'allowlist')`, default `'tailnet'`), `edit_policy` (`CHECK IN ('owner_only', 'shared_tailnet', 'allowlist')`, default `'owner_only'`), `allowlist_json` (default `'[]'`), `show_health_dots` (`INTEGER`, default `0`), `created_at`, `updated_at`.
- **`links`**: `id` (`INTEGER PRIMARY KEY AUTOINCREMENT`), `namespace_id` (`REFERENCES namespaces(id) ON DELETE CASCADE`), `short_path`, `target_url`, `title`, `description`, `tags_json` (default `'[]'`), `mode` (`CHECK IN ('redirect', 'proxy')`, default `'redirect'`), `allow_path_append` (`INTEGER`, default `0`), `click_count` (default `0`), `last_clicked_at` (nullable), `created_by`, `updated_by`, `created_at`, `updated_at`, with `UNIQUE(namespace_id, short_path)`.
- **Index**: `idx_links_ns_rank` on `links(namespace_id, click_count DESC, short_path ASC)`.
- **`settings`**: `key` (`TEXT PRIMARY KEY`), `value`, `updated_at` (stores bootstrapped `admin_login`).

## HTTP & API Routes

All responses include `Content-Security-Policy`, `X-Content-Type-Options: nosniff`, and `Referrer-Policy: strict-origin-when-cross-origin`.

| Route | Methods | Auth | Notes |
| --- | --- | --- | --- |
| `/.healthz` | `GET`, `HEAD` | None | Returns JSON `{"namespace","status":"ok","version"}` |
| `/.static/<file>` | `GET`, `HEAD` | None | Embedded `.css`, `.js`, `.svg` assets (`Cache-Control: public, max-age=3600`); blocks `..` and `/` |
| `/` | `GET`, `HEAD` | `CanRead` | Micro-dashboard with embedded JSON bootstrap |
| `/.admin` | `GET`, `HEAD` | Admin or namespace owner | Namespace management & OAuth dynamic creation UI |
| `/<short_path>[/<rest>]` | `GET`, `HEAD` | `CanRead` | Exact match first, then longest prefix with `allow_path_append=1`; `redirect` (`302`, `no-store`) or `proxy`; async click increment; offers creation form (`404`) to editors on unknown paths |
| `/.api/links` | `GET` | `CanRead` | Lists namespace links; optional `?q=` search and `?tag=` exact tag filter; includes cached `health` map when `show_health_dots` is enabled |
| `/.api/links` | `POST` | `CanEdit` + CSRF | Creates a link (`201 Created`) |
| `/.api/links/{id}` | `PUT`, `DELETE` | `CanEdit` + CSRF | Updates or deletes a link scoped to the current namespace |
| `/.api/export` | `GET` | `CanRead` | Downloads `golink`-compatible JSON array (or JSONL with `?format=jsonl`) |
| `/.api/import` | `POST` | `CanEdit` + CSRF | Upserts `golink` JSON/JSONL payload (max 5 MiB); skips invalid entries and reports them in `errors` |
| `/.api/health` | `GET` | `CanRead` | Returns cached health probe snapshot for namespace links (empty `{}` when disabled) |
| `/.api/namespaces` | `GET` | Admin or namespace owner | Lists manageable namespaces, runtime status, and `can_create_dynamic` |
| `/.api/namespaces` | `POST` | Global admin + CSRF | Creates namespace and starts its `tsnet` runtime |
| `/.api/namespaces/{slug}` | `PUT` | Admin or owner + CSRF | Updates metadata, policies, allowlist, and `show_health_dots` (only global admin may change `owner_login`) |
| `/.api/namespaces/{slug}` | `DELETE` | Global admin + CSRF | Stops runtime and deletes namespace (cascades to its links) |

Reserved namespace slugs: `admin`, `api`, `assets`, `healthz`, `localhost`, `magicdns`, `static`, `tailscale`, `tslinks`, `well-known`.
Reserved short-path first segments: `.admin`, `.api`, `.healthz`, `.static`, `.well-known`.

## Health Probing & Reverse Proxy Behavior

- **Health probes** run in the background loop every `health_interval` seconds (when `> 0`) for namespaces with `show_health_dots` enabled. Probes send `HEAD` (falling back to `GET` on `405` or `501`), use a 3s timeout, max 4 concurrent probes, max 5 redirects, and treat HTTP `200`–`399` as `up`. Loopback, link-local/cloud metadata, unspecified, and multicast IPs are blocked before dialing; validated IPs are dialed directly to prevent DNS rebinding.
- **Reverse proxying** is strictly opt-in per link (`mode: proxy`). It strips `Connection`, `Keep-Alive`, `Proxy-Authenticate`, `Proxy-Authorization`, `Te`, `Trailers`, `Transfer-Encoding`, `Upgrade`, and any header listed in `Connection`; sets `X-Forwarded-*`; preserves/merges query strings; and returns `502 Bad Gateway` on upstream errors.
