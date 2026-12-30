# Contributing to tslinks

Thanks for your interest in contributing to `tslinks`!

## Prerequisites

- Go `1.27.5` (matches [go.mod](go.mod))
- Docker (optional, for container builds and CI verification)

## Local Development

Run the local loopback preview without joining a tailnet:

```bash
make dev
# Equivalent to: go run ./cmd/tslinks --listen-dev 127.0.0.1:8081
```

> `--listen-dev` disables `tsnet` authentication and uses a local `dev@localhost` admin identity. Use it only for local development and UI previews.

## Common Commands

```bash
make lint    # Runs go vet ./... (and golangci-lint if installed)
make test    # Runs go test -race -count=1 ./...
make build   # Builds static CGO_ENABLED=0 binary to bin/tslinks
make docker  # Builds the local container image
make clean   # Removes bin/
```

## Pull Request Guidelines

1. Keep changes focused and minimal; avoid unrelated refactoring.
2. Add or update unit tests for any behavior change (`go test -race -count=1 ./...`).
3. Preserve security boundaries:
   - Do not bypass `WhoIs` authorization in `internal/auth`.
   - Do not weaken CSRF/origin checks or the strict CSP header in `internal/web`.
   - Do not relax URL scheme validation in `internal/slug` or SSRF IP policy checks in `internal/health`.
4. Keep identifiers centralized in [internal/brand/brand.go](internal/brand/brand.go).
5. Update [README.md](README.md), [docs/](docs/), and [CHANGELOG.md](CHANGELOG.md) when flags, environment variables, routes, or user-facing behavior change.
6. Ensure GitHub Actions workflows stay SHA-pinned if you touch `.github/workflows/`.

## Reporting Security Issues

Please do not open public issues for security vulnerabilities. Follow [SECURITY.md](SECURITY.md) to report them privately.
