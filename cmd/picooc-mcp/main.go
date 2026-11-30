package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var version = "dev"

const instructions = `Picooc MCP server reads weight, body-composition and blood-pressure data from the unofficial Picooc clouds.

1. SETUP: call check_auth_status first. If no account is configured, call setup_credentials with the Picooc email, password and region (intl, ru or cn). Credentials persist in ~/.picooc-mcp/config.json; the password is stored only in that 0600 file.
2. READ: list_users shows family roles; get_latest_measurement, get_measurement_history, get_body_girth_history, get_body_composition_summary, get_trend, compare_measurements, get_family_overview, get_blood_pressure_history and get_raw_collection cover the data. get_body_analysis returns the Picooc server report; export_data writes CSV or JSON.
3. SYNC: the first read logs in and downloads the configured history window (default 2200 days). Snapshots are cached for five minutes; refresh_sync forces a fresh download.

Picooc has no public developer API. Read-only tools never write to Picooc. Weights are kg, heights cm, body composition percent. Over HTTP, X-MCP-User selects the profile; stdio uses "default". Every tool except setup_credentials is read-only.`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server, err := buildServer()
	if err != nil {
		log.Fatalf("picooc-mcp: %v", err)
	}
	if port := os.Getenv("PORT"); port != "" {
		runHTTP(ctx, server, port)
		return
	}
	if err := server.MCP().Run(ctx, &mcp.StdioTransport{}); err != nil {
		log.Printf("picooc-mcp: %v", err)
	}
}

func buildServer() (*api.Server, error) {
	ms := mcp.NewServer(&mcp.Implementation{Name: "picooc-mcp", Version: version}, &mcp.ServerOptions{Instructions: instructions})
	server, err := api.New(ms)
	if err != nil {
		return nil, err
	}
	tools.RegisterAll(server)
	return server, nil
}

func runHTTP(ctx context.Context, server *api.Server, port string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", healthz)
	mux.Handle("/mcp", mcpHandler(server))
	httpServer := &http.Server{Addr: ":" + port, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: time.Minute}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}()
	log.Printf("picooc-mcp %s listening on :%s", version, port)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Printf("picooc-mcp: %v", err)
	}
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func mcpHandler(server *api.Server) http.Handler {
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server.MCP() }, &mcp.StreamableHTTPOptions{Stateless: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user := r.Header.Get("X-MCP-User"); user != "" {
			r = r.WithContext(api.WithUser(r.Context(), user))
		}
		handler.ServeHTTP(w, r)
	})
}
