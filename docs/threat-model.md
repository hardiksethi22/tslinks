# Threat Model

`tslinks` is a multi-namespace short-link server running inside a Tailscale tailnet via `tailscale.com/tsnet`. It is designed for homelabs, families, and small teams where every namespace has its own MagicDNS hostname and isolated `tsnet` identity.

## Assets

- **Link registry and metadata** (`<data_dir>/tsnet` and `<data_dir>/tslinks.db`): short paths, internal service URLs, titles, descriptions, tags, and click counts.
- **Namespace policies and admin control**: who can read, edit, rename, create, or delete namespaces.
- **`tsnet` node keys and optional Tailscale OAuth secret** (`TS_AUTHKEY`, `TS_CLIENT_SECRET`): identities on the tailnet.
- **Host / container runtime and internal HTTP services** reachable from the `tslinks` process (used only for opt-in health checks).

## Attackers Considered

1. **Unprivileged peer on the same tailnet** attempting to read `owner_only` / `allowlist` namespaces, edit links, rename namespaces, or escalate to global admin.
2. **Tagged service/CI node** on the same tailnet attempting to bootstrap admin, own a namespace, or edit under `shared_tailnet`.
3. **Cross-tailnet user accessing a shared node** (via Tailscale node sharing) attempting to pass `tailnet` / `shared_tailnet` policies, spoof `tag:` allowlist entries, or collide with `owner_login` / `admin_login`.
4. **Malicious web page in an authenticated user's browser** attempting CSRF, cross-origin reads/writes, framing/clickjacking, or DNS rebinding against `tslinks`.
5. **Untrusted `golink` import payload or link target** containing `javascript:`, `data:`, `file:`, `vbscript:`, path traversal (`..`), or legacy `mode: "proxy"` fields.
6. **Internal/cloud-metadata target in opt-in health checks** (`127.0.0.0/8`, `::1/128`, `169.254.0.0/16`, `fe80::/10`, `0.0.0.0/8`, multicast, or DNS resolving to those ranges).

## Defended Boundaries

| Threat | Mitigation | Test Evidence |
| --- | --- | --- |
| Foreign `Host` header / DNS rebinding | Allow only namespace slug, MagicDNS FQDN, tailnet IPs, `TSLINKS_EXTRA_HOSTS` (`extra_hosts`), and loopback in `--listen-dev`; reject others (including malformed/repeated `Host`) with `421` before routing | `TestHostHeaderRejectsUnlistedAndMalformedHosts` |
| Unauthorized route/policy access | Server-side `WhoIs` resolution and `CanRead`/`CanEdit`/`CanManage*` checks across all routes and methods | `TestAuthorizationMatrix`, `TestPolicies` |
| First-visitor admin takeover on fresh install | First-visitor bootstrap removed; requires `TSLINKS_ADMIN_LOGIN` (preserves pre-existing DB `admin_login`), logs setup instructions once, denies admin actions when unset | `TestFreshInstallDeniesAdminUntilConfigured`, `TestTailscaleResolverAdminAndTagged` |
| Cross-tailnet shared node access | Detect `Hostinfo.ShareeNode()`, non-zero `Node.Sharer`, and foreign `MagicDNSSuffix`; mark `Shared`, never grant admin/owner or `tag:` matches, deny unless login is explicitly allowlisted | `TestSharedNodesDeniedUnlessExplicitlyAllowlisted`, `TestAuthorizationMatrix` |
| CSRF and framing attacks | Reject missing `X-TSLinks-Request: 1` (without `Sec-Fetch-Site: same-origin`), non-`same-origin` `Sec-Fetch-Site`, and mismatched `Origin`; set `frame-ancestors 'none'` and strict zero-CDN CSP | `TestPermissionsAndCSRFEnforcement` |
| Same-origin proxy XSS / SSRF | Reverse-proxy mode removed; SQLite migration `002_remove_proxy_mode.sql` converts existing rows to `redirect` and enforces `CHECK (mode = 'redirect')`; API rejects `mode` | `TestLinksAPIRejectsRemovedProxyMode`, `TestMigration002ConvertsProxyLinksToRedirect` |
| Dangerous schemes and path traversal | Only absolute `http://` and `https://` targets accepted; `JoinTargetURL` rejects `..` traversal segments | `TestStoreWALMigrationsAndCRUD`, `TestJoinTargetURLRejectsTraversalAndBadSchemes`, `TestGolinkImportExportRoundtrip` |
| Internal error leakage | `writeStoreError` classifies typed sentinel errors only, logs unexpected errors server-side, and returns `"internal server error"` | `TestWriteStoreErrorUsesTypedErrorsAndSanitizesInternal` |
| SSRF & unbounded health cache | Block loopback, link-local/metadata, unspecified, and multicast IPs; dial validated IP directly; LRU-cap cache (default 1024) and prune deleted links | `TestCheckIPPolicy`, `TestCheckerBlocksSSRFTargets`, `TestCheckerBoundedCacheDeleteAndPrune`, `TestDeleteAndUpdateLinkPruneHealthCache` |

## Explicitly Not Defended

- **Compromised host, container runtime, or `/data` volume:** Anyone who can read `<data_dir>` can read all links, overwrite `admin_login` in SQLite, and steal `tsnet` node keys.
- **Compromised Tailscale control plane or local `tailscaled`/Tailnet ACL misconfiguration:** `tslinks` trusts `WhoIs` and `Status().CurrentTailnet` reported by its `tsnet` node.
- **Malicious `http://` or `https://` destinations added by an authorized editor:** `tslinks` validates URL schemes, not whether an allowed editor redirects users to a phishing site or an internal LAN web page.
- **Cross-tailnet login collisions when explicitly allowlisted:** If an admin explicitly adds an email to `allowlist`, a shared-node caller reporting that exact `LoginName` is allowed to read/edit under that `allowlist` policy (never as admin, owner, or via `tag:`).
- **CSP `style-src 'unsafe-inline'`:** Allowed only for inline styles; scripts remain restricted to `'self'`.
- **Rate limiting / DoS by authenticated tailnet readers:** There is no per-user request rate limit on redirects, API reads, or click counter writes.
- **`--listen-dev` exposure:** `--listen-dev` disables `tsnet` authentication and binds a static admin identity (`dev@localhost`). It must never be bound to an untrusted interface or used in production.
- **Health probe availability side effects:** An authorized editor adding links to a namespace with `show_health_dots` enabled can trigger `HEAD`/`GET` requests to permitted Tailscale/RFC 1918/public targets (with a 3s timeout and concurrency cap of 4).
- **Live multi-tailnet node-sharing verification:** Node-sharing rejection is verified against Tailscale `v1.106.8` source definitions and unit tests; it has not been tested end-to-end against two separate live tailnets.
