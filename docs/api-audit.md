# Picooc 4.4.2 API audit

Source: `com.picooc.international` 4.4.2 (versionCode `202611203`), XAPK.
Reverse engineering used DEX strings, AOTopsy output for `libapp.so` (Dart
3.12.2), and the existing `SmartScaleConnect` / `picooc-garmin-sync` clients.

## Hosts

- `https://api2.picooc-int.com/v1/api/` (international)
- `https://api2.picoocru.com/v1/api/` (Russia)
- `https://api2.picooc.com/v1/api/` (China)
- `https://api2-abroad-prepub.picooc.com/v1/api/` (pre-production, unused)
- `https://api4.picooc-int.com/` (feedback, crash and messages only)

The Flutter part also contains `https://app.picooc-int.com/` (agreements and
web pages) and `https://bpg.picooc-int.com/abroad-bpg/v1/api/` (blood-pressure
device endpoints), not the account data API used by this server.

## Covered endpoints

| Endpoint | Tool |
| --- | --- |
| `account/login` | `setup_credentials`, `refresh_sync` |
| `bodyIndex/bodyIndexList` | `get_latest_measurement`, `get_measurement_history`, `get_body_composition_summary`, `get_trend`, `compare_measurements`, `get_family_overview`, `export_data` |
| `bloodPressure/pressuresDataList` | `get_blood_pressure_history` |
| all raw rows | `get_raw_collection` |

The client reads all roles returned by login, pages `bodyIndexList` and
`pressuresDataList`, filters deleted/abnormal rows, and keeps the raw response
so `/raw` remains available.

## Found but not implemented

- `bodyGirth/list`, `bodyGirth/latest` — 4.4.2 body-girth history. The request
  needs a body-part `type` and uses the Flutter runtime base URL; response rows
  are `{id, roleId, type, measure, createTime}`. A clean read-only tool would
  need the type mapping and a live test.
- `v1/food/recognize`, diet chat/history — AI food photo recognition and a new
  diet UI. This is an upload/AI workflow, not the read-only cloud diary planned
  for this server.
- `analyze/bodyIndexAnalyze`, `analyze/analyzeDetails` — server-side deep
  analysis. Local composition, segmental masses and trend data are already
  exposed; the report format is not mapped.
- `dataExport/bodyIndex`, `dataExport/bloodPressure` — server-generated export.
  `export_data` already produces CSV/JSON locally.
- baby, story, talk, contest, device OTA/binding and account-write endpoints —
  outside the read-only scope.
