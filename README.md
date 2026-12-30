# tslinks

[![CI](https://github.com/hardiksethi22/tslinks/actions/workflows/ci.yml/badge.svg)](https://github.com/hardiksethi22/tslinks/actions/workflows/ci.yml)
[![Demo](https://img.shields.io/badge/Live%20Demo-GitHub%20Pages-0ea5e9)](https://hardiksethi22.github.io/tslinks/)
[![Release](https://img.shields.io/github/v/release/hardiksethi22/tslinks)](https://github.com/hardiksethi22/tslinks/releases)
[![GitHub stars](https://img.shields.io/github/stars/hardiksethi22/tslinks)](https://github.com/hardiksethi22/tslinks/stargazers)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Host clean, single-label MagicDNS shortlinks like `http://homelab/photos` and `http://family/docs` across multiple namespaces from one binary — with zero Split DNS, zero port 53, and zero private CA certs.**

Built for homelabs, families, and small teams on Tailscale who outgrew a single `go/` namespace and want per-namespace read/edit policies backed by `WhoIs` and embedded SQLite.

![tslinks dashboard](docs/screenshots/dashboard-desktop.png)

Try it in one command (local dev preview, no `tsnet` required):

```bash
go run ./cmd/tslinks --listen-dev 127.0.0.1:8081
```

Or open the [live browser demo](https://hardiksethi22.github.io/tslinks/). Independent open-source project, not affiliated with or endorsed by Tailscale Inc.

If tslinks is useful for your tailnet, consider giving it a star on [GitHub](https://github.com/hardiksethi22/tslinks).

## More Views

| Admin & Namespaces (`/.admin`) | Mobile Dashboard |
| --- | --- |
| ![tslinks admin](docs/screenshots/admin-desktop.png) | <img src="docs/screenshots/dashboard-mobile.png" alt="tslinks mobile dashboard" width="280" /> |

## Install & Run

### Docker

```bash
docker run --rm -d \
  --name tslinks \
  --read-only \
  --cap-drop=ALL \
  --security-opt=no-new-privileges \
  -e TSLINKS_NAMESPACES=homelab,personal \
  -e TSLINKS_ADMIN_LOGIN=you@example.com \
  -v tslinks-data:/data \
  ghcr.io/hardiksethi22/tslinks:0.3.0
```

### Go Install & Prebuilt Binaries

```bash
go install github.com/hardiksethi22/tslinks/cmd/tslinks@v0.3.0
TSLINKS_NAMESPACES=homelab,personal TSLINKS_ADMIN_LOGIN=you@example.com TSLINKS_DATA_DIR=./data tslinks
```

Static `CGO_ENABLED=0` archives (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`) and `SHA256SUMS.txt` are published on [GitHub Releases](https://github.com/hardiksethi22/tslinks/releases/tag/v0.3.0).

## Configuration Highlights

- `TSLINKS_DATA_DIR`: SQLite DB and per-namespace `tsnet` state dir (default `./data`)
- `TSLINKS_NAMESPACES`: comma-separated RFC-1123 bootstrap namespace slugs
- `TSLINKS_ADMIN_LOGIN`: required on fresh installs to enable admin actions (first-visitor bootstrap is disabled)
- `TS_AUTHKEY` / `TS_CLIENT_SECRET` + `TS_ADVERTISE_TAGS`: optional pre-auth key or OAuth credentials for dynamic namespaces in `/.admin`
- `TSLINKS_EXTRA_HOSTS`: optional additional allowed `Host` header entries

See [docs/configuration.md](docs/configuration.md) for all flags, environment variables, policies, and `golink` import/export examples.

## Security Model

- **Server-side `WhoIs` authorization:** Enforces `read_policy`/`edit_policy` per namespace, disables first-visitor admin bootstrap, and denies cross-tailnet shared nodes unless explicitly allowlisted.
- **Strict request boundaries:** `Host` allowlist validation (`421` otherwise), CSRF checks, strict zero-CDN CSP (`frame-ancestors 'none'`), and redirect-only targets (`http://`/`https://`; reverse-proxy mode removed).
- **SSRF-safe health probes:** Optional link health dots block loopback, link-local, metadata, unspecified, and multicast targets and bound cache size with LRU eviction.

See [SECURITY.md](SECURITY.md) for the test-backed security guarantees and [docs/threat-model.md](docs/threat-model.md) for attackers, assumptions, and non-goals.

## Documentation

- [Architecture](docs/architecture.md) & [Architecture Decision Records](docs/adr/)
- [Configuration](docs/configuration.md)
- [Threat Model](docs/threat-model.md)
- [Deploy on Oracle Cloud (OCI ARM)](docs/deploy-oci.md)
- [Contributing](CONTRIBUTING.md) · [Code of Conduct](CODE_OF_CONDUCT.md) · [Changelog](CHANGELOG.md)

## License

[MIT](LICENSE)
