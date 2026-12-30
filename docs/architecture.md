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
    Web --> Health["internal/health (LRU-bounded Snapshot)"]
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
| `internal/auth` | `TailscaleResolver` (`WhoIs`, shared-node detection, configured/stored admin lookup), `StaticResolver` (`--listen-dev`/tests), `CanRead`/`CanEdit`/`CanManage*` |
| `internal/tsnetmgr` | Isolated per-namespace `tsnet.Server` lifecycle registry, status tracking (`IPs`, `MagicDNSSuffix`), login URL extraction |
| `internal/health` | Opt-in SSRF-safe, LRU-bounded cached `HEAD` (fallback `GET` on `405`/`501`) probes with DNS-rebinding mitigation and `Delete`/`Prune` |
| `internal/proxy` | Target URL validation and safe path joining (`JoinTargetURL`) |
| `internal/web` | Embedded templates/static assets split across `server`, `middleware`, `pages`, `links_api`, `namespaces_api`, `redirects`, and `golink_import` |

## SQLite Schema

Migrations live in `internal/store/migrations/` (`001_init.sql`, `002_remove_proxy_mode.sql`):

- **`schema_migrations`**: `version` (`INTEGER PRIMARY KEY`), `applied_at` (`TEXT NOT NULL`).
- **`namespaces`**: `id` (`INTEGER PRIMARY KEY AUTOINCREMENT`), `slug` (`TEXT NOT NULL UNIQUE`), `display_name` (`TEXT NOT NULL`), `description`, `owner_login`, `read_policy` (`CHECK IN ('tailnet', 'owner_only', 'allowlist')`, default `'tailnet'`), `edit_policy` (`CHECK IN ('owner_only', 'shared_tailnet', 'allowlist')`, default `'owner_only'`), `allowlist_json` (default `'[]'`), `show_health_dots` (`INTEGER`, default `0`), `created_at`, `updated_at`.
- **`links`**: `id` (`INTEGER PRIMARY KEY AUTOINCREMENT`), `namespace_id` (`REFERENCES namespaces(id) ON DELETE CASCADE`), `short_path`, `target_url`, `title`, `description`, `tags_json` (default `'[]'`), `mode` (`CHECK (mode = 'redirect')`, default `'redirect'`), `allow_path_append` (`INTEGER`, default `0`), `click_count` (default `0`), `last_clicked_at` (nullable), `created_by`, `updated_by`, `created_at`, `updated_at`, with `UNIQUE(namespace_id, short_path)`.
- **Index**: `idx_links_ns_rank` on `links(namespace_id, click_count DESC, short_path ASC)`.
- **`settings`**: `key` (`TEXT PRIMARY KEY`), `value`, `updated_at` (retains any existing `admin_login` from earlier installs).

## HTTP & API Routes

All responses include `Content-Security-Policy`, `X-Content-Type-Options: nosniff`, and `Referrer-Policy: strict-origin-when-cross-origin`.

| Route | Methods | Auth | Notes |
| --- | --- | --- | --- |
| `/.healthz` | `GET`, `HEAD` | None | Returns JSON `{"namespace","status":"ok","version"}` |
| `/.static/<file>` | `GET`, `HEAD` | None | Embedded `.css`, `.js`, `.svg` assets (`Cache-Control: public, max-age=3600`); blocks `..` and `/` |
| `/` | `GET`, `HEAD` | `CanRead` | Micro-dashboard with embedded JSON bootstrap |
| `/.admin` | `GET`, `HEAD` | Admin or namespace owner | Namespace management & OAuth dynamic creation UI |
| `/<short_path>[/<rest>]` | `GET`, `HEAD` | `CanRead` | Exact match first, then longest prefix with `allow_path_append=1`; `302` redirect (`no-store`); async click increment; offers creation form (`404`) to editors on unknown paths |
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

## Health Probing Behavior

- **Health probes** run in the background loop every `health_interval` seconds (when `> 0`) for namespaces with `show_health_dots` enabled, and prune stale URLs at the end of every cycle (as well as on link update/delete and namespace delete). Probes send `HEAD` (falling back to `GET` on `405` or `501`), use a 3s timeout, max 4 concurrent probes, max 5 redirects, LRU cache cap of `1024`, and treat HTTP `200`–`399` as `up`. Loopback, link-local/cloud metadata, unspecified, and multicast IPs are blocked before dialing; validated IPs are dialed directly to prevent DNS rebinding.
- **Reverse-proxy mode** was removed in favor of redirect-only links; see `CHANGELOG.md` and `docs/threat-model.md`.
