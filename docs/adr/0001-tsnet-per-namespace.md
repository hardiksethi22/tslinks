# ADR 0001: One Isolated `tsnet.Server` per Namespace

- **Status:** Accepted
- **Date:** 2026-12-30

## Context
Sharing a homelab short-link service across multiple contexts (e.g. `homelab`, `family`, `personal`) normally requires either subpaths (`/homelab/photos`), Split DNS + port 53 + custom TLS certs, or running separate containers per namespace.

## Decision
Run multiple isolated `tsnet.Server` nodes inside one Go binary (`internal/tsnetmgr`), each with its own MagicDNS hostname (`<slug>`), persistent state directory (`<data_dir>/tsnet/<slug>`), listener, and lifecycle goroutine.

## Consequences
- Every URL is a clean single-label MagicDNS hostname (`http://homelab/photos`) with zero Split DNS, port 53, or private CA certs.
- One namespace failing or waiting in `needs_login` does not block sibling namespaces.
- Each namespace appears as its own node on the tailnet and requires backing up `<data_dir>/tsnet/` alongside `tslinks.db`.
