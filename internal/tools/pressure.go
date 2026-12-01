package tools

import (
	"context"
	"sort"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerPressure(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_blood_pressure_history",
		Description: "Read-only. Blood-pressure records filtered by family role and time, newest first.",
		Annotations: readOnly(),
	}, bind(s, handlePressure))
}

func handlePressure(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in measurementInput) (*mcp.CallToolResult, any, error) {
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
	rows := make([]picooc.Pressure, 0)
	for _, row := range snapshot.Pressures {
		if row.RoleID != role || (!since.IsZero() && row.MeasuredAt.Before(since)) || (!until.IsZero() && row.MeasuredAt.After(until)) {
			continue
		}
		rows = append(rows, row)
	}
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
	return api.ToolResult(map[string]any{"suid": role, "pressures": rows, "count": len(rows), "total": total}, false)
}
