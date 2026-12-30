# tslinks

[![CI](https://github.com/hardiksethi22/tslinks/actions/workflows/ci.yml/badge.svg)](https://github.com/hardiksethi22/tslinks/actions/workflows/ci.yml)
[![Demo](https://img.shields.io/badge/Live%20Demo-GitHub%20Pages-0ea5e9)](https://hardiksethi22.github.io/tslinks/)
[![Release](https://img.shields.io/github/v/release/hardiksethi22/tslinks)](https://github.com/hardiksethi22/tslinks/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8.svg?logo=go&logoColor=white)](go.mod)

Single-binary, multi-namespace `golink` server built on `tailscale.com/tsnet` and pure-Go SQLite (`modernc.org/sqlite`) for clean single-label MagicDNS shortlinks across your homelab and family.

> **Try it now:** [Interactive Demo (GitHub Pages)](https://hardiksethi22.github.io/tslinks/) — explore `homelab` / `personal` namespaces, `/` instant search, health dots, link CRUD, `golink` import/export, and the Admin view in your browser (`localStorage`).
>
> **Independent open-source project, not affiliated with or endorsed by Tailscale Inc.**

## Screenshots

| Namespace Dashboard (`http://homelab/`) | Admin & Namespaces (`/.admin`) |
| --- | --- |
| ![tslinks dashboard](docs/screenshots/dashboard-desktop.png) | ![tslinks admin](docs/screenshots/admin-desktop.png) |

<p align="center">
  <img src="docs/screenshots/dashboard-mobile.png" alt="tslinks mobile dashboard" width="280" />
</p>

## Install & Quickstart

### Go install

```bash
go install github.com/hardiksethi22/tslinks/cmd/tslinks@v0.1.3
TSLINKS_NAMESPACES=homelab,personal TSLINKS_DATA_DIR=./data tslinks
```

### Prebuilt binaries

Download the archive for your OS/architecture (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`) and `SHA256SUMS.txt` from [GitHub Releases](https://github.com/hardiksethi22/tslinks/releases/tag/v0.1.3):

```bash
tar -xzf tslinks_0.1.3_linux_amd64.tar.gz
sha256sum -c --ignore-missing SHA256SUMS.txt
TSLINKS_NAMESPACES=homelab,personal TSLINKS_DATA_DIR=./data ./tslinks_0.1.3_linux_amd64/tslinks
```

### Docker & Docker Compose

```bash
docker run --rm -d \
  --name tslinks \
  --read-only \
  --cap-drop=ALL \
  --security-opt=no-new-privileges \
  -e TSLINKS_NAMESPACES=homelab,personal \
  -v tslinks-data:/data \
  ghcr.io/hardiksethi22/tslinks:0.1.3
```

Or using [docker-compose.yml](docker-compose.yml):

```bash
docker compose up -d
```

Runs non-root (`65532:65532`) on a read-only root filesystem with `cap_drop: [ALL]` and a persistent `/data` volume.

### Local dev preview (no `tsnet`)

```bash
tslinks --listen-dev 127.0.0.1:8081
```

Visit `http://homelab/` (or `http://127.0.0.1:8081/` in dev mode) for the keyboard-first micro-dashboard (`/` focuses search), `http://homelab/photos` to redirect, or `http://homelab/.admin` to manage namespaces and policies.

## Why tslinks?

| Capability | `tailscale/golink` | Reverse proxy + Split DNS | `tslinks` |
| --- | --- | --- | --- |
| Single-label MagicDNS URLs (`http://lab/photos`) | One hostname (`go/`) | Split DNS + port 53 + CA certs | Multiple isolated `tsnet` namespaces in one binary |
| Zero Split DNS / port 53 / private CA needed | Yes | No | Yes |
| Per-namespace read/edit policies (`WhoIs`) | Single shared tailnet | External SSO required | Built-in (`tailnet`, `owner_only`, `shared_tailnet`, `allowlist`) |
| Dynamic namespaces from UI via OAuth | No | Manual | Yes (`TS_CLIENT_SECRET` + `TS_ADVERTISE_TAGS`) |
| Opt-in link health dots & `golink` JSON import | No | External monitor | Built-in SSRF-safe probes + `golink` import/export |
| Storage | SQLite | Config files | Embedded pure-Go SQLite (WAL mode, `CGO_ENABLED=0`) |

## Configuration Summary

- `TSLINKS_DATA_DIR`: persistent state & SQLite directory (default `./data`; per-namespace `tsnet` state lives under `<data_dir>/tsnet/<slug>`)
- `TSLINKS_NAMESPACES`: comma-separated static bootstrap namespace slugs (RFC-1123 single DNS labels)
- `TSLINKS_AUTHKEY` / `TS_AUTHKEY`: optional auth key for initial node registration (`TSLINKS_AUTHKEY` wins when both are set)
- `TS_CLIENT_SECRET` + `TS_ADVERTISE_TAGS`: optional Tailscale OAuth secret & tags for dynamic namespace creation in `/.admin`
- `TSLINKS_ADMIN_LOGIN`: required on new installs to enable admin actions (an existing `admin_login` stored in SQLite is preserved; first-visitor bootstrap is disabled)
- `TSLINKS_EXTRA_HOSTS`: comma-separated extra `Host` header values permitted in addition to the namespace slug, MagicDNS FQDN, and tailnet IPs
- `TSLINKS_ENABLE_TLS`: enable `ListenTLS(":443")` when Tailscale HTTPS is enabled on the tailnet
- `TSLINKS_HEALTH_INTERVAL`: background health probe interval for namespaces with `show_health_dots` enabled (default `60s`; `0` disables; minimum non-zero `15s`)

See [docs/configuration.md](docs/configuration.md) for YAML keys, CLI flags, OAuth setup, namespace policies, and `golink` import/export examples, and [docs/architecture.md](docs/architecture.md) for the request flow, SQLite schema, and API routes.

## Security & Trust Model

- **Host header validation (`421`):** Every route (including `/.healthz` and `/.static/*`) allows only the namespace slug, its MagicDNS FQDN, its tailnet IPs, `TSLINKS_EXTRA_HOSTS`, and loopback names in `--listen-dev` mode (`TestP0HostHeaderValidation`).
- **Server-side `WhoIs` authorization:** Routes resolve caller identity via `WhoIs`, disable first-visitor admin bootstrap, deny cross-tailnet shared nodes unless explicitly allowlisted, and enforce `read_policy`/`edit_policy` across all routes and methods (`TestAuthorizationMatrix`, `TestP0NoFirstVisitorAdminBootstrap`, `TestP0DenySharedNodesUnlessAllowlisted`).
- **CSRF & CSP hardening:** Mutating endpoints enforce `POST`/`PUT`/`DELETE`, `Sec-Fetch-Site: same-origin` / `X-TSLinks-Request: 1`, and `Origin` checks, and ship a strict zero-CDN `Content-Security-Policy` with `frame-ancestors 'none'` (`TestPermissionsAndCSRFEnforcement`).
- **Redirect-only targets:** Reverse-proxy mode is removed (existing `proxy` rows migrate to `redirect` via `002_remove_proxy_mode.sql`). Target URLs are strictly `http://` or `https://`, and `allow_path_append` rejects `..` traversal (`TestP0RejectProxyModeAPI`, `TestMigration002ConvertsProxyLinksToRedirect`, `TestJoinTargetURLRejectsTraversalAndBadSchemes`).
- **SSRF-safe, bounded health dots:** Opt-in health probes block loopback, link-local/cloud metadata, unspecified, and multicast IPs, resolve and dial the validated IP directly, bound the cache via LRU eviction (default 1024), and prune deleted links (`TestCheckIPPolicy`, `TestCheckerBlocksSSRFTargets`, `TestCheckerBoundedCacheDeleteAndPrune`, `TestDeleteAndUpdateLinkPruneHealthCache`).
- **Isolated naming & packaging:** Binary name, CLI root, module path, image slug, and version are centralized in [internal/brand/brand.go](internal/brand/brand.go).

See [SECURITY.md](SECURITY.md) for reporting vulnerabilities and [docs/threat-model.md](docs/threat-model.md) for attackers, assumptions, and non-goals.

## Documentation & Community

- [Architecture](docs/architecture.md)
- [Configuration](docs/configuration.md)
- [Threat Model](docs/threat-model.md)
- [Deploy on Oracle Cloud (OCI ARM)](docs/deploy-oci.md)
- [Contributing](CONTRIBUTING.md)
- [Security Policy](SECURITY.md)
- [Code of Conduct](CODE_OF_CONDUCT.md)
- [Changelog](CHANGELOG.md)

## License

[MIT](LICENSE)
