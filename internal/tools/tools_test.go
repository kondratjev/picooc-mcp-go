package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/config"
	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func toolSession(t *testing.T) *mcp.ClientSession {
	t.Helper()
	return newToolSession(t, true)
}

func newToolSession(t *testing.T, setup bool) *mcp.ClientSession {
	t.Helper()
	t.Setenv("PICOOC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UTC()
		var payload map[string]any
		switch r.URL.Path {
		case "/v1/api/account/login":
			payload = map[string]any{"code": 0, "resp": map[string]any{
				"user_id": "u1", "role_id": "r1",
				"roles": []any{map[string]any{"role_id": "r2", "role_name": "Partner"}},
			}}
		case "/v1/api/bodyIndex/bodyIndexList":
			records := map[string][]any{
				"r1": {
					map[string]any{
						"bodyTime": now.Add(-time.Minute).Unix(), "weight": 70, "bmi": 22, "body_fat": 20,
						"water_race": 55, "bone_mass": 3, "muscle_race": 40, "muscle_mass": 28,
						"skeletal_muscle": 30, "visceral_fat_level": 5, "subcutaneous_fat": 18,
						"basic_metabolism": 1500, "body_age": 30, "electric_resistance": 500,
						"mac": "AA:BB", "body_index_id": "b1",
					},
					map[string]any{"bodyTime": now.AddDate(0, 0, -10).Unix(), "weight": 72, "bmi": 22.5, "body_fat": 21, "body_index_id": "b2"},
					map[string]any{"bodyTime": now.AddDate(0, 0, -20).Unix(), "weight": 74, "bmi": 23, "body_fat": 22, "body_index_id": "b3"},
					map[string]any{
						"bodyTime": now.AddDate(0, 0, -30).Unix(), "weight": 76, "bmi": 24, "body_fat": 23,
						"body_index_id": "b4", "password": "hunter2", "token": "tok-secret",
					},
				},
				"r2": {
					map[string]any{"bodyTime": now.AddDate(0, 0, -15).Unix(), "weight": 60, "bmi": 21, "body_fat": 25, "body_index_id": "c1"},
				},
			}
			payload = map[string]any{"code": 0, "resp": map[string]any{
				"records": records[r.URL.Query().Get("roleId")], "continue": false,
			}}
		case "/v1/api/bloodPressure/pressuresDataList":
			records := map[string][]any{
				"r1": {
					map[string]any{"time": now.AddDate(0, 0, -2).Unix(), "sbp": 120, "dbp": 80, "pulse": 60},
					map[string]any{"time": now.AddDate(0, 0, -10).Unix(), "sbp": 130, "dbp": 85, "pulse": 65},
				},
				"r2": {
					map[string]any{"time": now.AddDate(0, 0, -5).Unix(), "sbp": 110, "dbp": 70, "pulse": 55},
				},
			}
			payload = map[string]any{"code": 0, "resp": map[string]any{
				"records": records[r.URL.Query().Get("roleId")], "continue": false,
			}}
		case "/v1/api/bodyGirth/list":
			payload = map[string]any{"code": 0, "resp": []any{}}
			switch r.URL.Query().Get("type") {
			case "6":
				payload["resp"] = []any{
					map[string]any{"type": 6, "measure": 80.5, "createTime": now.AddDate(0, 0, -2).Unix()},
					map[string]any{"measure": 82, "createTime": now.AddDate(0, 0, -10).Unix()},
				}
			case "7":
				payload["resp"] = []any{map[string]any{"type": 7, "measure": 95, "createTime": now.AddDate(0, 0, -2).Unix()}}
			}
		case "/v1/api/analyze/bodyIndexAnalyze":
			payload = map[string]any{"code": 0, "resp": map[string]any{
				"bodyAge": 30, "firstDay": false,
				"reports": map[string]any{"bodyType": 2, "score": "80", "iconString": "balanced"},
			}}
		default:
			payload = map[string]any{"code": 0, "resp": map[string]any{"records": []any{}, "continue": false}}
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("PICOOC_API_BASE", srv.URL+"/v1/api")
	session := connectToolSession(t)
	if setup {
		call(t, session, "setup_credentials", map[string]any{"email": "user@example.com", "password": "secret", "region": "intl"})
	}
	return session
}

func connectToolSession(t *testing.T) *mcp.ClientSession {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	ms := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	server := api.NewWithConfig(ms, cfg)
	RegisterAll(server)
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	go func() { _ = ms.Run(ctx, st) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func call(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	text, isError := callContent(t, session, name, args)
	if isError {
		t.Fatalf("%s failed: %s", name, text)
	}
	return text
}

func callContent(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	raw, _ := json.Marshal(args)
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(raw)})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, item := range res.Content {
		if text, ok := item.(*mcp.TextContent); ok {
			out.WriteString(text.Text)
		}
	}
	return out.String(), res.IsError
}

func callJSON(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	text := call(t, session, name, args)
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s returned invalid JSON %q: %v", name, text, err)
	}
	return out
}

func callError(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) (string, string) {
	t.Helper()
	text, isError := callContent(t, session, name, args)
	if !isError {
		t.Fatalf("%s did not return an error: %s", name, text)
	}
	var out struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("error payload %q: %v", text, err)
	}
	return out.Error.Code, out.Error.Message
}

func TestListUsersAndRedaction(t *testing.T) {
	session := toolSession(t)
	body := call(t, session, "list_users", map[string]any{})
	if !strings.Contains(body, `"r2"`) || !strings.Contains(body, "Partner") {
		t.Fatalf("list_users = %s", body)
	}
	status := call(t, session, "check_auth_status", map[string]any{})
	if strings.Contains(status, "secret") {
		t.Fatalf("password leaked: %s", status)
	}
	if !strings.Contains(status, `"configured":true`) {
		t.Fatalf("status = %s", status)
	}
}

func TestLatestMeasurement(t *testing.T) {
	session := toolSession(t)
	body := call(t, session, "get_latest_measurement", map[string]any{})
	if !strings.Contains(body, `"weight_kg":70`) || !strings.Contains(body, `"body_fat_pct":20`) {
		t.Fatalf("latest = %s", body)
	}
	t.Run("selected role by name", func(t *testing.T) {
		body := call(t, session, "get_latest_measurement", map[string]any{"suid": "Partner"})
		if !strings.Contains(body, `"weight_kg":60`) {
			t.Fatalf("latest for partner = %s", body)
		}
	})
	t.Run("unknown role", func(t *testing.T) {
		code, _ := callError(t, session, "get_latest_measurement", map[string]any{"suid": "nobody"})
		if code != "unknown_role" {
			t.Fatalf("code = %q", code)
		}
	})
}

func TestGirthAndAnalysis(t *testing.T) {
	session := toolSession(t)
	body := call(t, session, "get_body_girth_history", map[string]any{})
	if !strings.Contains(body, `"part":"waist"`) || !strings.Contains(body, `"measure_cm":80.5`) {
		t.Fatalf("girth = %s", body)
	}
	body = call(t, session, "get_body_analysis", map[string]any{})
	if !strings.Contains(body, `"body_index_id":"b1"`) || !strings.Contains(body, `"bodyAge":30`) {
		t.Fatalf("analysis = %s", body)
	}
}

func TestHistoryPaginationAndWindow(t *testing.T) {
	session := toolSession(t)
	now := time.Now().UTC()
	tests := []struct {
		name      string
		args      map[string]any
		wantTotal float64
		wantCount float64
		wantFirst float64
	}{
		{name: "default newest first", args: map[string]any{}, wantTotal: 4, wantCount: 4, wantFirst: 70},
		{name: "limit", args: map[string]any{"limit": 1}, wantTotal: 4, wantCount: 1, wantFirst: 70},
		{name: "offset", args: map[string]any{"limit": 1, "offset": 1}, wantTotal: 4, wantCount: 1, wantFirst: 72},
		{name: "offset past end", args: map[string]any{"offset": 99}, wantTotal: 4, wantCount: 0},
		{name: "negative pagination uses defaults", args: map[string]any{"limit": -5, "offset": -2}, wantTotal: 4, wantCount: 4, wantFirst: 70},
		{name: "window", args: map[string]any{"since": now.AddDate(0, 0, -12).Format(time.RFC3339)}, wantTotal: 2, wantCount: 2, wantFirst: 70},
		{name: "selected role", args: map[string]any{"suid": "r2"}, wantTotal: 1, wantCount: 1, wantFirst: 60},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := callJSON(t, session, "get_measurement_history", tt.args)
			if out["total"] != tt.wantTotal || out["count"] != tt.wantCount {
				t.Fatalf("total/count = %v/%v, want %v/%v: %+v", out["total"], out["count"], tt.wantTotal, tt.wantCount, out)
			}
			rows, _ := out["measurements"].([]any)
			if len(rows) != int(tt.wantCount) {
				t.Fatalf("rows = %d, want %v", len(rows), tt.wantCount)
			}
			if tt.wantCount > 0 {
				first, _ := rows[0].(map[string]any)
				if first["weight_kg"] != tt.wantFirst {
					t.Fatalf("first weight = %v, want %v", first["weight_kg"], tt.wantFirst)
				}
			}
		})
	}
	t.Run("unknown role", func(t *testing.T) {
		code, _ := callError(t, session, "get_measurement_history", map[string]any{"suid": "nobody"})
		if code != "unknown_role" {
			t.Fatalf("code = %q", code)
		}
	})
	t.Run("invalid since", func(t *testing.T) {
		code, _ := callError(t, session, "get_measurement_history", map[string]any{"since": "yesterday"})
		if code != "invalid_time" {
			t.Fatalf("code = %q", code)
		}
	})
}

func TestPressureHistory(t *testing.T) {
	session := toolSession(t)
	now := time.Now().UTC()
	tests := []struct {
		name      string
		args      map[string]any
		wantTotal float64
		wantCount float64
		wantFirst float64
	}{
		{name: "default", args: map[string]any{}, wantTotal: 2, wantCount: 2, wantFirst: 120},
		{name: "limit", args: map[string]any{"limit": 1}, wantTotal: 2, wantCount: 1, wantFirst: 120},
		{name: "offset", args: map[string]any{"offset": 1}, wantTotal: 2, wantCount: 1, wantFirst: 130},
		{name: "window", args: map[string]any{"since": now.AddDate(0, 0, -5).Format(time.RFC3339)}, wantTotal: 1, wantCount: 1, wantFirst: 120},
		{name: "offset past end", args: map[string]any{"offset": 99}, wantTotal: 2, wantCount: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := callJSON(t, session, "get_blood_pressure_history", tt.args)
			if out["total"] != tt.wantTotal || out["count"] != tt.wantCount {
				t.Fatalf("total/count = %v/%v, want %v/%v", out["total"], out["count"], tt.wantTotal, tt.wantCount)
			}
			rows, _ := out["pressures"].([]any)
			if len(rows) != int(tt.wantCount) {
				t.Fatalf("rows = %d", len(rows))
			}
			if tt.wantCount > 0 {
				first, _ := rows[0].(map[string]any)
				if first["systolic"] != tt.wantFirst {
					t.Fatalf("first systolic = %v, want %v", first["systolic"], tt.wantFirst)
				}
			}
		})
	}
	t.Run("unknown role", func(t *testing.T) {
		code, _ := callError(t, session, "get_blood_pressure_history", map[string]any{"suid": "nobody"})
		if code != "unknown_role" {
			t.Fatalf("code = %q", code)
		}
	})
	t.Run("invalid until", func(t *testing.T) {
		code, _ := callError(t, session, "get_blood_pressure_history", map[string]any{"until": "bad"})
		if code != "invalid_time" {
			t.Fatalf("code = %q", code)
		}
	})
}

func TestRefreshSync(t *testing.T) {
	session := toolSession(t)
	out := callJSON(t, session, "refresh_sync", map[string]any{})
	if out["body"] != float64(5) || out["pressure"] != float64(3) || out["roles"] != float64(2) {
		t.Fatalf("refresh counts = %+v", out)
	}
	if _, ok := out["synced_at"]; !ok {
		t.Fatalf("missing synced_at: %+v", out)
	}
}

func TestRawCollections(t *testing.T) {
	session := toolSession(t)
	t.Run("roles paginated", func(t *testing.T) {
		out := callJSON(t, session, "get_raw_collection", map[string]any{"collection": "roles", "limit": 1})
		if out["total"] != float64(2) || out["count"] != float64(1) {
			t.Fatalf("roles = %+v", out)
		}
	})
	t.Run("body rows are redacted", func(t *testing.T) {
		text := call(t, session, "get_raw_collection", map[string]any{"collection": "body", "limit": 2})
		if strings.Contains(text, "hunter2") || strings.Contains(text, "tok-secret") {
			t.Fatalf("secret leaked: %s", text)
		}
		out := callJSON(t, session, "get_raw_collection", map[string]any{"collection": "body", "limit": 2})
		if out["total"] != float64(5) || out["count"] != float64(2) {
			t.Fatalf("body = %+v", out)
		}
	})
	t.Run("pressure rows", func(t *testing.T) {
		out := callJSON(t, session, "get_raw_collection", map[string]any{"collection": " Blood_Pressure "})
		if out["total"] != float64(3) || out["count"] != float64(3) {
			t.Fatalf("pressure = %+v", out)
		}
	})
	t.Run("offset past end", func(t *testing.T) {
		out := callJSON(t, session, "get_raw_collection", map[string]any{"collection": "roles", "offset": 99})
		if out["total"] != float64(2) || out["count"] != float64(0) {
			t.Fatalf("roles offset = %+v", out)
		}
	})
	t.Run("invalid collection", func(t *testing.T) {
		code, _ := callError(t, session, "get_raw_collection", map[string]any{"collection": "secrets"})
		if code != "invalid_collection" {
			t.Fatalf("code = %q", code)
		}
	})
}

func TestGirthFiltersAndPagination(t *testing.T) {
	session := toolSession(t)
	now := time.Now().UTC()
	tests := []struct {
		name      string
		args      map[string]any
		wantTotal float64
		wantCount float64
		wantParts float64
	}{
		{name: "all parts", args: map[string]any{}, wantTotal: 3, wantCount: 3, wantParts: 2},
		{name: "type filter", args: map[string]any{"type": 6}, wantTotal: 2, wantCount: 2, wantParts: 1},
		{name: "limit", args: map[string]any{"limit": 1}, wantTotal: 3, wantCount: 1, wantParts: 2},
		{name: "offset", args: map[string]any{"limit": 1, "offset": 2}, wantTotal: 3, wantCount: 1, wantParts: 2},
		{name: "offset past end", args: map[string]any{"offset": 99}, wantTotal: 3, wantCount: 0, wantParts: 2},
		{name: "window", args: map[string]any{"since": now.AddDate(0, 0, -5).Format(time.RFC3339)}, wantTotal: 2, wantCount: 2, wantParts: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := callJSON(t, session, "get_body_girth_history", tt.args)
			if out["total"] != tt.wantTotal || out["count"] != tt.wantCount {
				t.Fatalf("total/count = %v/%v, want %v/%v", out["total"], out["count"], tt.wantTotal, tt.wantCount)
			}
			parts, _ := out["parts"].([]any)
			if len(parts) != int(tt.wantParts) {
				t.Fatalf("parts = %d, want %v: %+v", len(parts), tt.wantParts, parts)
			}
		})
	}
	t.Run("invalid type", func(t *testing.T) {
		for _, typ := range []int{-1, 13} {
			code, _ := callError(t, session, "get_body_girth_history", map[string]any{"type": typ})
			if code != "invalid_type" {
				t.Fatalf("type %d code = %q", typ, code)
			}
		}
	})
	t.Run("unknown role", func(t *testing.T) {
		code, _ := callError(t, session, "get_body_girth_history", map[string]any{"suid": "nobody"})
		if code != "unknown_role" {
			t.Fatalf("code = %q", code)
		}
	})
}

func TestProfileMissingAndSetupFailure(t *testing.T) {
	t.Setenv("PICOOC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("PICOOC_API_BASE", "")
	t.Setenv("PICOOC_EMAIL", "")
	t.Setenv("PICOOC_PASSWORD", "")
	session := connectToolSession(t)
	code, message := callError(t, session, "list_users", map[string]any{})
	if code != "profile_missing" || !strings.Contains(message, "not configured") {
		t.Fatalf("list_users error = %q %q", code, message)
	}
	code, _ = callError(t, session, "setup_credentials", map[string]any{
		"email": "user@example.com", "password": "secret", "region": "mars",
	})
	if code != "setup_failed" {
		t.Fatalf("setup error code = %q", code)
	}
}

func TestParseWindowValidation(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		since, until, err := parseWindow("", "")
		if err != nil || !since.IsZero() || !until.IsZero() {
			t.Fatalf("parseWindow = %v %v %v", since, until, err)
		}
	})
	t.Run("rfc3339 preserved", func(t *testing.T) {
		since, until, err := parseWindow("2025-08-01T12:00:00Z", "2025-08-10T12:00:00Z")
		if err != nil || !since.Equal(time.Date(2025, time.August, 1, 12, 0, 0, 0, time.UTC)) || !until.Equal(time.Date(2025, time.August, 10, 12, 0, 0, 0, time.UTC)) {
			t.Fatalf("parseWindow = %v %v %v", since, until, err)
		}
	})
	t.Run("date only until is end of day", func(t *testing.T) {
		since, until, err := parseWindow("2025-08-01", "2025-08-10")
		if err != nil {
			t.Fatal(err)
		}
		if !since.Equal(time.Date(2025, time.August, 1, 0, 0, 0, 0, time.UTC)) {
			t.Fatalf("since = %v, want midnight", since)
		}
		wantUntil := time.Date(2025, time.August, 10, 23, 59, 59, 999999999, time.UTC)
		if !until.Equal(wantUntil) {
			t.Fatalf("until = %v, want %v", until, wantUntil)
		}
	})
	t.Run("invalid since", func(t *testing.T) {
		if _, _, err := parseWindow("bad", ""); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("invalid until", func(t *testing.T) {
		if _, _, err := parseWindow("", "bad"); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("compare time date only", func(t *testing.T) {
		got, ok := parseCompareTime("2025-08-10")
		want := time.Date(2025, time.August, 10, 23, 59, 59, 999999999, time.UTC)
		if !ok || !got.Equal(want) {
			t.Fatalf("parseCompareTime = %v, want %v", got, want)
		}
	})
	t.Run("compare time rfc3339 preserved", func(t *testing.T) {
		got, ok := parseCompareTime("2025-08-10T12:00:00Z")
		if !ok || !got.Equal(time.Date(2025, time.August, 10, 12, 0, 0, 0, time.UTC)) {
			t.Fatalf("parseCompareTime = %v", got)
		}
	})
	t.Run("parse end time invalid", func(t *testing.T) {
		if _, ok := parseEndTime("bad", true); ok {
			t.Fatal("expected invalid")
		}
	})
}

func TestActiveAndResolveRole(t *testing.T) {
	snapshot := &picooc.Snapshot{Roles: []picooc.Role{{ID: "r1", Name: "Main"}, {ID: "r2", Name: "Partner"}}}
	if active := activeRole(snapshot); active != "r1" {
		t.Fatalf("activeRole = %q", active)
	}
	for _, tt := range []struct {
		name string
		suid string
		want string
	}{
		{name: "default", suid: "", want: "r1"},
		{name: "by id", suid: "r2", want: "r2"},
		{name: "by name", suid: "Partner", want: "r2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveRole(snapshot, tt.suid)
			if err != nil || got != tt.want {
				t.Fatalf("resolveRole = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
	if _, err := resolveRole(snapshot, "nobody"); err == nil {
		t.Fatal("expected unknown role error")
	}
	if active := activeRole(&picooc.Snapshot{}); active != "" {
		t.Fatalf("activeRole(empty) = %q", active)
	}
	if role, err := resolveRole(&picooc.Snapshot{}, ""); err != nil || role != "" {
		t.Fatalf("resolveRole(empty) = %q, %v", role, err)
	}
}
