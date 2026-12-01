package picooc

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestGirthPartName(t *testing.T) {
	want := []string{
		"", "shoulder_width", "upper_bust", "lower_bust", "upper_arm_left", "upper_arm_right",
		"waist", "hip_girth", "hip", "thigh_left", "thigh_right", "calf_left", "calf_right",
	}
	for typ := 1; typ <= 12; typ++ {
		if got := GirthPartName(typ); got != want[typ] {
			t.Errorf("GirthPartName(%d) = %q, want %q", typ, got, want[typ])
		}
	}
	if got := GirthPartName(13); got != "unknown_13" {
		t.Fatalf("GirthPartName(13) = %q", got)
	}
}

func TestGirthTypeFromPart(t *testing.T) {
	for typ := 1; typ <= 12; typ++ {
		part := GirthPartName(typ)
		if got := girthTypeFromPart(part); got != typ {
			t.Errorf("girthTypeFromPart(%q) = %d, want %d", part, got, typ)
		}
	}
	for _, part := range []string{"", "neck", "unknown_13"} {
		if got := girthTypeFromPart(part); got != 0 {
			t.Errorf("girthTypeFromPart(%q) = %d, want 0", part, got)
		}
	}
}

func TestResponseRows(t *testing.T) {
	list := []any{map[string]any{"a": 1}}
	tests := []struct {
		name  string
		value any
		want  int
	}{
		{name: "array", value: list, want: 1},
		{name: "records", value: map[string]any{"records": list}, want: 1},
		{name: "list", value: map[string]any{"list": list}, want: 1},
		{name: "items", value: map[string]any{"items": list}, want: 1},
		{name: "data", value: map[string]any{"data": list}, want: 1},
		{name: "object without rows", value: map[string]any{"total": 1}, want: 0},
		{name: "nil", value: nil, want: 0},
		{name: "scalar", value: "row", want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := responseRows(tt.value); len(got) != tt.want {
				t.Fatalf("responseRows = %+v, want %d rows", got, tt.want)
			}
		})
	}
}

func TestParseGirth(t *testing.T) {
	measured := time.Date(2025, time.August, 24, 1, 46, 40, 0, time.UTC)
	tests := []struct {
		name     string
		row      map[string]any
		part     string
		wantOK   bool
		wantType int
		wantCM   float64
		wantAt   time.Time
	}{
		{
			name:     "explicit type",
			row:      map[string]any{"type": 6, "measure": 80.5, "createTime": measured.Unix()},
			part:     "waist",
			wantOK:   true,
			wantType: 6,
			wantCM:   80.5,
			wantAt:   measured,
		},
		{
			name:     "type derived from part",
			row:      map[string]any{"measure": "82", "create_time": "2025-08-24T01:46:40Z"},
			part:     "hip_girth",
			wantOK:   true,
			wantType: 7,
			wantCM:   82,
			wantAt:   measured,
		},
		{
			name:     "unknown part keeps zero type",
			row:      map[string]any{"value": 70, "time": measured.Unix()},
			part:     "neck",
			wantOK:   true,
			wantType: 0,
			wantCM:   70,
			wantAt:   measured,
		},
		{
			name:     "girth fallback field",
			row:      map[string]any{"type": 9, "girth": 55, "measureTime": measured.Unix()},
			part:     "thigh_left",
			wantOK:   true,
			wantType: 9,
			wantCM:   55,
			wantAt:   measured,
		},
		{name: "deleted", row: map[string]any{"type": 6, "measure": 80, "createTime": measured.Unix(), "is_del": 1}, part: "waist"},
		{name: "abnormal", row: map[string]any{"type": 6, "measure": 80, "createTime": measured.Unix(), "abnormal_flag": 1}, part: "waist"},
		{name: "missing time", row: map[string]any{"type": 6, "measure": 80}, part: "waist"},
		{name: "zero measure", row: map[string]any{"type": 6, "measure": 0, "createTime": measured.Unix()}, part: "waist"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseGirth(tt.row, "r1", tt.part)
			if ok != tt.wantOK {
				t.Fatalf("parseGirth ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if got.RoleID != "r1" || got.Part != tt.part || got.Type != tt.wantType || got.MeasureCM != tt.wantCM || !got.MeasuredAt.Equal(tt.wantAt) {
				t.Fatalf("parseGirth = %+v", got)
			}
			if got.Raw == nil {
				t.Fatal("raw row was not retained")
			}
		})
	}
}

func TestParseMeasurement(t *testing.T) {
	measured := time.Date(2025, time.August, 24, 1, 46, 40, 0, time.UTC)
	row := map[string]any{
		"bodyTime": measured.Unix(), "weight": "70.5", "bmi": "22.1", "body_fat": 20, "water_race": 55,
		"bone_mass": 3, "muscle_race": 40, "muscle_mass": 28, "skeletal_muscle": 30,
		"visceral_fat_level": 5, "subcutaneous_fat": 18, "basic_metabolism": 1500, "body_age": 30,
		"physique_rating": 4, "electric_resistance": 500, "mac": " AA:BB ", "data_sources": 2,
		"body_index_id": "b1",
	}
	got, ok := parseMeasurement(row, "r1", "Main")
	if !ok {
		t.Fatal("valid measurement was rejected")
	}
	if got.RoleID != "r1" || got.RoleName != "Main" || !got.MeasuredAt.Equal(measured) {
		t.Fatalf("identity = %+v", got)
	}
	if got.WeightKg != 70.5 || got.BMI != 22.1 || got.BodyFatPct != 20 || got.BodyWaterPct != 55 || got.BoneMassKg != 3 {
		t.Fatalf("weight metrics = %+v", got)
	}
	if got.MusclePct != 40 || got.MuscleMassKg != 28 || got.SkeletalMuscleKg != 30 || got.VisceralFat != 5 || got.SubcutaneousPct != 18 {
		t.Fatalf("composition metrics = %+v", got)
	}
	if got.BMR != 1500 || got.BodyAge != 30 || got.PhysiqueRating != 4 || got.Impedance != 500 {
		t.Fatalf("derived metrics = %+v", got)
	}
	if got.MAC != "AA:BB" || got.DataSource != 2 || got.BodyIndexID != "b1" || got.Raw == nil {
		t.Fatalf("metadata = %+v", got)
	}

	rejects := []struct {
		name string
		row  map[string]any
	}{
		{name: "deleted", row: map[string]any{"bodyTime": measured.Unix(), "weight": 70, "is_del": 1}},
		{name: "abnormal", row: map[string]any{"bodyTime": measured.Unix(), "weight": 70, "abnormal_flag": 1}},
		{name: "missing time", row: map[string]any{"weight": 70}},
		{name: "zero weight", row: map[string]any{"bodyTime": measured.Unix(), "weight": 0}},
		{name: "negative weight", row: map[string]any{"bodyTime": measured.Unix(), "weight": -1}},
	}
	for _, tt := range rejects {
		t.Run(tt.name, func(t *testing.T) {
			if _, ok := parseMeasurement(tt.row, "r1", "Main"); ok {
				t.Fatalf("parseMeasurement accepted %+v", tt.row)
			}
		})
	}

	t.Run("alternate field names", func(t *testing.T) {
		got, ok := parseMeasurement(map[string]any{"local_time": "2025-08-24 01:46:40", "weight": 70, "bodyFat": 21, "body_water": 54, "boneMass": 2, "musclePercent": 39, "muscleMass": 27, "skeletalMuscle": 29, "visceralFat": 4, "subcutaneousFat": 17, "basalMetabolism": 1400, "metabolicAge": 31, "impedance": 490, "bodyIndexId": "b2"}, "r2", "Partner")
		if !ok || got.BodyFatPct != 21 || got.BodyWaterPct != 54 || got.BoneMassKg != 2 || got.MusclePct != 39 || got.BodyIndexID != "b2" {
			t.Fatalf("parseMeasurement aliases = %+v ok=%v", got, ok)
		}
	})
}

func TestParsePressure(t *testing.T) {
	measured := time.Date(2025, time.August, 24, 1, 46, 40, 0, time.UTC)
	tests := []struct {
		name   string
		row    map[string]any
		wantOK bool
	}{
		{name: "valid", row: map[string]any{"local_time": measured.Unix(), "sbp": 120, "dbp": 80, "pulse": 60}, wantOK: true},
		{name: "alternate names", row: map[string]any{"time": measured.Unix(), "systolic": 120, "diastolic": 80, "heart_rate": 60}, wantOK: true},
		{name: "missing time", row: map[string]any{"sbp": 120, "dbp": 80}},
		{name: "missing systolic", row: map[string]any{"time": measured.Unix(), "dbp": 80}},
		{name: "missing diastolic", row: map[string]any{"time": measured.Unix(), "sbp": 120}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parsePressure(tt.row, "r1", "Main")
			if ok != tt.wantOK {
				t.Fatalf("parsePressure ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && (got.RoleID != "r1" || got.RoleName != "Main" || got.Systolic != 120 || got.Diastolic != 80 || got.Pulse != 60) {
				t.Fatalf("parsePressure = %+v", got)
			}
		})
	}
}

func TestParseTime(t *testing.T) {
	measured := time.Date(2025, time.August, 24, 1, 46, 40, 0, time.UTC)
	location := time.FixedZone("plus2", 2*60*60)
	tests := []struct {
		name   string
		value  any
		wantOK bool
		want   time.Time
	}{
		{name: "time value is normalised to UTC", value: measured.In(location), wantOK: true, want: measured},
		{name: "json number seconds", value: json.Number("1756000000"), wantOK: true, want: measured},
		{name: "float seconds", value: float64(1756000000), wantOK: true, want: measured},
		{name: "int seconds", value: int(1756000000), wantOK: true, want: measured},
		{name: "int64 seconds", value: int64(1756000000), wantOK: true, want: measured},
		{name: "string seconds", value: "1756000000", wantOK: true, want: measured},
		{name: "milliseconds", value: "1756000000000", wantOK: true, want: measured},
		{name: "rfc3339", value: "2025-08-24T01:46:40Z", wantOK: true, want: measured},
		{name: "space separated", value: "2025-08-24 01:46:40", wantOK: true, want: measured},
		{name: "date only", value: "2025-08-24", wantOK: true, want: time.Date(2025, time.August, 24, 0, 0, 0, 0, time.UTC)},
		{name: "empty string", value: "  "},
		{name: "garbage", value: "not-a-time"},
		{name: "zero", value: 0},
		{name: "negative", value: -1},
		{name: "nan", value: math.NaN()},
		{name: "inf", value: math.Inf(1)},
		{name: "nil", value: nil},
		{name: "bool", value: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseTime(tt.value)
			if ok != tt.wantOK {
				t.Fatalf("ParseTime(%v) ok = %v, want %v", tt.value, ok, tt.wantOK)
			}
			if ok && !got.Equal(tt.want) {
				t.Fatalf("ParseTime(%v) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestNumber(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  float64
	}{
		{name: "json number", value: json.Number("1.5"), want: 1.5},
		{name: "invalid json number", value: json.Number("bad"), want: 0},
		{name: "float64", value: 2.5, want: 2.5},
		{name: "float32", value: float32(2.5), want: 2.5},
		{name: "int", value: 3, want: 3},
		{name: "int64", value: int64(4), want: 4},
		{name: "string", value: " 5.5 ", want: 5.5},
		{name: "empty string", value: " ", want: 0},
		{name: "invalid string", value: "x", want: 0},
		{name: "nan", value: math.NaN(), want: 0},
		{name: "inf", value: math.Inf(-1), want: 0},
		{name: "unsupported", value: nil, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Number(tt.value); got != tt.want {
				t.Fatalf("Number(%v) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestString(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{name: "string", value: " value ", want: "value"},
		{name: "json number", value: json.Number("12"), want: "12"},
		{name: "float", value: 12.5, want: "12.5"},
		{name: "int", value: 12, want: "12"},
		{name: "int64", value: int64(12), want: "12"},
		{name: "unsupported", value: nil, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := String(tt.value); got != tt.want {
				t.Fatalf("String(%v) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestBool(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  bool
	}{
		{name: "true", value: true, want: true},
		{name: "false", value: false},
		{name: "string 1", value: "1", want: true},
		{name: "string true", value: " TRUE ", want: true},
		{name: "string yes", value: "yes", want: true},
		{name: "string 0", value: "0"},
		{name: "string no", value: "no"},
		{name: "float", value: 2.5, want: true},
		{name: "float zero", value: 0.0},
		{name: "int", value: 1, want: true},
		{name: "int zero", value: 0},
		{name: "unsupported", value: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Bool(tt.value); got != tt.want {
				t.Fatalf("Bool(%v) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestListValue(t *testing.T) {
	rows := []any{1, 2}
	if got := listValue(rows); len(got) != 2 {
		t.Fatalf("listValue(array) = %+v", got)
	}
	maps := []map[string]any{{"a": 1}}
	if got := listValue(maps); len(got) != 1 {
		t.Fatalf("listValue(map slice) = %+v", got)
	}
	if got := listValue(nil); got != nil {
		t.Fatalf("listValue(nil) = %+v", got)
	}
	if got := listValue("row"); len(got) != 1 || got[0] != "row" {
		t.Fatalf("listValue(scalar) = %+v", got)
	}
}

func TestFirstValue(t *testing.T) {
	row := map[string]any{"a": nil, "b": 0, "c": "value"}
	if got := firstValue(row, "missing", "a", "b"); got != 0 {
		t.Fatalf("firstValue = %v, want 0 from b", got)
	}
	if got := firstValue(row, "missing", "c"); got != "value" {
		t.Fatalf("firstValue = %v, want value", got)
	}
	if got := firstValue(row, "missing"); got != nil {
		t.Fatalf("firstValue = %v, want nil", got)
	}
}
