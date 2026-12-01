package picooc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fakePicooc(t *testing.T, hits *int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/api/account/login", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		if r.Method != http.MethodPost {
			t.Errorf("login method = %s", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			return
		}
		verifyLogin(t, r.PostForm)
		writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{
			"user_id": "u1", "role_id": "r1",
			"roles": []any{map[string]any{"role_id": "r2", "role_name": "Partner"}},
		}})
	})
	mux.HandleFunc("/v1/api/bodyIndex/bodyIndexList", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		q := r.URL.Query()
		verifySigned(t, q, "bodyIndexList")
		role := q.Get("roleId")
		if q.Get("time") == "" || q.Get("pageSize") != "100" {
			t.Errorf("bad list params: %v", q)
		}
		if q.Get("time") == "1" {
			writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{"records": []any{}, "continue": false}})
			return
		}
		if q.Get("time") == "100" {
			writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{
				"records": []any{map[string]any{
					"bodyTime": fmt.Sprint(time.Now().Unix() - 7200), "weight": 70.1, "role_id": role,
				}},
				"continue": false,
			}})
			return
		}
		measured := time.Now().Unix() - 3600
		writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{
			"records": []any{map[string]any{
				"bodyTime": fmt.Sprint(measured), "weight": 70.5, "body_fat": 20, "water_race": 55,
				"bone_mass": 3, "muscle_race": 40, "skeletal_muscle": 30, "visceral_fat_level": 5,
				"body_age": 30, "basic_metabolism": 1500, "subcutaneous_fat": 18, "electric_resistance": 500,
				"mac": "AA:BB", "role_id": role,
			}},
			"continue": true, "lastTime": 100,
		}})
	})
	mux.HandleFunc("/v1/api/bloodPressure/pressuresDataList", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		verifySigned(t, r.URL.Query(), "pressuresDataList")
		writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{
			"records":  []any{map[string]any{"time": fmt.Sprint(time.Now().Unix() - 3600), "sbp": 120, "dbp": 80, "pulse": 60}},
			"continue": false,
		}})
	})
	return httptest.NewServer(mux)
}

func verifyLogin(t *testing.T, form url.Values) {
	t.Helper()
	if form.Get("method") != "user_login_new" {
		t.Errorf("login method = %q", form.Get("method"))
	}
	if form.Get("sign") == "" || form.Get("device_id") == "" {
		t.Errorf("missing signature: %v", form)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(form.Get("reqData")), &payload); err != nil {
		t.Errorf("reqData: %v", err)
		return
	}
	req, _ := payload["req"].(map[string]any)
	if req["email"] != "user@example.com" || req["password"] != "secret" {
		t.Errorf("login payload = %v", req)
	}
}

func verifySigned(t *testing.T, q url.Values, method string) {
	t.Helper()
	timestamp := q.Get("timestamp")
	if q.Get("sign") != Sign(q.Get("device_id"), timestamp, method, q.Get("appver")) {
		t.Errorf("bad sign for %s: %v", method, q)
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func TestLoginAndRoles(t *testing.T) {
	var hits int32
	srv := fakePicooc(t, &hits)
	defer srv.Close()
	client := NewClient(Credentials{Email: "user@example.com", Password: "secret", Region: "intl", APIBase: srv.URL + "/v1/api", DeviceID: "DEV"})
	session, err := client.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if session.UserID != "u1" || session.RoleID != "r1" || len(session.Roles) != 2 {
		t.Fatalf("session = %+v", session)
	}
	if !session.Roles[0].Main || session.Roles[0].Name != "main" || session.Roles[1].Name != "Partner" {
		t.Fatalf("roles = %+v", session.Roles)
	}
	if hits != 1 {
		t.Fatalf("hits = %d", hits)
	}
}

func TestSyncPaginationRolesAndPressure(t *testing.T) {
	var hits int32
	srv := fakePicooc(t, &hits)
	defer srv.Close()
	client := NewClient(Credentials{Email: "user@example.com", Password: "secret", Region: "intl", APIBase: srv.URL + "/v1/api", DeviceID: "DEV"})
	snapshot, err := client.Sync(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Measurements) != 4 {
		t.Fatalf("measurements = %d, want 4 (roles=%v raw=%d)", len(snapshot.Measurements), snapshot.Roles, len(snapshot.Raw["body"].([]any)))
	}
	if len(snapshot.Pressures) != 2 {
		t.Fatalf("pressures = %d, want 2", len(snapshot.Pressures))
	}
	if snapshot.Measurements[0].WeightKg != 70.5 || snapshot.Measurements[0].BodyFatPct != 20 || snapshot.Measurements[0].SkeletalMuscleKg != 30 {
		t.Fatalf("measurement = %+v", snapshot.Measurements[0])
	}
	if snapshot.Pressures[0].Systolic != 120 || snapshot.Pressures[0].Diastolic != 80 {
		t.Fatalf("pressure = %+v", snapshot.Pressures[0])
	}
	if len(snapshot.Raw["body"].([]any)) != 4 {
		t.Fatalf("raw body = %d", len(snapshot.Raw["body"].([]any)))
	}
}

func TestRUDialect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/api/account/login", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.PostForm.Get("os") != "android" || r.PostForm.Get("version") != "4.3.0" || r.PostForm.Get("appver") != "i4.2.0.1" {
			t.Errorf("ru login params = %v", r.PostForm)
		}
		var payload map[string]any
		_ = json.Unmarshal([]byte(r.PostForm.Get("reqData")), &payload)
		req, _ := payload["req"].(map[string]any)
		if req["app_version"] != "i4.3.0.1" || req["email"] != "user@example.com" {
			t.Errorf("ru login payload = %v", req)
		}
		writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{"user_id": "u1", "role_id": "r1"}})
	})
	for path, method := range map[string]string{
		"/v1/api/bodyIndex/bodyIndexList":         "v1/api/bodyIndexList",
		"/v1/api/bloodPressure/pressuresDataList": "v1/api/pressuresDataList",
	} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("method") != method || q.Get("os") != "android" {
				t.Errorf("ru list params = %v", q)
			}
			var payload map[string]any
			_ = json.Unmarshal([]byte(q.Get("reqData")), &payload)
			if payload["request"] == nil {
				t.Errorf("missing ru request payload: %v", payload)
			}
			writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{"records": []any{}, "continue": false}})
		})
	}
	mux.HandleFunc("/v1/api/bodyGirth/list", func(w http.ResponseWriter, r *http.Request) {
		verifyRUDialect(t, r, "v1/api/bodyGirth/list")
		writeJSON(w, map[string]any{"code": 0, "resp": []any{}})
	})
	mux.HandleFunc("/v1/api/analyze/bodyIndexAnalyze", func(w http.ResponseWriter, r *http.Request) {
		verifyRUDialect(t, r, "v1/api/analyze/bodyIndexAnalyze")
		writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{"bodyAge": 30}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := NewClient(Credentials{Email: "user@example.com", Password: "secret", Region: "ru", APIBase: srv.URL + "/v1/api", DeviceID: "DEV"})
	if _, err := client.Sync(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Girth(context.Background(), "r1", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := client.BodyAnalysis(context.Background(), "r1", "b1"); err != nil {
		t.Fatal(err)
	}
}

func verifyRUDialect(t *testing.T, r *http.Request, method string) {
	t.Helper()
	q := r.URL.Query()
	if q.Get("method") != method || q.Get("os") != "android" {
		t.Errorf("ru %s params = %v", method, q)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(q.Get("reqData")), &payload); err != nil {
		t.Errorf("ru %s reqData: %v", method, err)
		return
	}
	if payload["request"] == nil {
		t.Errorf("ru %s missing request payload: %v", method, payload)
	}
}

func TestHTTPErrorAndBadJSON(t *testing.T) {
	for name, body := range map[string]string{"500": `{"code":0}`, "bad": `not-json`} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if name == "500" {
					w.WriteHeader(http.StatusInternalServerError)
				}
				_, _ = fmt.Fprint(w, body)
			}))
			defer srv.Close()
			client := NewClient(Credentials{Email: "u", Password: "p", Region: "intl", APIBase: srv.URL, DeviceID: "D"})
			if _, err := client.Login(context.Background()); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestSanitizeError(t *testing.T) {
	inner := errors.New("dial tcp 10.0.0.1:443: connect: connection refused")
	err := sanitizeError(&url.Error{Op: "Get", URL: "https://user:pass@example.test/v1/api", Err: inner})
	if !strings.Contains(err.Error(), "Get request failed: dial tcp") {
		t.Fatalf("sanitizeError = %q", err)
	}
	if strings.Contains(err.Error(), "user:pass") || strings.Contains(err.Error(), "example.test") {
		t.Fatalf("URL leaked: %q", err)
	}
	plain := errors.New("plain failure")
	if got := sanitizeError(plain); got != plain {
		t.Fatalf("sanitizeError(plain) = %v", got)
	}
}

func TestEnvelopeError(t *testing.T) {
	tests := []struct {
		name     string
		envelope map[string]any
		wantNil  bool
		wantCode int
		wantMsg  string
	}{
		{name: "code zero", envelope: map[string]any{"code": 0}, wantNil: true},
		{name: "code 200", envelope: map[string]any{"code": 200}, wantNil: true},
		{name: "message field", envelope: map[string]any{"code": 401, "message": "bad password"}, wantCode: 401, wantMsg: "bad password"},
		{name: "msg field", envelope: map[string]any{"code": 500, "msg": "boom"}, wantCode: 500, wantMsg: "boom"},
		{name: "code only", envelope: map[string]any{"code": 403}, wantCode: 403},
		{name: "numeric string code", envelope: map[string]any{"code": "409", "msg": "conflict"}, wantCode: 409, wantMsg: "conflict"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := envelopeError(tt.envelope)
			if tt.wantNil {
				if err != nil {
					t.Fatalf("envelopeError = %v, want nil", err)
				}
				return
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("envelopeError = %T %v, want *APIError", err, err)
			}
			if apiErr.Code != tt.wantCode || apiErr.Message != tt.wantMsg {
				t.Fatalf("APIError = %+v, want code=%d message=%q", apiErr, tt.wantCode, tt.wantMsg)
			}
		})
	}
}

func TestLoginEnvelopeError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 401, "msg": "bad password"})
	}))
	defer srv.Close()
	client := NewClient(Credentials{Email: "u", Password: "p", Region: "intl", APIBase: srv.URL, DeviceID: "D"})
	_, err := client.Login(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 401 || apiErr.Message != "bad password" {
		t.Fatalf("Login error = %T %v", err, err)
	}
}

func TestLoginMissingIdentity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{"user_id": "u1"}})
	}))
	defer srv.Close()
	client := NewClient(Credentials{Email: "u", Password: "p", Region: "intl", APIBase: srv.URL, DeviceID: "D"})
	if _, err := client.Login(context.Background()); err == nil || !strings.Contains(err.Error(), "missing user or role") {
		t.Fatalf("Login error = %v", err)
	}
}

func girthTestServer(t *testing.T, handler func(w http.ResponseWriter, typ string)) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/api/account/login", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{"user_id": "u1", "role_id": "r1"}})
	})
	mux.HandleFunc("/v1/api/bodyGirth/list", func(w http.ResponseWriter, r *http.Request) {
		handler(w, r.URL.Query().Get("type"))
	})
	return httptest.NewServer(mux)
}

func TestGirthPartialUpstreamFailure(t *testing.T) {
	srv := girthTestServer(t, func(w http.ResponseWriter, typ string) {
		switch typ {
		case "1":
			writeJSON(w, map[string]any{"code": 0, "resp": []any{
				map[string]any{"type": 1, "measure": 42, "createTime": time.Now().Unix() - 60},
			}})
		case "2":
			writeJSON(w, map[string]any{"code": 500, "msg": "boom"})
		default:
			writeJSON(w, map[string]any{"code": 0, "resp": []any{}})
		}
	})
	defer srv.Close()
	client := NewClient(Credentials{Email: "u", Password: "p", Region: "intl", APIBase: srv.URL + "/v1/api", DeviceID: "D"})
	result, err := client.Girth(context.Background(), "r1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 1 || result.Rows[0].Part != "shoulder_width" || result.Rows[0].MeasureCM != 42 {
		t.Fatalf("rows = %+v", result.Rows)
	}
	if result.Errors["upper_bust"] != "picooc API error 500: boom" {
		t.Fatalf("warnings = %+v", result.Errors)
	}
}

func TestGirthAllPartsUnavailable(t *testing.T) {
	srv := girthTestServer(t, func(w http.ResponseWriter, _ string) {
		writeJSON(w, map[string]any{"code": 500, "msg": "down"})
	})
	defer srv.Close()
	client := NewClient(Credentials{Email: "u", Password: "p", Region: "intl", APIBase: srv.URL + "/v1/api", DeviceID: "D"})
	_, err := client.Girth(context.Background(), "r1", 1)
	if err == nil || !strings.Contains(err.Error(), "body girth unavailable") {
		t.Fatalf("Girth error = %v", err)
	}
}

func TestGirthPaginationDeduplicates(t *testing.T) {
	base := time.Now().Unix() - 600
	var requests int32
	srv := girthTestServer(t, func(w http.ResponseWriter, typ string) {
		if typ != "1" {
			writeJSON(w, map[string]any{"code": 0, "resp": []any{}})
			return
		}
		atomic.AddInt32(&requests, 1)
		rows := make([]any, 40)
		for i := range rows {
			rows[i] = map[string]any{"type": 1, "measure": 80 + i, "createTime": base - 100*int64(i)}
		}
		writeJSON(w, map[string]any{"code": 0, "resp": rows})
	})
	defer srv.Close()
	client := NewClient(Credentials{Email: "u", Password: "p", Region: "intl", APIBase: srv.URL + "/v1/api", DeviceID: "D"})
	result, err := client.Girth(context.Background(), "r1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 40 {
		t.Fatalf("rows = %d, want 40 after dedupe", len(result.Rows))
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2 pages", requests)
	}
}

func TestSyncNonAdvancingCursor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/api/account/login" {
			writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{"user_id": "u1", "role_id": "r1"}})
			return
		}
		writeJSON(w, map[string]any{"code": 0, "resp": map[string]any{
			"records":  []any{map[string]any{"bodyTime": time.Now().Unix(), "weight": 70}},
			"continue": true, "lastTime": 1,
		}})
	}))
	defer srv.Close()
	client := NewClient(Credentials{Email: "u", Password: "p", Region: "intl", APIBase: srv.URL + "/v1/api", DeviceID: "D"})
	if _, err := client.Sync(context.Background(), 1); err == nil {
		t.Fatal("expected non-advancing cursor error")
	}
}
