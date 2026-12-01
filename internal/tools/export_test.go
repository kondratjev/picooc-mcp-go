package tools

import (
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
)

func TestExportMeasurements(t *testing.T) {
	session := toolSession(t)
	now := time.Now().UTC()

	t.Run("csv default", func(t *testing.T) {
		out := callJSON(t, session, "export_data", map[string]any{"dataset": "Measurements"})
		if out["dataset"] != "measurements" || out["format"] != "csv" || out["count"] != float64(4) || out["total"] != float64(4) {
			t.Fatalf("export = %+v", out)
		}
		content, _ := out["content"].(string)
		records, err := csv.NewReader(strings.NewReader(content)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if len(records) != 5 || strings.Join(records[0], ",") != "suid,role_name,measured_at,weight_kg,bmi,body_fat_pct,body_water_pct,bone_mass_kg,muscle_pct,muscle_mass_kg,skeletal_muscle_kg,visceral_fat,subcutaneous_fat_pct,bmr,body_age,impedance,mac" {
			t.Fatalf("csv header/rows = %+v", records)
		}
	})

	t.Run("json", func(t *testing.T) {
		out := callJSON(t, session, "export_data", map[string]any{"dataset": "measurements", "format": "JSON"})
		content, _ := out["content"].(string)
		var rows []map[string]any
		if err := json.Unmarshal([]byte(content), &rows); err != nil {
			t.Fatalf("content %q: %v", content, err)
		}
		if len(rows) != 4 || rows[0]["weight_kg"] != float64(70) {
			t.Fatalf("rows = %+v", rows)
		}
		if strings.Contains(content, "hunter2") || strings.Contains(content, "tok-secret") {
			t.Fatalf("secret leaked: %s", content)
		}
	})

	t.Run("limit and total", func(t *testing.T) {
		out := callJSON(t, session, "export_data", map[string]any{"dataset": "measurements", "limit": 1})
		if out["count"] != float64(1) || out["total"] != float64(4) {
			t.Fatalf("count/total = %v/%v", out["count"], out["total"])
		}
		records, err := csv.NewReader(strings.NewReader(out["content"].(string))).ReadAll()
		if err != nil || len(records) != 2 {
			t.Fatalf("records = %d, err = %v", len(records), err)
		}
	})

	t.Run("window", func(t *testing.T) {
		out := callJSON(t, session, "export_data", map[string]any{
			"dataset": "measurements",
			"since":   now.AddDate(0, 0, -12).Format(time.RFC3339),
		})
		if out["total"] != float64(2) || out["count"] != float64(2) {
			t.Fatalf("window export = %+v", out)
		}
	})

	t.Run("selected role", func(t *testing.T) {
		out := callJSON(t, session, "export_data", map[string]any{"dataset": "measurements", "suid": "Partner"})
		if out["suid"] != "r2" || out["total"] != float64(1) {
			t.Fatalf("role export = %+v", out)
		}
		if !strings.Contains(out["content"].(string), "Partner") || !strings.Contains(out["content"].(string), ",60,") {
			t.Fatalf("content = %s", out["content"])
		}
	})
}

func TestExportPressure(t *testing.T) {
	session := toolSession(t)

	t.Run("csv", func(t *testing.T) {
		out := callJSON(t, session, "export_data", map[string]any{"dataset": "pressure"})
		content, _ := out["content"].(string)
		records, err := csv.NewReader(strings.NewReader(content)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if len(records) != 3 || strings.Join(records[0], ",") != "suid,role_name,measured_at,systolic,diastolic,pulse" {
			t.Fatalf("records = %+v", records)
		}
	})

	t.Run("json", func(t *testing.T) {
		out := callJSON(t, session, "export_data", map[string]any{"dataset": "pressure", "format": "json"})
		var rows []map[string]any
		if err := json.Unmarshal([]byte(out["content"].(string)), &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 || rows[0]["systolic"] != float64(120) {
			t.Fatalf("rows = %+v", rows)
		}
	})

	t.Run("limit", func(t *testing.T) {
		out := callJSON(t, session, "export_data", map[string]any{"dataset": "pressure", "limit": 1})
		if out["count"] != float64(1) || out["total"] != float64(2) {
			t.Fatalf("count/total = %v/%v", out["count"], out["total"])
		}
	})
}

func TestExportValidation(t *testing.T) {
	session := toolSession(t)
	now := time.Now().UTC()
	for _, tt := range []struct {
		name string
		args map[string]any
		code string
	}{
		{name: "blank dataset", args: map[string]any{"dataset": " "}, code: "invalid_dataset"},
		{name: "unknown dataset", args: map[string]any{"dataset": "girth"}, code: "invalid_dataset"},
		{name: "unknown format", args: map[string]any{"dataset": "measurements", "format": "xml"}, code: "invalid_format"},
		{name: "invalid since", args: map[string]any{"dataset": "measurements", "since": "bad"}, code: "invalid_time"},
		{name: "invalid until", args: map[string]any{"dataset": "measurements", "until": "bad"}, code: "invalid_time"},
		{name: "unknown role", args: map[string]any{"dataset": "measurements", "suid": "nobody"}, code: "unknown_role"},
		{name: "unknown role pressure", args: map[string]any{"dataset": "pressure", "suid": "nobody"}, code: "unknown_role"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, _ := callError(t, session, "export_data", tt.args)
			if code != tt.code {
				t.Fatalf("code = %q, want %q", code, tt.code)
			}
		})
	}

	t.Run("default limit", func(t *testing.T) {
		out := callJSON(t, session, "export_data", map[string]any{"dataset": "measurements", "limit": -1, "until": now.Format(time.RFC3339)})
		if out["count"] != float64(4) || out["total"] != float64(4) {
			t.Fatalf("export = %+v", out)
		}
	})
}

func TestMeasurementCSV(t *testing.T) {
	measuredAt := time.Date(2025, time.August, 4, 12, 30, 0, 0, time.UTC)
	rows := []picooc.Measurement{{
		RoleID: "r1", RoleName: "A, B", MeasuredAt: measuredAt, WeightKg: 70.5, MAC: `x"y`,
	}}
	content, err := measurementCSV(rows)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(content)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || len(records[0]) != 17 || len(records[1]) != 17 {
		t.Fatalf("records = %+v", records)
	}
	record := records[1]
	if record[0] != "r1" || record[1] != "A, B" || record[2] != measuredAt.Format(time.RFC3339) || record[3] != "70.5" || record[4] != "" || record[16] != `x"y` {
		t.Fatalf("record = %+v", record)
	}

	empty, err := measurementCSV(nil)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(empty, "\n"); lines != 1 {
		t.Fatalf("header-only csv has %d lines: %q", lines, empty)
	}
}

func TestPressureCSV(t *testing.T) {
	measuredAt := time.Date(2025, time.August, 4, 12, 30, 0, 0, time.UTC)
	rows := []picooc.Pressure{
		{RoleID: "r1", RoleName: "Main", MeasuredAt: measuredAt, Systolic: 120, Diastolic: 80, Pulse: 60},
		{RoleID: "r2", RoleName: "Partner", MeasuredAt: measuredAt, Systolic: 110, Diastolic: 70},
	}
	content, err := pressureCSV(rows)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(content)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("records = %+v", records)
	}
	if strings.Join(records[1], ",") != "r1,Main,"+measuredAt.Format(time.RFC3339)+",120,80,60" {
		t.Fatalf("record = %+v", records[1])
	}
	if records[2][5] != "" {
		t.Fatalf("zero pulse = %q", records[2][5])
	}
}
