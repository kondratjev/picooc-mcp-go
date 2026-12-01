package tools

import (
	"math"
	"testing"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
)

func TestSummary(t *testing.T) {
	session := toolSession(t)
	now := time.Now().UTC()

	t.Run("default active role", func(t *testing.T) {
		out := callJSON(t, session, "get_body_composition_summary", map[string]any{})
		if out["suid"] != "r1" {
			t.Fatalf("suid = %v", out["suid"])
		}
		latest, _ := out["latest"].(map[string]any)
		if latest["weight_kg"] != float64(70) {
			t.Fatalf("latest = %+v", latest)
		}
		stats, _ := out["stats"].(map[string]any)
		weight, _ := stats["weight_kg"].(map[string]any)
		if weight["count"] != float64(4) || weight["min"] != float64(70) || weight["max"] != float64(76) || weight["avg"] != float64(73) {
			t.Fatalf("weight stats = %+v", weight)
		}
		bmi, _ := stats["bmi"].(map[string]any)
		if bmi["count"] != float64(4) || bmi["avg"] != 22.875 {
			t.Fatalf("bmi stats = %+v", bmi)
		}
	})

	t.Run("window narrows stats", func(t *testing.T) {
		out := callJSON(t, session, "get_body_composition_summary", map[string]any{
			"since": now.AddDate(0, 0, -12).Format(time.RFC3339),
		})
		stats, _ := out["stats"].(map[string]any)
		weight, _ := stats["weight_kg"].(map[string]any)
		if weight["count"] != float64(2) || weight["avg"] != float64(71) {
			t.Fatalf("weight stats = %+v", weight)
		}
	})

	t.Run("selected role", func(t *testing.T) {
		out := callJSON(t, session, "get_body_composition_summary", map[string]any{"suid": "Partner"})
		if out["suid"] != "r2" {
			t.Fatalf("suid = %v", out["suid"])
		}
		latest, _ := out["latest"].(map[string]any)
		if latest["weight_kg"] != float64(60) {
			t.Fatalf("latest = %+v", latest)
		}
	})

	t.Run("invalid time", func(t *testing.T) {
		code, _ := callError(t, session, "get_body_composition_summary", map[string]any{"until": "bad"})
		if code != "invalid_time" {
			t.Fatalf("code = %q", code)
		}
	})

	t.Run("unknown role", func(t *testing.T) {
		code, _ := callError(t, session, "get_body_composition_summary", map[string]any{"suid": "nobody"})
		if code != "unknown_role" {
			t.Fatalf("code = %q", code)
		}
	})
}

func TestTrend(t *testing.T) {
	session := toolSession(t)
	now := time.Now().UTC()

	t.Run("default metric", func(t *testing.T) {
		out := callJSON(t, session, "get_trend", map[string]any{})
		if out["metric"] != "weight_kg" || out["count"] != float64(4) {
			t.Fatalf("trend = %+v", out)
		}
		if out["first"] != float64(76) || out["last"] != float64(70) || out["change"] != float64(-6) {
			t.Fatalf("trend values = %+v", out)
		}
		slope, ok := out["slope_per_week"].(float64)
		if !ok || slope >= 0 {
			t.Fatalf("slope = %v", out["slope_per_week"])
		}
		points, _ := out["points"].([]any)
		if len(points) < 3 {
			t.Fatalf("points = %+v", points)
		}
	})

	t.Run("bmi metric", func(t *testing.T) {
		out := callJSON(t, session, "get_trend", map[string]any{"metric": "bmi"})
		if out["metric"] != "bmi" || out["count"] != float64(4) || out["first"] != float64(24) || out["last"] != float64(22) {
			t.Fatalf("bmi trend = %+v", out)
		}
	})

	t.Run("empty window", func(t *testing.T) {
		out := callJSON(t, session, "get_trend", map[string]any{"since": now.AddDate(0, 0, 1).Format(time.RFC3339)})
		if out["count"] != float64(0) {
			t.Fatalf("count = %v", out["count"])
		}
		if points, ok := out["points"].([]any); !ok || len(points) != 0 {
			t.Fatalf("points = %#v", out["points"])
		}
		if _, ok := out["first"]; ok {
			t.Fatalf("empty trend has first: %+v", out)
		}
	})

	t.Run("unknown metric", func(t *testing.T) {
		code, _ := callError(t, session, "get_trend", map[string]any{"metric": "subcutaneous_fat_pct"})
		if code != "invalid_metric" {
			t.Fatalf("code = %q", code)
		}
	})

	t.Run("invalid time", func(t *testing.T) {
		code, _ := callError(t, session, "get_trend", map[string]any{"since": "bad"})
		if code != "invalid_time" {
			t.Fatalf("code = %q", code)
		}
	})
}

func TestCompare(t *testing.T) {
	session := toolSession(t)
	now := time.Now().UTC()

	checkDelta := func(t *testing.T, out map[string]any) {
		t.Helper()
		delta, _ := out["delta"].(map[string]any)
		if delta["weight_kg"] != float64(-4) || delta["bmi"] != float64(-1) || delta["body_fat_pct"] != float64(-2) {
			t.Fatalf("delta = %+v", delta)
		}
		if _, ok := delta["body_water_pct"]; ok {
			t.Fatalf("delta includes metric missing on one side: %+v", delta)
		}
	}

	t.Run("rfc3339", func(t *testing.T) {
		out := callJSON(t, session, "compare_measurements", map[string]any{
			"from": now.AddDate(0, 0, -15).Format(time.RFC3339),
			"to":   now.Format(time.RFC3339),
		})
		before, _ := out["from"].(map[string]any)
		after, _ := out["to"].(map[string]any)
		if before["weight_kg"] != float64(74) || after["weight_kg"] != float64(70) {
			t.Fatalf("from/to = %+v / %+v", before, after)
		}
		checkDelta(t, out)
	})

	t.Run("date only means end of day", func(t *testing.T) {
		out := callJSON(t, session, "compare_measurements", map[string]any{
			"from": now.AddDate(0, 0, -15).Format("2006-01-02"),
			"to":   now.Format("2006-01-02"),
		})
		before, _ := out["from"].(map[string]any)
		if before["weight_kg"] != float64(74) {
			t.Fatalf("before = %+v", before)
		}
		checkDelta(t, out)
	})

	t.Run("same measurement", func(t *testing.T) {
		out := callJSON(t, session, "compare_measurements", map[string]any{
			"from": now.Format(time.RFC3339),
			"to":   now.Format(time.RFC3339),
		})
		delta, _ := out["delta"].(map[string]any)
		if delta["weight_kg"] != float64(0) {
			t.Fatalf("delta = %+v", delta)
		}
	})

	t.Run("selected role", func(t *testing.T) {
		out := callJSON(t, session, "compare_measurements", map[string]any{
			"suid": "Partner",
			"from": now.AddDate(0, 0, -14).Format(time.RFC3339),
			"to":   now.Format(time.RFC3339),
		})
		after, _ := out["to"].(map[string]any)
		if after["weight_kg"] != float64(60) {
			t.Fatalf("after = %+v", after)
		}
	})

	for _, tt := range []struct {
		name string
		args map[string]any
		code string
	}{
		{name: "invalid from", args: map[string]any{"from": "bad", "to": now.Format(time.RFC3339)}, code: "invalid_time"},
		{name: "invalid to", args: map[string]any{"from": now.Format(time.RFC3339), "to": "bad"}, code: "invalid_time"},
		{name: "no measurement before", args: map[string]any{"from": now.AddDate(0, 0, -40).Format(time.RFC3339), "to": now.Format(time.RFC3339)}, code: "no_measurement"},
		{name: "unknown role", args: map[string]any{"suid": "nobody", "from": now.Format(time.RFC3339), "to": now.Format(time.RFC3339)}, code: "unknown_role"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, _ := callError(t, session, "compare_measurements", tt.args)
			if code != tt.code {
				t.Fatalf("code = %q, want %q", code, tt.code)
			}
		})
	}
}

func TestFamilyOverview(t *testing.T) {
	session := toolSession(t)
	now := time.Now().UTC()

	profilesBySUID := func(t *testing.T, out map[string]any) map[string]map[string]any {
		t.Helper()
		profiles, _ := out["profiles"].([]any)
		bySUID := make(map[string]map[string]any, len(profiles))
		for _, item := range profiles {
			profile, _ := item.(map[string]any)
			id, _ := profile["suid"].(string)
			bySUID[id] = profile
		}
		return bySUID
	}

	t.Run("default window", func(t *testing.T) {
		out := callJSON(t, session, "get_family_overview", map[string]any{})
		if out["count"] != float64(2) {
			t.Fatalf("count = %v", out["count"])
		}
		profiles := profilesBySUID(t, out)
		first, _ := profiles["r1"]["first"].(map[string]any)
		latest, _ := profiles["r1"]["latest"].(map[string]any)
		if profiles["r1"]["count"] != float64(4) || first["weight_kg"] != float64(76) || latest["weight_kg"] != float64(70) || profiles["r1"]["change_kg"] != float64(-6) || profiles["r1"]["active"] != true {
			t.Fatalf("r1 = %+v", profiles["r1"])
		}
		if profiles["r2"]["count"] != float64(1) || profiles["r2"]["change_kg"] != float64(0) || profiles["r2"]["active"] != false {
			t.Fatalf("r2 = %+v", profiles["r2"])
		}
	})

	t.Run("window excludes role", func(t *testing.T) {
		out := callJSON(t, session, "get_family_overview", map[string]any{
			"since": now.AddDate(0, 0, -12).Format(time.RFC3339),
		})
		profiles := profilesBySUID(t, out)
		if profiles["r1"]["count"] != float64(2) || profiles["r1"]["change_kg"] != float64(-2) {
			t.Fatalf("r1 = %+v", profiles["r1"])
		}
		if profiles["r2"]["count"] != float64(0) {
			t.Fatalf("r2 = %+v", profiles["r2"])
		}
		for _, key := range []string{"first", "latest", "change_kg"} {
			if _, ok := profiles["r2"][key]; ok {
				t.Fatalf("empty role has %q: %+v", key, profiles["r2"])
			}
		}
	})

	t.Run("invalid time", func(t *testing.T) {
		code, _ := callError(t, session, "get_family_overview", map[string]any{"since": "bad"})
		if code != "invalid_time" {
			t.Fatalf("code = %q", code)
		}
	})
}

func TestComparisonDelta(t *testing.T) {
	tests := []struct {
		name string
		from picooc.Measurement
		to   picooc.Measurement
		want map[string]float64
	}{
		{
			name: "all shared metrics",
			from: picooc.Measurement{WeightKg: 70, BMI: 22, BodyFatPct: 20, BodyWaterPct: 55, MusclePct: 40, BoneMassKg: 3},
			to:   picooc.Measurement{WeightKg: 72, BMI: 23, BodyFatPct: 21, BodyWaterPct: 54, MusclePct: 41, BoneMassKg: 3.1},
			want: map[string]float64{"weight_kg": 2, "bmi": 1, "body_fat_pct": 1, "body_water_pct": -1, "muscle_pct": 1, "bone_mass_kg": 0.1},
		},
		{name: "missing side omitted", from: picooc.Measurement{WeightKg: 70}, to: picooc.Measurement{WeightKg: 70, BMI: 22}, want: map[string]float64{"weight_kg": 0}},
		{name: "zero values omitted", from: picooc.Measurement{WeightKg: 0}, to: picooc.Measurement{WeightKg: 70}, want: map[string]float64{}},
		{name: "negative values omitted", from: picooc.Measurement{WeightKg: -1}, to: picooc.Measurement{WeightKg: 70}, want: map[string]float64{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := comparisonDelta(tt.from, tt.to)
			if len(got) != len(tt.want) {
				t.Fatalf("delta = %v, want %v", got, tt.want)
			}
			for key, want := range tt.want {
				if got[key] == nil || math.Abs(*got[key]-want) > 1e-9 {
					t.Fatalf("delta[%q] = %v, want %v", key, got[key], want)
				}
			}
		})
	}
}

func TestValidMetric(t *testing.T) {
	for _, metric := range []string{"weight_kg", "bmi", "body_fat_pct", "body_water_pct", "muscle_pct", "muscle_mass_kg", "skeletal_muscle_kg", "bone_mass_kg", "visceral_fat", "bmr", "body_age"} {
		if !validMetric(metric) {
			t.Errorf("validMetric(%q) = false", metric)
		}
	}
	for _, metric := range []string{"", "Weight_kg", "subcutaneous_fat_pct", "impedance", "unknown"} {
		if validMetric(metric) {
			t.Errorf("validMetric(%q) = true", metric)
		}
	}
}
