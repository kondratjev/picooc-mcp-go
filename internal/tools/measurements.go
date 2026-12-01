package tools

import (
	"context"
	"sort"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerMeasurements(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_latest_measurement",
		Description: "Read-only. Latest body-composition measurement for the active or selected family role.",
		Annotations: readOnly(),
	}, bind(s, handleLatest))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_measurement_history",
		Description: "Read-only. Body-composition measurements filtered by role and time, newest first.",
		Annotations: readOnly(),
	}, bind(s, handleHistory))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "refresh_sync",
		Description: "Read-only. Bypass the snapshot cache and download body and blood-pressure records for every family role.",
		Annotations: readOnly(),
	}, bind(s, handleRefresh))
}

type measurementInput struct {
	SUID   string `json:"suid,omitempty" jsonschema:"Family role id or name; defaults to the active role"`
	Since  string `json:"since,omitempty" jsonschema:"Window start (RFC3339 or date)"`
	Until  string `json:"until,omitempty" jsonschema:"Window end (RFC3339 or date)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum rows, default 100, max 1000"`
	Offset int    `json:"offset,omitempty" jsonschema:"Rows to skip"`
}

func handleLatest(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in measurementInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	role, err := resolveRole(snapshot, in.SUID)
	if err != nil {
		return api.ErrorResult("unknown_role", err.Error(), "Call list_users to see role ids and names.")
	}
	latest := picooc.Latest(snapshot.Measurements, role, time.Time{}, time.Time{})
	if latest == nil {
		return api.ErrorResult("no_measurement", "No measurements found for this role", "Weigh in and call refresh_sync.")
	}
	return api.ToolResult(latest, false)
}

func handleHistory(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in measurementInput) (*mcp.CallToolResult, any, error) {
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	if in.Offset < 0 {
		in.Offset = 0
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	role, err := resolveRole(snapshot, in.SUID)
	if err != nil {
		return api.ErrorResult("unknown_role", err.Error(), "Call list_users to see role ids and names.")
	}
	rows := picooc.Filter(snapshot.Measurements, role, since, until)
	sort.Slice(rows, func(i, j int) bool { return rows[i].MeasuredAt.After(rows[j].MeasuredAt) })
	total := len(rows)
	if in.Offset > len(rows) {
		rows = nil
	} else {
		rows = rows[in.Offset:]
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return api.ToolResult(map[string]any{"suid": role, "measurements": rows, "count": len(rows), "total": total}, false)
}

func handleRefresh(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Refresh(ctx)
	if err != nil {
		return snapshotError(err)
	}
	counts := map[string]any{"synced_at": snapshot.FetchedAt, "body": len(snapshot.Measurements), "pressure": len(snapshot.Pressures), "roles": len(snapshot.Roles)}
	return api.ToolResult(counts, false)
}
