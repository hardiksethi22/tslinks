# ADR 0003: Redirect-Only Links (Reverse-Proxy Mode Removed)

- **Status:** Accepted
- **Date:** 2026-12-30

## Context
Earlier `tslinks` versions offered an opt-in reverse-proxy mode (`mode = 'proxy'`). Serving arbitrary target responses under the same origin as `/.api/*` exposes the namespace's admin/edit API to XSS from any proxied app, and forwarding traffic without full SSRF egress controls creates an internal request relay.

## Decision
Remove reverse-proxy mode completely (`002_remove_proxy_mode.sql` migrates existing rows to `redirect` and enforces `CHECK (mode = 'redirect')`). Allow only `http://` and `https://` `302 Found` redirects with traversal-safe `JoinTargetURL`.

## Consequences
- Eliminates same-origin XSS against `/.api/*` and SSRF relay risk from user-defined links.
- Apps that expect path masking or custom host routing should sit behind a dedicated reverse proxy instead of `tslinks`.
