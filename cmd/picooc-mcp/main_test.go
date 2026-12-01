package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestBuildServerTools(t *testing.T) {
	t.Setenv("PICOOC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	server, err := buildServer()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	go func() { _ = server.MCP().Run(ctx, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tools) != 15 {
		t.Fatalf("tools = %d, want 15", len(result.Tools))
	}
	seen := map[string]bool{}
	for _, tool := range result.Tools {
		seen[tool.Name] = true
		if tool.Name == "setup_credentials" {
			if tool.Annotations.ReadOnlyHint {
				t.Fatal("setup_credentials must not be read-only")
			}
		} else if !tool.Annotations.ReadOnlyHint {
			t.Fatalf("%s must be read-only", tool.Name)
		}
	}
	for _, name := range []string{"check_auth_status", "list_users", "get_latest_measurement", "get_body_girth_history", "get_body_analysis", "refresh_sync", "export_data"} {
		if !seen[name] {
			t.Fatalf("missing tool %s", name)
		}
	}
}

func TestHealthz(t *testing.T) {
	rec := httptest.NewRecorder()
	healthz(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Fatalf("body = %v", body)
	}
}

type headerTransport struct {
	header http.Header
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	for key, values := range t.header {
		req.Header[key] = values
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestMCPHandlerStreamableHTTPAndUserHeader(t *testing.T) {
	t.Setenv("PICOOC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	server, err := buildServer()
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(mcpHandler(server))
	defer httpServer.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	transport := &mcp.StreamableClientTransport{
		Endpoint:             httpServer.URL,
		HTTPClient:           &http.Client{Transport: headerTransport{header: http.Header{"X-Mcp-User": {"alice"}}}},
		DisableStandaloneSSE: true,
	}
	session, err := client.Connect(context.Background(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "check_auth_status", Arguments: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(*mcp.TextContent).Text
	var status struct {
		Profile    string `json:"profile"`
		Configured bool   `json:"configured"`
	}
	if err := json.Unmarshal([]byte(text), &status); err != nil {
		t.Fatalf("status %q: %v", text, err)
	}
	if status.Profile != "alice" || status.Configured {
		t.Fatalf("status = %+v", status)
	}
}
