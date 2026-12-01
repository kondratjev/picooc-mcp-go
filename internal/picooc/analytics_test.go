package picooc

import (
	"math"
	"testing"
	"time"
)

func at(year int, month time.Month, day, hour int) time.Time {
	return time.Date(year, month, day, hour, 0, 0, 0, time.UTC)
}

func measurement(roleID string, measuredAt time.Time, weight float64) Measurement {
	return Measurement{RoleID: roleID, MeasuredAt: measuredAt, WeightKg: weight}
}

func TestMetric(t *testing.T) {
	full := Measurement{
		WeightKg:         70,
		BMI:              22.5,
		BodyFatPct:       20,
		BodyWaterPct:     55,
		BoneMassKg:       3,
		MusclePct:        40,
		MuscleMassKg:     28,
		SkeletalMuscleKg: 30,
		VisceralFat:      5,
		SubcutaneousPct:  18,
		BMR:              1500,
		BodyAge:          30,
		Impedance:        500,
	}
	tests := []struct {
		name      string
		m         Measurement
		metric    string
		wantValue float64
		wantOK    bool
	}{
		{name: "weight", m: full, metric: "weight_kg", wantValue: 70, wantOK: true},
		{name: "bmi", m: full, metric: "bmi", wantValue: 22.5, wantOK: true},
		{name: "body fat", m: full, metric: "body_fat_pct", wantValue: 20, wantOK: true},
		{name: "body water", m: full, metric: "body_water_pct", wantValue: 55, wantOK: true},
		{name: "bone mass", m: full, metric: "bone_mass_kg", wantValue: 3, wantOK: true},
		{name: "muscle percent", m: full, metric: "muscle_pct", wantValue: 40, wantOK: true},
		{name: "muscle mass", m: full, metric: "muscle_mass_kg", wantValue: 28, wantOK: true},
		{name: "skeletal muscle", m: full, metric: "skeletal_muscle_kg", wantValue: 30, wantOK: true},
		{name: "visceral fat", m: full, metric: "visceral_fat", wantValue: 5, wantOK: true},
		{name: "subcutaneous fat", m: full, metric: "subcutaneous_fat_pct", wantValue: 18, wantOK: true},
		{name: "bmr", m: full, metric: "bmr", wantValue: 1500, wantOK: true},
		{name: "body age", m: full, metric: "body_age", wantValue: 30, wantOK: true},
		{name: "impedance", m: full, metric: "impedance", wantValue: 500, wantOK: true},
		{name: "zero value is missing", m: Measurement{}, metric: "weight_kg", wantValue: 0, wantOK: false},
		{name: "negative value is missing", m: Measurement{WeightKg: -1}, metric: "weight_kg", wantValue: -1, wantOK: false},
		{name: "unknown metric", m: full, metric: "fat_mass_kg", wantValue: 0, wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value, ok := Metric(tt.m, tt.metric)
			if value != tt.wantValue || ok != tt.wantOK {
				t.Fatalf("Metric(%q) = (%v, %v), want (%v, %v)", tt.metric, value, ok, tt.wantValue, tt.wantOK)
			}
		})
	}
}

func TestFilter(t *testing.T) {
	since := at(2025, time.August, 10, 0)
	until := at(2025, time.August, 20, 0)
	rows := []Measurement{
		measurement("r1", at(2025, time.August, 9, 23), 60),
		measurement("r2", at(2025, time.August, 15, 0), 61),
		measurement("r1", at(2025, time.August, 10, 0), 62),
		measurement("r1", at(2025, time.August, 21, 0), 63),
	}
	tests := []struct {
		name   string
		roleID string
		since  time.Time
		until  time.Time
		want   int
	}{
		{name: "no filters keeps every row", want: 4},
		{name: "role filter", roleID: "r1", want: 3},
		{name: "window is inclusive", since: since, until: until, want: 2},
		{name: "since only", since: since, want: 3},
		{name: "until only", until: until, want: 3},
		{name: "role and window", roleID: "r1", since: since, until: until, want: 1},
		{name: "empty window keeps nothing", since: until.Add(time.Hour), until: since, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Filter(rows, tt.roleID, tt.since, tt.until)
			if len(got) != tt.want {
				t.Fatalf("len(Filter) = %d, want %d: %+v", len(got), tt.want, got)
			}
		})
	}
}

func TestLatest(t *testing.T) {
	rows := []Measurement{
		measurement("r1", at(2025, time.August, 1, 0), 60),
		measurement("r2", at(2025, time.August, 3, 0), 61),
		measurement("r1", at(2025, time.August, 2, 0), 62),
	}
	tests := []struct {
		name   string
		roleID string
		since  time.Time
		until  time.Time
		want   float64
	}{
		{name: "latest across roles", want: 61},
		{name: "latest for role", roleID: "r1", want: 62},
		{name: "latest inside window", roleID: "r1", until: at(2025, time.August, 1, 0), want: 60},
		{name: "no row in window", roleID: "r1", since: at(2025, time.August, 5, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Latest(rows, tt.roleID, tt.since, tt.until)
			if tt.want == 0 {
				if got != nil {
					t.Fatalf("Latest = %+v, want nil", got)
				}
				return
			}
			if got == nil || got.WeightKg != tt.want {
				t.Fatalf("Latest = %+v, want weight %v", got, tt.want)
			}
		})
	}
}

func TestBuildTrendWeeklyBucketsAndSlope(t *testing.T) {
	// Monday 2025-08-04. The first two rows share one week.
	rows := []Measurement{
		measurement("r1", at(2025, time.August, 4, 10), 70),
		measurement("r1", at(2025, time.August, 6, 10), 72),
		measurement("r1", at(2025, time.August, 11, 10), 74),
		measurement("r2", at(2025, time.August, 11, 11), 99),
		{RoleID: "r1", MeasuredAt: at(2025, time.August, 12, 10)}, // zero weight is skipped
	}
	trend := BuildTrend(rows, "r1", "weight_kg", time.Time{}, time.Time{})
	if trend.Metric != "weight_kg" {
		t.Fatalf("metric = %q", trend.Metric)
	}
	if trend.Count != 3 {
		t.Fatalf("count = %d, want 3", trend.Count)
	}
	if len(trend.Points) != 2 {
		t.Fatalf("points = %+v, want 2 weekly buckets", trend.Points)
	}
	first, second := trend.Points[0], trend.Points[1]
	if !first.Start.Equal(at(2025, time.August, 4, 0)) || first.Count != 2 || first.Value != 72 {
		t.Fatalf("first bucket = %+v", first)
	}
	if !second.Start.Equal(at(2025, time.August, 11, 0)) || second.Count != 1 || second.Value != 74 {
		t.Fatalf("second bucket = %+v", second)
	}
	if trend.First == nil || *trend.First != 70 || trend.Last == nil || *trend.Last != 74 {
		t.Fatalf("first/last = %v/%v", trend.First, trend.Last)
	}
	if trend.Change == nil || *trend.Change != 4 {
		t.Fatalf("change = %v, want 4", trend.Change)
	}
	if trend.Min == nil || *trend.Min != 70 || trend.Max == nil || *trend.Max != 74 {
		t.Fatalf("min/max = %v/%v", trend.Min, trend.Max)
	}
	if trend.Avg == nil || *trend.Avg != 72 {
		t.Fatalf("avg = %v, want 72", trend.Avg)
	}
	if trend.SlopePerWeek == nil {
		t.Fatal("slope is nil")
	}
	// Least squares over (0d,70), (2d,72), (7d,74): 14/26 kg/day.
	const wantSlope = 14.0 / 26.0 * 7
	if diff := math.Abs(*trend.SlopePerWeek - wantSlope); diff > 1e-4 {
		t.Fatalf("slope = %v, want %v (diff %v)", *trend.SlopePerWeek, wantSlope, diff)
	}
}

func TestBuildTrendEmptyAndSingleRow(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		trend := BuildTrend(nil, "", "weight_kg", time.Time{}, time.Time{})
		if trend.Count != 0 || trend.Points == nil || len(trend.Points) != 0 {
			t.Fatalf("trend = %+v", trend)
		}
		if trend.First != nil || trend.Last != nil || trend.Change != nil || trend.SlopePerWeek != nil {
			t.Fatalf("empty trend has statistics: %+v", trend)
		}
	})
	t.Run("one row", func(t *testing.T) {
		trend := BuildTrend([]Measurement{measurement("r1", at(2025, time.August, 4, 10), 70)}, "r1", "weight_kg", time.Time{}, time.Time{})
		if trend.Count != 1 || len(trend.Points) != 1 {
			t.Fatalf("trend = %+v", trend)
		}
		if trend.Change == nil || *trend.Change != 0 {
			t.Fatalf("change = %v, want 0", trend.Change)
		}
		if trend.SlopePerWeek != nil {
			t.Fatalf("slope = %v, want nil", *trend.SlopePerWeek)
		}
	})
	t.Run("metric absent from window", func(t *testing.T) {
		rows := []Measurement{{RoleID: "r1", MeasuredAt: at(2025, time.August, 4, 10)}}
		trend := BuildTrend(rows, "r1", "bmi", time.Time{}, time.Time{})
		if trend.Count != 0 || len(trend.Points) != 0 {
			t.Fatalf("trend = %+v", trend)
		}
	})
}

func TestBuildTrendOutOfOrderRowsAndWindow(t *testing.T) {
	rows := []Measurement{
		measurement("r1", at(2025, time.August, 20, 10), 68),
		measurement("r1", at(2025, time.August, 5, 10), 72),
		measurement("r1", at(2025, time.August, 12, 10), 70),
	}
	trend := BuildTrend(rows, "r1", "weight_kg", at(2025, time.August, 10, 0), at(2025, time.August, 15, 0))
	if trend.Count != 1 || len(trend.Points) != 1 {
		t.Fatalf("count = %d points = %+v", trend.Count, trend.Points)
	}
	if trend.First == nil || *trend.First != 70 || trend.Change == nil || *trend.Change != 0 {
		t.Fatalf("trend = %+v", trend)
	}
}

func TestLeastSquares(t *testing.T) {
	tests := []struct {
		name string
		xs   []float64
		ys   []float64
		want float64
	}{
		{name: "flat line", xs: []float64{0, 604800, 1209600}, ys: []float64{70, 70, 70}, want: 0},
		{name: "one kg per week", xs: []float64{0, 604800, 1209600}, ys: []float64{70, 71, 72}, want: 1},
		{name: "duplicate x has zero denominator", xs: []float64{100, 100}, ys: []float64{1, 2}, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := leastSquares(tt.xs, tt.ys); got != tt.want {
				t.Fatalf("leastSquares = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompare(t *testing.T) {
	rows := []Measurement{
		measurement("r1", at(2025, time.January, 1, 9), 80),
		measurement("r1", at(2025, time.January, 5, 9), 78),
		measurement("r1", at(2025, time.January, 10, 9), 76),
		measurement("r2", at(2025, time.January, 10, 10), 60),
	}
	t.Run("latest at or before each time", func(t *testing.T) {
		before, after, err := Compare(rows, "r1", at(2025, time.January, 5, 9), at(2025, time.January, 10, 9))
		if err != nil {
			t.Fatal(err)
		}
		if before.WeightKg != 78 || after.WeightKg != 76 {
			t.Fatalf("compare = %v -> %v, want 78 -> 76", before.WeightKg, after.WeightKg)
		}
	})
	t.Run("same measurement on both sides", func(t *testing.T) {
		before, after, err := Compare(rows, "r1", at(2025, time.January, 6, 0), at(2025, time.January, 9, 0))
		if err != nil {
			t.Fatal(err)
		}
		if before.WeightKg != 78 || after.WeightKg != 78 {
			t.Fatalf("compare = %v -> %v", before.WeightKg, after.WeightKg)
		}
	})
	t.Run("missing before", func(t *testing.T) {
		if _, _, err := Compare(rows, "r1", at(2024, time.December, 1, 0), at(2025, time.January, 5, 0)); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("missing after", func(t *testing.T) {
		if _, _, err := Compare(rows, "r1", at(2025, time.January, 1, 0), at(2024, time.December, 1, 0)); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("role filter", func(t *testing.T) {
		if _, _, err := Compare(rows, "r3", at(2025, time.January, 1, 0), at(2025, time.January, 10, 0)); err == nil {
			t.Fatal("expected error for unknown role")
		}
	})
}

func TestLatestAtOrBefore(t *testing.T) {
	if got := latestAtOrBefore(nil); got != nil {
		t.Fatalf("latestAtOrBefore(nil) = %+v", got)
	}
	rows := []Measurement{
		measurement("r1", at(2025, time.January, 5, 0), 78),
		measurement("r1", at(2025, time.January, 1, 0), 80),
	}
	if got := latestAtOrBefore(rows); got == nil || got.WeightKg != 78 {
		t.Fatalf("latestAtOrBefore = %+v, want 78", got)
	}
}

func TestBuildStats(t *testing.T) {
	rows := []Measurement{
		measurement("r1", at(2025, time.August, 1, 0), 70),
		measurement("r1", at(2025, time.August, 2, 0), 74),
		measurement("r1", at(2025, time.August, 3, 0), 72),
		measurement("r2", at(2025, time.August, 3, 0), 99),
		{RoleID: "r1", MeasuredAt: at(2025, time.August, 4, 0)}, // zero weight is skipped
	}
	tests := []struct {
		name      string
		roleID    string
		since     time.Time
		until     time.Time
		wantCount int
		wantMin   float64
		wantMax   float64
		wantAvg   float64
	}{
		{name: "role stats", roleID: "r1", wantCount: 3, wantMin: 70, wantMax: 74, wantAvg: 72},
		{name: "window stats", roleID: "r1", since: at(2025, time.August, 2, 0), wantCount: 2, wantMin: 72, wantMax: 74, wantAvg: 73},
		{name: "empty window", roleID: "r1", since: at(2025, time.September, 1, 0), wantCount: 0},
		{name: "unknown metric", roleID: "r1", wantCount: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			metric := "weight_kg"
			if tt.name == "unknown metric" {
				metric = "nope"
			}
			stats := BuildStats(rows, tt.roleID, metric, tt.since, tt.until)
			if stats.Count != tt.wantCount {
				t.Fatalf("count = %d, want %d", stats.Count, tt.wantCount)
			}
			if tt.wantCount == 0 {
				if stats.Min != nil || stats.Max != nil || stats.Avg != nil {
					t.Fatalf("empty stats = %+v", stats)
				}
				return
			}
			if stats.Min == nil || *stats.Min != tt.wantMin || stats.Max == nil || *stats.Max != tt.wantMax {
				t.Fatalf("min/max = %v/%v, want %v/%v", stats.Min, stats.Max, tt.wantMin, tt.wantMax)
			}
			if stats.Avg == nil || *stats.Avg != tt.wantAvg {
				t.Fatalf("avg = %v, want %v", stats.Avg, tt.wantAvg)
			}
		})
	}
}
