# ADR 0002: Pure-Go SQLite, WAL Mode, and Single-Writer Connection

- **Status:** Accepted
- **Date:** 2026-12-30

## Context
`tslinks` targets a single non-root distroless static binary (`CGO_ENABLED=0`) with zero external database dependencies.

## Decision
Use `modernc.org/sqlite` (pure Go, no CGO) configured with `journal_mode=WAL`, `busy_timeout=5000`, `foreign_keys=ON`, `synchronous=NORMAL`, and `db.SetMaxOpenConns(1)` / `SetMaxIdleConns(1)`.

## Consequences
- Zero CGO toolchains and zero external DB servers; runs in `gcr.io/distroless/static-debian12:nonroot`.
- Eliminates intra-process `SQLITE_BUSY` write races, at the cost of serializing concurrent reads and writes through one Go connection pool slot (making batched writes and short transactions important under concurrency).
- Live backups must use `VACUUM INTO` / online backup rather than copying `tslinks.db` alone.
