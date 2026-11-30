package tools

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type emptyInput struct{}

func readOnly() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
}

func writeNonIdempotent() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: false}
}

func bind[In, Out any](s *api.Server, fn func(*api.Server, context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)) func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		return fn(s, ctx, req, in)
	}
}

func RegisterAll(s *api.Server) {
	registerAuth(s)
	registerMeasurements(s)
	registerGirth(s)
	registerAnalytics(s)
	registerPressure(s)
	registerRaw(s)
	registerExport(s)
}

type setupInput struct {
	Email    string `json:"email" jsonschema:"Picooc account email"`
	Password string `json:"password" jsonschema:"Picooc account password"`
	Region   string `json:"region,omitempty" jsonschema:"Region: intl, ru or cn"`
	Profile  string `json:"profile,omitempty" jsonschema:"Profile name; defaults to X-MCP-User or default"`
}

func registerAuth(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "check_auth_status",
		Description: "Read-only. Reports local Picooc credentials, active role, cache age and configuration path without network access.",
		Annotations: readOnly(),
	}, bind(s, handleAuthStatus))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "setup_credentials",
		Description: "Validate Picooc email/password, discover family roles and save credentials to ~/.picooc-mcp/config.json.",
		Annotations: writeNonIdempotent(),
	}, bind(s, handleSetup))
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "list_users",
		Description: "Read-only. List family roles/profiles with the active role marked.",
		Annotations: readOnly(),
	}, bind(s, handleListUsers))
}

func handleAuthStatus(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	return api.ToolResult(s.AuthStatus(ctx), false)
}

func handleSetup(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in setupInput) (*mcp.CallToolResult, any, error) {
	profile := strings.TrimSpace(in.Profile)
	if profile == "" {
		profile = api.UserID(ctx)
	}
	if profile == "" {
		profile = "default"
	}
	saved, err := s.Setup(ctx, api.SetupInput{Email: in.Email, Password: in.Password, Region: in.Region, Profile: profile})
	if err != nil {
		return api.ErrorResult("setup_failed", err.Error(), "Check the Picooc email/password and region, then retry once. Repeated failures can lock the account.")
	}
	return api.ToolResult(map[string]any{"profile": profile, "user_id": saved.UserID, "role_id": saved.RoleID, "roles": saved.Roles, "config_path": s.ConfigPath()}, false)
}

func handleListUsers(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	active := activeRole(snapshot)
	users := make([]map[string]any, 0, len(snapshot.Roles))
	for _, role := range snapshot.Roles {
		users = append(users, map[string]any{"suid": role.ID, "name": role.Name, "active": role.ID == active})
	}
	return api.ToolResult(map[string]any{"user_id": snapshot.UserID, "active_suid": active, "users": users, "count": len(users)}, false)
}

func activeRole(snapshot *picooc.Snapshot) string {
	for _, role := range snapshot.Roles {
		if role.Main {
			return role.ID
		}
	}
	if len(snapshot.Roles) > 0 {
		return snapshot.Roles[0].ID
	}
	return ""
}

func resolveRole(snapshot *picooc.Snapshot, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return activeRole(snapshot), nil
	}
	for _, role := range snapshot.Roles {
		if role.ID == requested || role.Name == requested {
			return role.ID, nil
		}
	}
	return "", fmt.Errorf("unknown role %q", requested)
}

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

func registerRaw(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "get_raw_collection",
		Description: "Read-only. Redacted raw roles, body or blood_pressure sync rows.",
		Annotations: readOnly(),
	}, bind(s, handleRaw))
}

type rawInput struct {
	Collection string `json:"collection" jsonschema:"Collection: roles, body or blood_pressure"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum rows, default 50, max 1000"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Rows to skip"`
}

func handleRaw(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in rawInput) (*mcp.CallToolResult, any, error) {
	collection := strings.ToLower(strings.TrimSpace(in.Collection))
	if collection != "roles" && collection != "body" && collection != "blood_pressure" {
		return api.ErrorResult("invalid_collection", "unknown collection "+in.Collection, "Use roles, body or blood_pressure.")
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 50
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
	value := snapshot.Raw[collection]
	if collection == "roles" {
		value = snapshot.Roles
	}
	rows, ok := value.([]any)
	if !ok {
		if list, good := value.([]picooc.Role); good {
			rows = make([]any, len(list))
			for i := range list {
				rows[i] = list[i]
			}
			ok = true
		}
		if list, good := value.([]map[string]any); good {
			rows = make([]any, len(list))
			for i := range list {
				rows[i] = list[i]
			}
			ok = true
		}
	}
	if !ok {
		return api.ToolResult(map[string]any{"collection": collection, "data": value}, false)
	}
	total := len(rows)
	if in.Offset > len(rows) {
		rows = nil
	} else {
		rows = rows[in.Offset:]
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return api.ToolResult(map[string]any{"collection": collection, "rows": rows, "count": len(rows), "total": total}, false)
}

func registerExport(s *api.Server) {
	mcp.AddTool(s.MCP(), &mcp.Tool{
		Name:        "export_data",
		Description: "Read-only. Export body measurements or blood pressure as CSV or JSON text.",
		Annotations: readOnly(),
	}, bind(s, handleExport))
}

type exportInput struct {
	Dataset string `json:"dataset" jsonschema:"Dataset: measurements or pressure"`
	Format  string `json:"format,omitempty" jsonschema:"Output format: csv or json (default csv)"`
	SUID    string `json:"suid,omitempty" jsonschema:"Family role id or name; defaults to the active role"`
	Since   string `json:"since,omitempty" jsonschema:"Window start (RFC3339 or date)"`
	Until   string `json:"until,omitempty" jsonschema:"Window end (RFC3339 or date)"`
	Limit   int    `json:"limit,omitempty" jsonschema:"Maximum rows, default 5000, max 20000"`
}

func handleExport(s *api.Server, ctx context.Context, _ *mcp.CallToolRequest, in exportInput) (*mcp.CallToolResult, any, error) {
	dataset := strings.ToLower(strings.TrimSpace(in.Dataset))
	if dataset != "measurements" && dataset != "pressure" {
		return api.ErrorResult("invalid_dataset", "unknown dataset "+in.Dataset, "Use measurements or pressure.")
	}
	format := strings.ToLower(strings.TrimSpace(in.Format))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "json" {
		return api.ErrorResult("invalid_format", "unknown format "+in.Format, "Use csv or json.")
	}
	since, until, err := parseWindow(in.Since, in.Until)
	if err != nil {
		return api.ErrorResult("invalid_time", err.Error(), "Use RFC3339 or YYYY-MM-DD.")
	}
	if in.Limit <= 0 {
		in.Limit = 5000
	}
	if in.Limit > 20000 {
		in.Limit = 20000
	}
	snapshot, err := s.Snapshot(ctx, false)
	if err != nil {
		return snapshotError(err)
	}
	role, err := resolveRole(snapshot, in.SUID)
	if err != nil {
		return api.ErrorResult("unknown_role", err.Error(), "Call list_users to see role ids and names.")
	}
	var content string
	total := 0
	if dataset == "measurements" {
		rows := picooc.Filter(snapshot.Measurements, role, since, until)
		sort.Slice(rows, func(i, j int) bool { return rows[i].MeasuredAt.After(rows[j].MeasuredAt) })
		total = len(rows)
		if len(rows) > in.Limit {
			rows = rows[:in.Limit]
		}
		if format == "csv" {
			content, err = measurementCSV(rows)
		} else {
			data, _ := json.MarshalIndent(rows, "", "  ")
			content, err = string(data), nil
		}
	} else {
		rows := make([]picooc.Pressure, 0)
		for _, row := range snapshot.Pressures {
			if row.RoleID == role && (since.IsZero() || !row.MeasuredAt.Before(since)) && (until.IsZero() || !row.MeasuredAt.After(until)) {
				rows = append(rows, row)
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].MeasuredAt.After(rows[j].MeasuredAt) })
		total = len(rows)
		if len(rows) > in.Limit {
			rows = rows[:in.Limit]
		}
		if format == "csv" {
			content, err = pressureCSV(rows)
		} else {
			data, _ := json.MarshalIndent(rows, "", "  ")
			content, err = string(data), nil
		}
	}
	if err != nil {
		return api.ErrorResult("export_failed", err.Error(), "Retry with fewer rows.")
	}
	return api.ToolResult(map[string]any{"dataset": dataset, "format": format, "suid": role, "count": minInt(total, in.Limit), "total": total, "content": content}, false)
}

func measurementCSV(rows []picooc.Measurement) (string, error) {
	headers := []string{"suid", "role_name", "measured_at", "weight_kg", "bmi", "body_fat_pct", "body_water_pct", "bone_mass_kg", "muscle_pct", "muscle_mass_kg", "skeletal_muscle_kg", "visceral_fat", "subcutaneous_fat_pct", "bmr", "body_age", "impedance", "mac"}
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	if err := writer.Write(headers); err != nil {
		return "", err
	}
	for _, row := range rows {
		record := []string{row.RoleID, row.RoleName, row.MeasuredAt.UTC().Format(time.RFC3339), f(row.WeightKg), f(row.BMI), f(row.BodyFatPct), f(row.BodyWaterPct), f(row.BoneMassKg), f(row.MusclePct), f(row.MuscleMassKg), f(row.SkeletalMuscleKg), f(row.VisceralFat), f(row.SubcutaneousPct), f(row.BMR), f(row.BodyAge), f(row.Impedance), row.MAC}
		if err := writer.Write(record); err != nil {
			return "", err
		}
	}
	writer.Flush()
	return buf.String(), writer.Error()
}

func pressureCSV(rows []picooc.Pressure) (string, error) {
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	if err := writer.Write([]string{"suid", "role_name", "measured_at", "systolic", "diastolic", "pulse"}); err != nil {
		return "", err
	}
	for _, row := range rows {
		if err := writer.Write([]string{row.RoleID, row.RoleName, row.MeasuredAt.UTC().Format(time.RFC3339), f(row.Systolic), f(row.Diastolic), f(row.Pulse)}); err != nil {
			return "", err
		}
	}
	writer.Flush()
	return buf.String(), writer.Error()
}

func f(value float64) string {
	if value == 0 {
		return ""
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func validMetric(metric string) bool {
	return map[string]bool{"weight_kg": true, "bmi": true, "body_fat_pct": true, "body_water_pct": true, "muscle_pct": true, "muscle_mass_kg": true, "skeletal_muscle_kg": true, "bone_mass_kg": true, "visceral_fat": true, "bmr": true, "body_age": true}[metric]
}

func parseWindow(sinceRaw, untilRaw string) (time.Time, time.Time, error) {
	var since, until time.Time
	if strings.TrimSpace(sinceRaw) != "" {
		value, ok := picooc.ParseTime(sinceRaw)
		if !ok {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid since")
		}
		since = value
	}
	if strings.TrimSpace(untilRaw) != "" {
		value, ok := parseEndTime(untilRaw, false)
		if !ok {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid until")
		}
		until = value
	}
	return since, until, nil
}

func parseCompareTime(raw string) (time.Time, bool) {
	return parseEndTime(raw, true)
}

func parseEndTime(raw string, forceDateEnd bool) (time.Time, bool) {
	value, ok := picooc.ParseTime(raw)
	if !ok {
		return time.Time{}, false
	}
	trimmed := strings.TrimSpace(raw)
	if forceDateEnd || len(trimmed) == len("2006-01-02") {
		if _, err := time.Parse("2006-01-02", trimmed); err == nil {
			value = value.Add(24*time.Hour - time.Nanosecond)
		}
	}
	return value, true
}

func snapshotError(err error) (*mcp.CallToolResult, any, error) {
	message := err.Error()
	code := "sync_failed"
	if strings.Contains(message, "not configured") {
		code = "profile_missing"
	}
	return api.ErrorResult(code, message, "Call check_auth_status, then setup_credentials if needed. If login repeatedly fails, wait before retrying to avoid a lock.")
}
