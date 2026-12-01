package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func fakeServer(t *testing.T, logins *int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/api/account/login", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(logins, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "resp": map[string]any{
			"user_id": "u1", "role_id": "r1",
			"roles": []any{map[string]any{"role_id": "r2", "role_name": "Partner"}},
		}})
	})
	mux.HandleFunc("/v1/api/bodyIndex/bodyIndexList", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "resp": map[string]any{
			"records":  []any{map[string]any{"bodyTime": fmt.Sprint(time.Now().Unix() - 60), "weight": 70, "body_fat": 20}},
			"continue": false,
		}})
	})
	mux.HandleFunc("/v1/api/bloodPressure/pressuresDataList", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "resp": map[string]any{"records": []any{}, "continue": false}})
	})
	mux.HandleFunc("/v1/api/bodyGirth/list", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "resp": []any{map[string]any{
			"id": 1, "roleId": "r1", "type": 6, "measure": 80, "createTime": time.Now().Unix() - 60,
		}}})
	})
	mux.HandleFunc("/v1/api/analyze/bodyIndexAnalyze", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "resp": map[string]any{"bodyAge": 30}})
	})
	return httptest.NewServer(mux)
}

func testServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("PICOOC_CONFIG", path)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	return NewWithConfig(nil, cfg), path
}

func TestSetupAndAuthStatus(t *testing.T) {
	var logins int32
	srv := fakeServer(t, &logins)
	defer srv.Close()
	t.Setenv("PICOOC_API_BASE", srv.URL+"/v1/api")
	server, path := testServer(t)
	profile, err := server.Setup(context.Background(), SetupInput{Email: "user@example.com", Password: "secret", Region: "intl"})
	if err != nil {
		t.Fatal(err)
	}
	if profile.UserID != "u1" || profile.RoleID != "r1" || len(profile.Roles) != 2 {
		t.Fatalf("profile = %+v", profile)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	status := server.AuthStatus(context.Background())
	if !status.Configured || !status.PasswordSet || status.Roles != 2 || status.UserID != "u1" {
		t.Fatalf("status = %+v", status)
	}
	other := server.AuthStatus(WithUser(context.Background(), "other"))
	if other.Configured || other.Profile != "other" {
		t.Fatalf("isolation broken: %+v", other)
	}
}

func TestSetupSaveFailureKeepsOldProfileAndClearsCaches(t *testing.T) {
	var logins int32
	srv := fakeServer(t, &logins)
	defer srv.Close()
	t.Setenv("PICOOC_API_BASE", srv.URL+"/v1/api")
	server, path := testServer(t)
	ctx := context.Background()
	if _, err := server.Setup(ctx, SetupInput{Email: "old@example.com", Password: "old", Region: "intl"}); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Snapshot(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Girth(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Analysis(ctx, "r1", "b1"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil { // rename over a directory fails
		t.Fatal(err)
	}
	if _, err := server.Setup(ctx, SetupInput{Email: "new@example.com", Password: "new", Region: "intl"}); err == nil {
		t.Fatal("expected save failure")
	}
	profile := server.cfg.GetProfile("default")
	if profile == nil || profile.Email != "old@example.com" {
		t.Fatalf("profile was not rolled back: %+v", profile)
	}
	if len(server.girths) != 0 || len(server.analyses) != 0 {
		t.Fatalf("caches survived replacement: girth=%d analysis=%d", len(server.girths), len(server.analyses))
	}
}

func TestSnapshotCacheAndRefresh(t *testing.T) {
	var logins int32
	srv := fakeServer(t, &logins)
	defer srv.Close()
	t.Setenv("PICOOC_API_BASE", srv.URL+"/v1/api")
	server, _ := testServer(t)
	if _, err := server.Setup(context.Background(), SetupInput{Email: "user@example.com", Password: "secret", Region: "intl"}); err != nil {
		t.Fatal(err)
	}
	first, err := server.Snapshot(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Measurements) != 2 {
		t.Fatalf("measurements = %d", len(first.Measurements))
	}
	if _, err := server.Snapshot(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if logins != 2 { // one in Setup, one in the first fetch
		t.Fatalf("logins = %d, want 2", logins)
	}
	if _, err := server.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if logins != 3 {
		t.Fatalf("logins = %d, want 3", logins)
	}
}

func TestErrorResult(t *testing.T) {
	t.Run("with hint", func(t *testing.T) {
		result, _, err := ErrorResult("invalid_time", "bad since", "Use RFC3339.")
		if err != nil {
			t.Fatal(err)
		}
		if !result.IsError {
			t.Fatal("IsError = false")
		}
		text := result.Content[0].(*mcp.TextContent).Text
		var payload struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
				Hint    string `json:"hint"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(text), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Error.Code != "invalid_time" || payload.Error.Message != "bad since" || payload.Error.Hint != "Use RFC3339." {
			t.Fatalf("payload = %+v", payload)
		}
	})

	t.Run("without hint", func(t *testing.T) {
		result, _, err := ErrorResult("sync_failed", "down", "")
		if err != nil {
			t.Fatal(err)
		}
		text := result.Content[0].(*mcp.TextContent).Text
		var payload map[string]map[string]string
		if err := json.Unmarshal([]byte(text), &payload); err != nil {
			t.Fatal(err)
		}
		if _, ok := payload["error"]["hint"]; ok {
			t.Fatalf("empty hint present: %s", text)
		}
	})
}

func TestToolResultEncodeFailure(t *testing.T) {
	result, _, err := ToolResult(map[string]any{"bad": make(chan int)}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Fatal("IsError = false")
	}
	if text := result.Content[0].(*mcp.TextContent).Text; !strings.Contains(text, "encode_result") {
		t.Fatalf("text = %s", text)
	}
}
