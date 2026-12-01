package tools

import (
	"context"
	"strings"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerAnalytics(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_body_composition_summary",
		Description: "Read-only. Latest values, min/max/average and deltas for weight and body-composition metrics.",
		Annotations: readOnly(),
	}, bind(s, handleSummary))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_trend",
		Description: "Read-only. Weekly trend and kg/week slope for one body metric.",
		Annotations: readOnly(),
	}, bind(s, handleTrend))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "compare_measurements",
		Description: "Read-only. Last measurement at or before each time and per-metric delta. Date-only inputs mean end of day.",
		Annotations: readOnly(),
	}, bind(s, handleCompare))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_family_overview",
		Description: "Read-only. One row per family role with count, first/latest weight and change over the window.",
		Annotations: readOnly(),
	}, bind(s, handleFamily))
}

type windowInput struct {
	SUID  string `json:"suid,omitempty" jsonschema:"Family role id or name; defaults to the active role"`
	Since string `json:"since,omitempty" jsonschema:"Window start (RFC3339 or date)"`
	Until string `json:"until,omitempty" jsonschema:"Window end (RFC3339 or date)"`
}

type trendInput struct {
	windowInput
	Metric string `json:"metric,omitempty" jsonschema:"Metric: weight_kg, bmi, body_fat_pct, body_water_pct, muscle_pct, muscle_mass_kg, skeletal_muscle_kg, bone_mass_kg, visceral_fat, bmr, body_age"`
}

func handleSummary(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in windowInput) (*mcp.CallToolResult, any, error) {
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	role, err := resolveRole(snapshot, in.SUID)
	if err != nil {
		return api.ErrorResult("unknown_role", err.Error(), "Call list_users to see role ids and names.")
	}
	if since.IsZero() {
		since = snapshot.FetchedAt.AddDate(0, 0, -90)
	}
	latest := picooc.Latest(snapshot.Measurements, role, since, until)
	metrics := []string{"weight_kg", "bmi", "body_fat_pct", "body_water_pct", "muscle_pct", "muscle_mass_kg", "skeletal_muscle_kg", "bone_mass_kg", "visceral_fat", "bmr", "body_age"}
	stats := map[string]picooc.Stats{}
	for _, metric := range metrics {
		stats[metric] = picooc.BuildStats(snapshot.Measurements, role, metric, since, until)
	}
	return api.ToolResult(map[string]any{"suid": role, "since": since, "until": until, "latest": latest, "stats": stats}, false)
}

func handleTrend(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in trendInput) (*mcp.CallToolResult, any, error) {
	metric := strings.TrimSpace(in.Metric)
	if metric == "" {
		metric = "weight_kg"
	}
	if !validMetric(metric) {
		return api.ErrorResult("invalid_metric", "unknown metric "+metric, "Use weight_kg, bmi, body_fat_pct, body_water_pct, muscle_pct, muscle_mass_kg, skeletal_muscle_kg, bone_mass_kg, visceral_fat, bmr or body_age.")
	}
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	role, err := resolveRole(snapshot, in.SUID)
	if err != nil {
		return api.ErrorResult("unknown_role", err.Error(), "Call list_users to see role ids and names.")
	}
	if since.IsZero() {
		since = snapshot.FetchedAt.AddDate(0, 0, -90)
	}
	return api.ToolResult(picooc.BuildTrend(snapshot.Measurements, role, metric, since, until), false)
}

type compareInput struct {
	SUID string `json:"suid,omitempty" jsonschema:"Family role id or name; defaults to the active role"`
	From string `json:"from" jsonschema:"Reference time (RFC3339 or date)"`
	To   string `json:"to" jsonschema:"Comparison time (RFC3339 or date)"`
}

func handleCompare(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in compareInput) (*mcp.CallToolResult, any, error) {
	from, ok := parseCompareTime(in.From)
	if !ok {
		return api.ErrorResult("invalid_time", "invalid from time", "Use RFC3339 or YYYY-MM-DD.")
	}
	to, ok := parseCompareTime(in.To)
	if !ok {
		return api.ErrorResult("invalid_time", "invalid to time", "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	role, err := resolveRole(snapshot, in.SUID)
	if err != nil {
		return api.ErrorResult("unknown_role", err.Error(), "Call list_users to see role ids and names.")
	}
	before, after, err := picooc.Compare(snapshot.Measurements, role, from, to)
	if err != nil {
		return api.ErrorResult("no_measurement", err.Error(), "Widen the window or weigh in.")
	}
	return api.ToolResult(map[string]any{"suid": role, "from": before, "to": after, "delta": comparisonDelta(before, after)}, false)
}

func handleFamily(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in windowInput) (*mcp.CallToolResult, any, error) {
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	if since.IsZero() {
		since = snapshot.FetchedAt.AddDate(0, 0, -90)
	}
	active := activeRole(snapshot)
	profiles := make([]map[string]any, 0, len(snapshot.Roles))
	for _, role := range snapshot.Roles {
		rows := picooc.Filter(snapshot.Measurements, role.ID, since, until)
		var first, last *picooc.Measurement
		for i := range rows {
			if first == nil || rows[i].MeasuredAt.Before(first.MeasuredAt) {
				first = &rows[i]
			}
			if last == nil || rows[i].MeasuredAt.After(last.MeasuredAt) {
				last = &rows[i]
			}
		}
		item := map[string]any{"suid": role.ID, "name": role.Name, "active": role.ID == active, "count": len(rows)}
		if first != nil {
			item["first"] = first
		}
		if last != nil {
			item["latest"] = last
		}
		if first != nil && last != nil {
			item["change_kg"] = last.WeightKg - first.WeightKg
		}
		profiles = append(profiles, item)
	}
	return api.ToolResult(map[string]any{"since": since, "until": until, "profiles": profiles, "count": len(profiles)}, false)
}

func comparisonDelta(from, to picooc.Measurement) map[string]*float64 {
	out := map[string]*float64{}
	for name, pair := range map[string][2]float64{
		"weight_kg": {from.WeightKg, to.WeightKg}, "bmi": {from.BMI, to.BMI},
		"body_fat_pct": {from.BodyFatPct, to.BodyFatPct}, "body_water_pct": {from.BodyWaterPct, to.BodyWaterPct},
		"muscle_pct": {from.MusclePct, to.MusclePct}, "bone_mass_kg": {from.BoneMassKg, to.BoneMassKg},
	} {
		if pair[0] > 0 && pair[1] > 0 {
			delta := pair[1] - pair[0]
			out[name] = &delta
		}
	}
	return out
}
func validMetric(metric string) bool {
	return map[string]bool{"weight_kg": true, "bmi": true, "body_fat_pct": true, "body_water_pct": true, "muscle_pct": true, "muscle_mass_kg": true, "skeletal_muscle_kg": true, "bone_mass_kg": true, "visceral_fat": true, "bmr": true, "body_age": true}[metric]
}
