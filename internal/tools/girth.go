package tools

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerGirth(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_body_girth_history",
		Description: "Read-only. Body girth measurements for the active or selected family role: waist, chest, hip, arms, thighs and calves.",
		Annotations: readOnly(),
	}, bind(s, handleGirth))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_body_analysis",
		Description: "Read-only. Picooc server-side body report for a measurement: body type, score, BMI report and detailed composition advice.",
		Annotations: readOnly(),
	}, bind(s, handleBodyAnalysis))
}

type girthInput struct {
	SUID   string `json:"suid,omitempty" jsonschema:"Family role id or name; defaults to the active role"`
	Type   int    `json:"type,omitempty" jsonschema:"Body part type 1-12; omit for all parts"`
	Since  string `json:"since,omitempty" jsonschema:"Window start (RFC3339 or date)"`
	Until  string `json:"until,omitempty" jsonschema:"Window end (RFC3339 or date)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum rows, default 100, max 1000"`
	Offset int    `json:"offset,omitempty" jsonschema:"Rows to skip"`
}

func handleGirth(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in girthInput) (*mcp.CallToolResult, any, error) {
	if in.Type < 0 || in.Type > 12 {
		return api.ErrorResult("invalid_type", "type must be between 1 and 12", "Omit type to return every body part.")
	}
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
	result, err := s.Girth(ctx, role)
	if err != nil {
		return api.ErrorResult("girth_failed", err.Error(), "Retry once; the body-girth endpoint is part of the newer Picooc API.")
	}
	rows := make([]picooc.Girth, 0, len(result.Rows))
	for _, row := range result.Rows {
		if in.Type > 0 && row.Type != in.Type {
			continue
		}
		if !since.IsZero() && row.MeasuredAt.Before(since) {
			continue
		}
		if !until.IsZero() && row.MeasuredAt.After(until) {
			continue
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].MeasuredAt.After(rows[j].MeasuredAt) })
	all := rows
	total := len(rows)
	if in.Offset > len(rows) {
		rows = nil
	} else {
		rows = rows[in.Offset:]
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	parts := latestGirthParts(all, in.Type)
	payload := map[string]any{"suid": role, "measurements": rows, "parts": parts, "count": len(rows), "total": total}
	if len(result.Errors) > 0 {
		payload["warnings"] = result.Errors
	}
	return api.ToolResult(payload, false)
}

func latestGirthParts(rows []picooc.Girth, onlyType int) []map[string]any {
	latest := map[int]picooc.Girth{}
	for _, row := range rows {
		if current, ok := latest[row.Type]; !ok || row.MeasuredAt.After(current.MeasuredAt) {
			latest[row.Type] = row
		}
	}
	types := make([]int, 0, len(latest))
	for typ := range latest {
		if onlyType == 0 || typ == onlyType {
			types = append(types, typ)
		}
	}
	sort.Ints(types)
	parts := make([]map[string]any, 0, len(types))
	for _, typ := range types {
		row := latest[typ]
		parts = append(parts, map[string]any{
			"type": typ, "part": picooc.GirthPartName(typ), "measure_cm": row.MeasureCM, "measured_at": row.MeasuredAt,
		})
	}
	return parts
}

type analysisInput struct {
	SUID        string `json:"suid,omitempty" jsonschema:"Family role id or name; defaults to the active role"`
	BodyIndexID string `json:"body_index_id,omitempty" jsonschema:"Measurement server id; defaults to the latest measurement"`
}

func handleBodyAnalysis(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in analysisInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	role, err := resolveRole(snapshot, in.SUID)
	if err != nil {
		return api.ErrorResult("unknown_role", err.Error(), "Call list_users to see role ids and names.")
	}
	bodyID := strings.TrimSpace(in.BodyIndexID)
	var found *picooc.Measurement
	if bodyID == "" {
		found = picooc.Latest(snapshot.Measurements, role, time.Time{}, time.Time{})
		if found == nil {
			return api.ErrorResult("no_measurement", "No measurements found for this role", "Weigh in and call refresh_sync.")
		}
		bodyID = found.BodyIndexID
		if bodyID == "" {
			return api.ErrorResult("no_body_index_id", "The latest measurement has no server id", "Call refresh_sync, then retry.")
		}
	} else {
		for i := range snapshot.Measurements {
			if snapshot.Measurements[i].RoleID == role && snapshot.Measurements[i].BodyIndexID == bodyID {
				found = &snapshot.Measurements[i]
				break
			}
		}
	}
	analysis, err := s.Analysis(ctx, role, bodyID)
	if err != nil {
		return api.ErrorResult("analysis_failed", err.Error(), "Retry once. Some old measurements do not have a server analysis.")
	}
	payload := map[string]any{"suid": role, "body_index_id": bodyID, "analysis": analysis}
	if found != nil {
		payload["measured_at"] = found.MeasuredAt
		payload["weight_kg"] = found.WeightKg
	}
	return api.ToolResult(payload, false)
}
