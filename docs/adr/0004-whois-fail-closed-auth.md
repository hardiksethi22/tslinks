# ADR 0004: Fail-Closed `WhoIs` Auth & Explicit Admin Configuration

- **Status:** Accepted
- **Date:** 2026-12-30

## Context
`tslinks` has no passwords or sessions; it relies on Tailscale peer identity. Earlier first-visitor admin bootstrap risked handing admin rights to whichever device hit a fresh instance first, and Tailscale node sharing can deliver callers from external tailnets.

## Decision
- Resolve caller identity on every protected request via `tsnet.Server.LocalClient().WhoIs`.
- Disable first-visitor admin bootstrap: require `TSLINKS_ADMIN_LOGIN` on fresh installs (preserving an `admin_login` already persisted in SQLite), and deny admin actions with setup instructions logged when unset.
- Mark cross-tailnet shared nodes as `Shared`, deny them under `tailnet`/`shared_tailnet` policies, never trust foreign `tag:` values, and allow them only if their login is explicitly listed in `allowlist`.
- Validate `Host` on every route (`421` otherwise) and enforce CSRF (`X-TSLinks-Request: 1` / `Sec-Fetch-Site: same-origin` + `Origin`).

## Consequences
- A fresh deploy without `TSLINKS_ADMIN_LOGIN` starts safely locked down rather than trusting the first visitor.
- Every namespace shares one global admin identity (`TSLINKS_ADMIN_LOGIN`), while namespace owners manage only their own namespace.
