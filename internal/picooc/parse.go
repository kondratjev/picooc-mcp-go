package picooc

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

func GirthPartName(typ int) string {
	switch typ {
	case 1:
		return "shoulder_width"
	case 2:
		return "upper_bust"
	case 3:
		return "lower_bust"
	case 4:
		return "upper_arm_left"
	case 5:
		return "upper_arm_right"
	case 6:
		return "waist"
	case 7:
		return "hip_girth"
	case 8:
		return "hip"
	case 9:
		return "thigh_left"
	case 10:
		return "thigh_right"
	case 11:
		return "calf_left"
	case 12:
		return "calf_right"
	}
	return "unknown_" + strconv.Itoa(typ)
}

func responseRows(value any) []any {
	if rows, ok := value.([]any); ok {
		return rows
	}
	if object, ok := value.(map[string]any); ok {
		return listValue(firstValue(object, "records", "list", "items", "data"))
	}
	return nil
}

func parseGirth(row map[string]any, roleID, part string) (Girth, bool) {
	if Number(row["is_del"]) != 0 || Number(row["abnormal_flag"]) != 0 {
		return Girth{}, false
	}
	at, ok := ParseTime(firstValue(row, "createTime", "create_time", "time", "measureTime"))
	if !ok {
		return Girth{}, false
	}
	measure := Number(firstValue(row, "measure", "value", "girth"))
	if measure <= 0 {
		return Girth{}, false
	}
	typ := int(Number(firstValue(row, "type")))
	if typ <= 0 {
		typ = girthTypeFromPart(part)
	}
	return Girth{
		RoleID: roleID, Type: typ, Part: part,
		MeasuredAt: at, MeasureCM: measure, Raw: row,
	}, true
}

func girthTypeFromPart(part string) int {
	for typ := 1; typ <= 12; typ++ {
		if GirthPartName(typ) == part {
			return typ
		}
	}
	return 0
}
func parseMeasurement(row map[string]any, roleID, roleName string) (Measurement, bool) {
	if Number(row["is_del"]) != 0 || Number(row["abnormal_flag"]) != 0 {
		return Measurement{}, false
	}
	at, ok := ParseTime(firstValue(row, "bodyTime", "local_time", "server_time", "time"))
	if !ok {
		return Measurement{}, false
	}
	weight := Number(firstValue(row, "weight"))
	if weight <= 0 {
		return Measurement{}, false
	}
	return Measurement{
		RoleID: roleID, RoleName: roleName, MeasuredAt: at,
		WeightKg: weight, BMI: Number(firstValue(row, "bmi", "BMI")),
		BodyFatPct:       Number(firstValue(row, "body_fat", "bodyFat")),
		BodyWaterPct:     Number(firstValue(row, "water_race", "body_water", "bodyWater")),
		BoneMassKg:       Number(firstValue(row, "bone_mass", "boneMass")),
		MusclePct:        Number(firstValue(row, "muscle_race", "muscle", "musclePercent")),
		MuscleMassKg:     Number(firstValue(row, "muscle_mass", "muscleMass")),
		SkeletalMuscleKg: Number(firstValue(row, "skeletal_muscle", "skeletalMuscle")),
		VisceralFat:      Number(firstValue(row, "visceral_fat_level", "visceral_fat", "visceralFat")),
		SubcutaneousPct:  Number(firstValue(row, "subcutaneous_fat", "subcutaneousFat")),
		BMR:              Number(firstValue(row, "basic_metabolism", "basal_metabolism", "basalMetabolism")),
		BodyAge:          Number(firstValue(row, "body_age", "metabolic_age", "metabolicAge")),
		PhysiqueRating:   Number(firstValue(row, "physique_rating", "physiqueRating")),
		Impedance:        Number(firstValue(row, "electric_resistance", "impedance")),
		MAC:              String(row["mac"]), DataSource: Number(row["data_sources"]),
		BodyIndexID: String(firstValue(row, "body_index_id", "bodyIndexId", "server_id", "serverId")),
		Raw:         row,
	}, true
}

func parsePressure(row map[string]any, roleID, roleName string) (Pressure, bool) {
	at, ok := ParseTime(firstValue(row, "local_time", "time", "bodyTime", "server_time"))
	if !ok {
		return Pressure{}, false
	}
	systolic := Number(firstValue(row, "sbp", "systolic"))
	diastolic := Number(firstValue(row, "dbp", "diastolic"))
	if systolic <= 0 || diastolic <= 0 {
		return Pressure{}, false
	}
	return Pressure{
		RoleID: roleID, RoleName: roleName, MeasuredAt: at,
		Systolic: systolic, Diastolic: diastolic,
		Pulse: Number(firstValue(row, "pulse", "heart_rate", "heartRate")),
		Raw:   row,
	}, true
}

func ParseTime(value any) (time.Time, bool) {
	switch v := value.(type) {
	case time.Time:
		return v.UTC(), true
	case json.Number:
		return unixValue(v.String())
	case float64:
		return unixValue(strconv.FormatFloat(v, 'f', -1, 64))
	case int:
		return unixValue(strconv.Itoa(v))
	case int64:
		return unixValue(strconv.FormatInt(v, 10))
	case string:
		v = strings.TrimSpace(v)
		if v == "" {
			return time.Time{}, false
		}
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			return unixValue(strconv.FormatFloat(n, 'f', -1, 64))
		}
		for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
			if at, err := time.Parse(layout, v); err == nil {
				return at.UTC(), true
			}
		}
	}
	return time.Time{}, false
}

func unixValue(raw string) (time.Time, bool) {
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n <= 0 {
		return time.Time{}, false
	}
	if n > 1e12 {
		n /= 1000
	}
	return time.Unix(int64(n), 0).UTC(), true
}

func Number(value any) float64 {
	switch v := value.(type) {
	case json.Number:
		n, _ := v.Float64()
		return finite(n)
	case float64:
		return finite(v)
	case float32:
		return finite(float64(v))
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case string:
		v = strings.TrimSpace(v)
		if v == "" {
			return 0
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0
		}
		return finite(n)
	}
	return 0
}

func finite(n float64) float64 {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return n
}

func String(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	}
	return ""
}

func Bool(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		v = strings.ToLower(strings.TrimSpace(v))
		return v == "1" || v == "true" || v == "yes"
	case float64:
		return v != 0
	case int:
		return v != 0
	}
	return false
}

func firstValue(row map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := row[key]; ok && value != nil {
			return value
		}
	}
	return nil
}

func listValue(value any) []any {
	switch v := value.(type) {
	case []any:
		return v
	case []map[string]any:
		out := make([]any, 0, len(v))
		for _, item := range v {
			out = append(out, item)
		}
		return out
	case nil:
		return nil
	default:
		return []any{v}
	}
}
