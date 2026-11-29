# Picooc MCP Server (Go)

Read-only MCP server for the unofficial Picooc cloud API: weight, body
composition and blood pressure across family roles.

This is not an official Picooc server. The private API can change at any time.
The server never writes measurements, users or devices.

## Install

```bash
go install github.com/kondratjev/picooc-mcp-go/cmd/picooc-mcp@latest
```

Or build locally:

```bash
go build -o picooc-mcp ./cmd/picooc-mcp
```

## Run

Stdio:

```bash
PICOOC_EMAIL=you@example.com PICOOC_PASSWORD=... PICOOC_REGION=intl ./picooc-mcp
```

HTTP:

```bash
PORT=8000 PICOOC_EMAIL=... PICOOC_PASSWORD=... ./picooc-mcp
# Streamable HTTP: http://localhost:8000/mcp
# Health:           http://localhost:8000/healthz
```

`X-MCP-User` selects a named profile; stdio uses `default`.

## Configuration

`~/.picooc-mcp/config.json`, directory `0700`, file `0600`. The password is
stored there in plaintext because Picooc has no token and a relogin needs it.

Environment:

| Variable | Meaning | Default |
| --- | --- | --- |
| `PICOOC_EMAIL` | Initial email | empty |
| `PICOOC_PASSWORD` | Initial password | empty |
| `PICOOC_REGION` | `intl`, `ru` or `cn` | `intl` |
| `PICOOC_API_BASE` | Override API host | region default |
| `PICOOC_HISTORY_DAYS` | Sync window | `2200` |
| `PICOOC_CACHE_TTL` | Snapshot cache TTL | `5m` |
| `PICOOC_CONFIG` | Alternate config path | `~/.picooc-mcp/config.json` |
| `PORT` | Serve HTTP instead of stdio | empty |

## Tools

All tools are read-only except `setup_credentials`.

| Tool | Purpose |
| --- | --- |
| `check_auth_status` | Local credentials, active role, cache age |
| `setup_credentials` | Validate login and save credentials |
| `list_users` | Family roles/profiles |
| `get_latest_measurement` | Latest body composition |
| `get_measurement_history` | History by role and time |
| `get_body_composition_summary` | Latest, min/max/average, deltas |
| `get_trend` | Weekly trend and kg/week slope |
| `compare_measurements` | Two points in time with deltas |
| `get_family_overview` | Per-role count and weight change |
| `get_blood_pressure_history` | Systolic, diastolic, pulse |
| `get_raw_collection` | Redacted raw roles/body/pressure rows |
| `refresh_sync` | Bypass the snapshot cache |
| `export_data` | CSV or JSON export |

## Security

Responses are recursively redacted for `password`, `sign`, `push_token`,
`token`, `access_token`, `refresh_token`, cookies and authorization headers.
URLs and request bodies are never logged. HTTP requests use TLS.

## Development

```bash
go test ./...
go vet ./...
go build ./...
```

Live testing needs a Picooc account and region. The test suite must not require
live credentials.
