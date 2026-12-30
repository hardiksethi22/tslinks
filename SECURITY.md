# Security Policy

## Supported Versions

| Version | Supported |
| --- | --- |
| `0.2.x` | Yes |

## Reporting a Vulnerability

Please report security vulnerabilities privately using [GitHub Security Advisories](https://github.com/hardiksethi22/tslinks/security/advisories/new) (maintained by `@hardiksethi22`).

Do **not** open a public GitHub issue, pull request, or comment containing exploit details. Include:

- Affected `tslinks` version or commit SHA
- Deployment mode (`tsnet`, Docker, or `--listen-dev`)
- Steps to reproduce and potential impact
- Suggested remediation, if you have one

We will acknowledge reports and coordinate fixes and disclosure privately before publishing advisories.

## Security & Trust Model

Every claim below corresponds to automated tests in this repository. For attackers, assumptions, and non-goals, see [docs/threat-model.md](docs/threat-model.md).

1. **Host Header Validation (`421 Misdirected Request`):**
   - Every route (including `/.healthz` and `/.static/*`) validates the `Host` header before routing.
   - Allowed values: namespace slug, `<slug>.<MagicDNSSuffix>`, namespace tailnet IPs (from `tsnetmgr.Status`), entries in `TSLINKS_EXTRA_HOSTS` / `extra_hosts`, and loopback names (`localhost`, `127.0.0.1`, `::1`) in `--listen-dev` mode only.
   - Port, case, and a single trailing dot are ignored; empty, malformed, double-dot, userinfo, and repeated `Host` headers are rejected with HTTP `421` (`TestHostHeaderRejectsUnlistedAndMalformedHosts`).

2. **Authentication & Authorization (`WhoIs`):**
   - Every HTML and `/.api/*` route (except `/.healthz` and `/.static/*`) resolves caller identity via `tsnet.Server.LocalClient().WhoIs` (or `StaticResolver` in `--listen-dev` / tests) and enforces `read_policy` (`tailnet`, `owner_only`, `allowlist`) and `edit_policy` (`owner_only`, `shared_tailnet`, `allowlist`) server-side (`TestAuthorizationMatrix`, `TestPolicies`).
   - First-visitor admin bootstrap is disabled. New installs require `TSLINKS_ADMIN_LOGIN` / `admin_login` (an `admin_login` already persisted in SQLite is preserved); when neither is set, setup instructions are logged once and admin actions are denied (`TestFreshInstallDeniesAdminUntilConfigured`, `TestTailscaleResolverAdminAndTagged`).
   - Cross-tailnet shared nodes (detected via `Hostinfo.ShareeNode()`, non-zero `Node.Sharer`, or a `Node.Name` outside `CurrentTailnet.MagicDNSSuffix`) are marked `Shared`, never receive admin or owner rights, ignore `tag:` allowlist entries, and are denied under `tailnet` and `shared_tailnet` unless their login is explicitly listed in an `allowlist` policy (`TestSharedNodesDeniedUnlessExplicitlyAllowlisted`).
   - Tagged nodes cannot become admin, cannot own namespaces, and cannot edit under `shared_tailnet` (`TestTailscaleResolverAdminAndTagged`, `TestAuthorizationMatrix`).
   - `--listen-dev` bypasses `tsnet` and assigns a static local admin identity (`dev@localhost`). Never use it in production.

3. **CSRF, Headers & Error Handling:**
   - Mutating API endpoints require `POST`, `PUT`, or `DELETE`, reject non-`same-origin` `Sec-Fetch-Site` headers and mismatched `Origin` headers, and require `X-TSLinks-Request: 1` or `Sec-Fetch-Site: same-origin` (`TestPermissionsAndCSRFEnforcement`).
   - Responses set `Content-Security-Policy` with `frame-ancestors 'none'` (`TestPermissionsAndCSRFEnforcement`), plus `X-Content-Type-Options: nosniff` and `Referrer-Policy: strict-origin-when-cross-origin`.
   - `writeStoreError` classifies errors using typed sentinel errors only, logs unexpected store errors server-side, and returns `"internal server error"` to clients (`TestWriteStoreErrorUsesTypedErrorsAndSanitizesInternal`).

4. **Redirect-Only Targets (Reverse Proxy Removed):**
   - Reverse-proxy mode has been removed. Migration `002_remove_proxy_mode.sql` converts existing `proxy` rows to `redirect` and enforces `CHECK (mode = 'redirect')`, the links API rejects `mode` fields, and `golink` import forces `redirect` (`TestLinksAPIRejectsRemovedProxyMode`, `TestMigration002ConvertsProxyLinksToRedirect`).
   - Target URLs must be absolute `http://` or `https://` URLs (`javascript:`, `data:`, `vbscript:`, and `file:` are rejected); `JoinTargetURL` rejects `..` traversal segments (`TestStoreWALMigrationsAndCRUD`, `TestJoinTargetURLRejectsTraversalAndBadSchemes`, `TestGolinkImportExportRoundtrip`).

5. **SSRF-Safe, Bounded Health Cache:**
   - Health IP policy allows Tailscale (`100.64.0.0/10`, `fd7a:115c:a1e0::/48`) and RFC 1918 LAN addresses while blocking loopback (`127.0.0.0/8`, `::1/128`), link-local / cloud metadata (`169.254.0.0/16`, `fe80::/10`), unspecified (`0.0.0.0/8`, `::/128`), and multicast addresses (`TestCheckIPPolicy`).
   - `resolveAndValidate` rejects disallowed resolved IPs and returns the validated IP directly for dialing (`TestCheckerBlocksSSRFTargets`).
   - The cache is LRU-bounded (default `1024`) and pruned when links are updated/deleted or namespaces are deleted (`TestCheckerBoundedCacheDeleteAndPrune`, `TestDeleteAndUpdateLinkPruneHealthCache`).

6. **Container Hardening:**
   - Official container images run as non-root `65532:65532` on `gcr.io/distroless/static-debian12:nonroot`, and `docker-compose.yml` configures `read_only: true`, `cap_drop: [ALL]`, and `no-new-privileges:true` (smoke-tested in CI).
