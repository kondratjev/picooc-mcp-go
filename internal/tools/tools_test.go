package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func toolSession(t *testing.T) *mcp.ClientSession {
	t.Helper()
	t.Setenv("PICOOC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		switch r.URL.Path {
		case "/v1/api/account/login":
			payload = map[string]any{"code": 0, "resp": map[string]any{
				"user_id": "u1", "role_id": "r1",
				"roles": []any{map[string]any{"role_id": "r2", "role_name": "Partner"}},
			}}
		case "/v1/api/bodyIndex/bodyIndexList":
			payload = map[string]any{"code": 0, "resp": map[string]any{
				"records":  []any{map[string]any{"bodyTime": fmt.Sprint(time.Now().Unix() - 60), "weight": 70, "body_fat": 20, "body_index_id": "b1"}},
				"continue": false,
			}}
		case "/v1/api/bodyGirth/list":
			payload = map[string]any{"code": 0, "resp": []any{}}
			if r.URL.Query().Get("type") == "6" {
				payload["resp"] = []any{map[string]any{"id": 1, "type": 6, "measure": 80.5, "createTime": time.Now().Unix() - 60}}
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
	call(t, session, "setup_credentials", map[string]any{"email": "user@example.com", "password": "secret", "region": "intl"})
	return session
}

func call(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	raw, _ := json.Marshal(args)
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(raw)})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("%s failed: %v", name, res.Content)
	}
	var out strings.Builder
	for _, item := range res.Content {
		if text, ok := item.(*mcp.TextContent); ok {
			out.WriteString(text.Text)
		}
	}
	return out.String()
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
