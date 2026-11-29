# Picooc MCP Server — implementation plan

Spec: `docs/superpowers/specs/2026-11-29-picooc-mcp-go-design.md`

Module: `github.com/kondratjev/picooc-mcp-go`. Go 1.27.4. Dependencies:
`github.com/modelcontextprotocol/go-sdk v1.8.0`, `golang.org/x/sync v0.25.0`.

Deliverable: read-only MCP server with stdio and stateless HTTP, 13 tools,
persistent config, 5-minute snapshot cache, tests against a fake Picooc server,
Docker/release metadata, deployment script and docs.

## Files

```
go.mod, .gitignore, LICENSE, README.md, .env.example
cmd/picooc-mcp/main.go, main_test.go
internal/picooc/sign.go, sign_test.go
internal/picooc/client.go, client_test.go
internal/picooc/types.go, parse.go, parse_test.go
internal/picooc/analytics.go, analytics_test.go
internal/api/server.go, server_test.go
internal/tools/register.go, tools_test.go
internal/tools/auth.go, measurements.go, pressure.go, raw.go, export.go
Dockerfile, Dockerfile.goreleaser, .dockerignore, .goreleaser.yml
docker-compose.yml, scripts/deploy.sh
.github/workflows/ci.yml, release.yml
server.json, glama.json
```

## Tasks

1. Repo and signing: module, git, `MD5Upper`, `Sign`, UUID device ID. Tests pin a
   vector. Commit.
2. Types/parser: `Measurement`, `Pressure`, `Role`, `Snapshot`. Parse body and
   pressure rows; skip deleted/abnormal; timestamps from `bodyTime`/`local_time`.
   Tests with mixed numeric types and empty fields. Commit.
3. Client: region dialects (`intl`, `ru`, `cn`), signed params, login form with
   `reqData`, role extraction, body/pressure pagination, sanitized errors.
   Fake-server tests for login, two-page body list, pressure, non-advancing
   cursor. Commit.
4. Analytics: filter/latest/weekly trend/slope/compare/stats. Tests pin
   inclusive windows, deleted exclusion, zero-weight skip, date-only end-of-day.
   Commit.
5. Config: `~/.picooc-mcp/config.json`, defaults `intl`/2200/5m, profiles,
   raw-key preservation, atomic 0600 save, dir 0700, env overrides. Tests.
   Commit.
6. API state: `Server`, `WithUser`, `Snapshot`, `Refresh`, `Setup`, `AuthStatus`,
   `ToolResult`, `ErrorResult`, `Redact`; per-profile cache and singleflight.
   Tests for isolation, cache, refresh, setup persistence, redaction. Commit.
7. Tools A: `bind`, annotations, `RegisterAll`, auth/account tools plus
   latest/history/refresh. In-memory MCP tests. Commit.
8. Tools B: summary, trend, compare, family, pressure, raw, export. Tests for
   output contracts, pagination, redaction and date-only semantics. Commit.
9. Binaries: stdio server, HTTP `/mcp`, `/healthz`, `X-MCP-User`, timeouts,
   `/healthz` test and 13-tool list test. Commit.
10. Release/docs: Dockerfiles, GoReleaser, CI/release, compose + deploy,
    server.json/glama.json, README. Validate build/YAML/JSON. Commit.
11. Gate: `gofmt -l .`, `go vet ./...`, `go test ./...`, `go test -race ./...`,
    `go build ./...`; final review and clean tree.

## Constraints

- No writes to Picooc; only login and GET lists.
- Never log URLs/bodies/passwords; sanitize transport errors.
- Redact `password`, `sign`, `push_token`, tokens recursively.
- Region defaults to `intl`; RU/CN dialect uses prefixed methods and reqData.
- Tool count is 13; `setup_credentials` is the only non-read-only tool.
- Live credentials are not required for the gate.
