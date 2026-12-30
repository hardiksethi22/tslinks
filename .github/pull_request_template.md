## Summary

<!-- Describe what this PR changes and why. -->

## Checklist

- [ ] Changes are scoped to the task and match existing repository conventions.
- [ ] `go vet ./...` passes locally.
- [ ] `go test -race -count=1 ./...` passes locally.
- [ ] Security boundaries (`WhoIs` authorization, CSRF/CSP checks, URL validation, SSRF protections) are preserved or strengthened with tests.
- [ ] Documentation (`README.md`, `docs/`, `CHANGELOG.md`) is updated if flags, env vars, routes, or behavior changed.
