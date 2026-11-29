# Picooc MCP Server (Go) — design

Status: approved by the request to build it next to the other MCP servers.

## Goal

Read-only MCP server for the unofficial Picooc cloud API, covering body
composition history, family roles and blood-pressure records. Built in Go with
the same operating model as `fitdays-mcp-go`: stdio by default, stateless
Streamable HTTP when `PORT` is set, profiles via `X-MCP-User`, persistent config,
short snapshot cache, Docker and release artifacts.

## Non-goals

- Writing, deleting or editing Picooc data.
- BLE scale protocol; cloud API only.
- Food, sleep or activity data.
- Official vendor support; the API is private and may change.

## Protocol

### Hosts and dialects

- `intl`: `https://api2.picooc-int.com`, app `i4.1.11.0`, method form `bodyIndexList`,
  locale `en`, no `os`/`version` query fields.
- `ru`: `https://api2.picoocru.com`, app `i4.3.0.1`, login app `i4.2.0.1`,
  method form `v1/api/bodyIndex/bodyIndexList`, locale `ru`, timezone
  `Europe/Moscow`, `os=android`, `version=4.3.0`, `reqData.request` envelope.
- `cn`: `https://api2.picooc.com`, same request shape as `ru`.
- `PICOOC_API_BASE`, `PICOOC_APP_VER`, `PICOOC_LOGIN_VER` override the dialect.

### Signature

```
sign = MD5_UPPER(deviceID + MD5_UPPER(timestamp + MD5_UPPER(method) + MD5_UPPER(appver)))
```

`deviceID` is an uppercase UUID generated once per profile. `timestamp` is Unix
seconds. All requests are signed, including login.

### Login

`POST /v1/api/account/login`, form-encoded:

- ordinary signed params: `appver`, `timestamp`, `lang`, `timezone`, `method`,
  `sign`, `push_token`, `device_id` (+ `os`, `version` for RU/CN).
- `reqData`: compact JSON with the same params plus `req` containing
  `app_channel`, `app_version`, `email`, `password`, `phone`, `phone_system`,
  `phone_type`.

Response `resp` exposes `user_id`, `role_id`, and `roles[]` (`role_id`,
`role_name`). Code `0` or `200` means success. Roles are family profiles.

The API has no bearer token. Each list request carries `userId` and `roleId`.
Login is repeated per snapshot fetch, so profile access always reflects current
roles. Credentials are stored in the config to allow relogin; the password is
plaintext-equivalent at the wire and must be protected by file mode `0600`.

### Records

`GET /v1/api/bodyIndex/bodyIndexList` and
`GET /v1/api/bloodPressure/pressuresDataList` per role, page size 100:

```
userId, roleId, pageSize=100, time=<cursor>, orderType=-1, deviceId
```

RU/CN also send `reqData` whose `request` is compact JSON of those fields.
Response `resp.records[]`, `resp.continue`, `resp.lastTime`; next page uses
`time=lastTime`. Stop on `continue=false` or a non-advancing cursor.

Body fields include `bodyTime`, `local_time`, `weight`, `bmi`, `body_fat`,
`water_race`, `bone_mass`, `muscle_race`, `skeletal_muscle`,
`visceral_fat_level`, `body_age`, `basic_metabolism`, `subcutaneous_fat`,
`electric_resistance`, `mac`, `data_sources`, `is_del`, `abnormal_flag`.
Deleted and abnormal rows are skipped. Blood pressure fields include `sbp`/`dbp`,
`pulse`, `local_time`.

## Config

`~/.picooc-mcp/config.json`, directory `0700`, file `0600`, atomic writes:

```json
{
  "region": "intl",
  "historyDays": 2200,
  "profiles": {
    "default": {
      "email": "you@example.com",
      "password": "...",
      "deviceId": "UUID",
      "userId": "123",
      "roleId": "456",
      "roles": [{"id": "456", "name": "Maksim"}]
    }
  }
}
```

Env overrides: `PICOOC_EMAIL`, `PICOOC_PASSWORD`, `PICOOC_REGION`, `PICOOC_API_BASE`,
`PICOOC_APP_VER`, `PICOOC_LOGIN_VER`, `PICOOC_CONFIG`, `PICOOC_CACHE_TTL`, `PORT`.
Unknown JSON keys are preserved.

## MCP surface (12 read-only tools plus setup, which writes config)

1. `check_auth_status`
2. `setup_credentials`
3. `list_users`
4. `get_latest_measurement`
5. `get_measurement_history`
6. `get_body_composition_summary`
7. `get_trend`
8. `compare_measurements`
9. `get_family_overview`
10. `get_blood_pressure_history`
11. `get_raw_collection`
12. `refresh_sync`
13. `export_data`

Read tools use `ReadOnlyHint` and `IdempotentHint`; `setup_credentials` is
non-idempotent. Every response is recursively redacted (`password`, tokens,
`sign`, `push_token`). Raw tools never expose credentials.

## Snapshot and cache

- Fetch all roles on each snapshot: login, then body and pressure lists per role.
- Cache one snapshot per profile for 5 minutes (`PICOOC_CACHE_TTL`).
- `refresh_sync` bypasses the cache; `setup_credentials` clears it.
- Singleflight per profile; waiter cancellation must not abort the shared fetch.
- History window defaults to 2200 days and is applied client-side.

## Analytics

- Latest, filtered history, min/max/avg, weekly trend and least-squares
  kg/week slope, and last-at-or-before comparisons.
- Date-only inputs mean the whole day (end of day for upper bounds).
- Family overview: per role, count, first/latest weight, change and target if
  the API later exposes one (v1 omits target).

## Security

- Config contains a plaintext-equivalent password; mode `0600`, directory `0700`.
- Never log URLs or form bodies (password is in `reqData`).
- Transport errors are sanitized to omit the request URL.
- HTTP is not accepted from redirects; the base host is fixed or explicitly
  overridden.
- Responses redact credentials recursively, including raw collections.

## Testing and deliverables

- Fake-server tests for signature, login, pagination, parsing, profile isolation,
  cache, setup persistence, redaction and tool contracts.
- `gofmt`, `go vet`, `go test -race`, `go build`.
- README, LICENSE, `.env.example`, Dockerfile + release Dockerfile,
  GoReleaser, CI/release workflows, `server.json`, `glama.json`, deploy script.
- No live credential test in the build gate; live probe is optional.

## Risks

- API is private and versioned by app builds; constants may drift.
- Password must be stored to support relogin.
- Login/record endpoints and field names are reverse-engineered; only fake-server
  verification is possible until credentials are supplied.
