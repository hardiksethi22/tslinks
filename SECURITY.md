# Security Policy

## Supported Versions

| Version | Supported |
| --- | --- |
| `0.1.x` | Yes |

## Reporting a Vulnerability

Please report security vulnerabilities privately using [GitHub Security Advisories](https://github.com/hardiksethi22/tslinks/security/advisories/new) (maintained by `@hardiksethi22`).

Do **not** open a public GitHub issue, pull request, or comment containing exploit details. Include:

- Affected `tslinks` version or commit SHA
- Deployment mode (`tsnet`, Docker, or `--listen-dev`)
- Steps to reproduce and potential impact
- Suggested remediation, if you have one

We will acknowledge reports and coordinate fixes and disclosure privately before publishing advisories.

## Security & Trust Model

`tslinks` is designed for self-hosted Tailscale tailnets and enforces the following boundaries in code:

1. **Authentication & Authorization (`WhoIs`):**
   - Every HTML and `/.api/*` route (except `/.healthz` and `/.static/*`) resolves caller identity via the namespace's `tsnet.Server.LocalClient().WhoIs` lookup.
   - `read_policy` (`tailnet`, `owner_only`, `allowlist`) and `edit_policy` (`owner_only`, `shared_tailnet`, `allowlist`) are enforced server-side (`403 Forbidden` on unauthorized access).
   - Tagged nodes cannot bootstrap admin access, cannot own namespaces, and cannot edit under `shared_tailnet`; they can only match explicit `tag:` entries in `allowlist`.
   - When `TSLINKS_ADMIN_LOGIN` / `admin_login` is unset, the first authenticated non-tagged tailnet user is atomically recorded as admin in SQLite `settings`.
   - `--listen-dev` bypasses `tsnet` and assigns a static local admin identity (`dev@localhost`). It must never be exposed or used in production.

2. **CSRF & Browser Hardening:**
   - Mutating API endpoints accept only `POST`, `PUT`, or `DELETE`.
   - Requests with a `Sec-Fetch-Site` header other than `same-origin`, or an `Origin` header whose host does not match `Host`, are rejected with `403`.
   - Mutating requests must present `X-TSLinks-Request: 1` or `Sec-Fetch-Site: same-origin`.
   - Responses set `X-Content-Type-Options: nosniff`, `Referrer-Policy: strict-origin-when-cross-origin`, and a zero-CDN `Content-Security-Policy` (`default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; base-uri 'self'; form-action 'self'; frame-ancestors 'none'`).

3. **Target URLs & Reverse Proxy Mode:**
   - Target URLs must be absolute `http://` or `https://` URLs with a non-empty host and no control characters (`javascript:`, `data:`, `vbscript:`, `file:`, and other schemes are rejected).
   - Short-link redirects are HTTP `302` with `Cache-Control: no-store`.
   - Reverse-proxy mode (`mode: proxy`) is strictly opt-in per link, strips RFC 7230/9110 hop-by-hop headers (plus any headers named in `Connection`), sets `X-Forwarded-*` headers, and forwards directly to the target configured by an authorized namespace editor. Because homelab services typically run on Tailscale or LAN addresses, proxy targets are **not** restricted by the health-checker IP blocklist; grant edit permissions only to trusted users.

4. **SSRF-Safe Health Probes:**
   - Health checks are disabled per namespace by default (`show_health_dots = 0`) and skipped globally when `health_interval = 0`.
   - Probes allow Tailscale (`100.64.0.0/10`, `fd7a:115c:a1e0::/48`) and RFC 1918 homelab targets while blocking loopback (`127.0.0.0/8`, `::1/128`), link-local / cloud metadata (`169.254.0.0/16`, `fe80::/10`), unspecified (`0.0.0.0/8`, `::/128`), and multicast addresses.
   - The HTTP dialer resolves hostnames, validates every returned IP, and dials the validated IP directly to mitigate DNS rebinding. Redirect hops are capped at 5, re-validated for `http`/`https` scheme and IP policy, concurrency is bounded to 4, and probes default to a 3-second timeout.

5. **Container Hardening:**
   - Official container images run as non-root `65532:65532` on `gcr.io/distroless/static-debian12:nonroot`.
   - [docker-compose.yml](docker-compose.yml) runs with `read_only: true`, `cap_drop: [ALL]`, and `no-new-privileges:true`, storing state only in `/data`.
