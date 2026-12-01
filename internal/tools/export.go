package tools

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/api"
	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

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
