package picooc

import (
	"errors"
	"sort"
	"time"
)

// Analytics

func Filter(rows []Measurement, roleID string, since, until time.Time) []Measurement {
	out := make([]Measurement, 0, len(rows))
	for _, row := range rows {
		if roleID != "" && row.RoleID != roleID {
			continue
		}
		if !since.IsZero() && row.MeasuredAt.Before(since) {
			continue
		}
		if !until.IsZero() && row.MeasuredAt.After(until) {
			continue
		}
		out = append(out, row)
	}
	return out
}

func Latest(rows []Measurement, roleID string, since, until time.Time) *Measurement {
	filtered := Filter(rows, roleID, since, until)
	var best *Measurement
	for i := range filtered {
		if best == nil || filtered[i].MeasuredAt.After(best.MeasuredAt) {
			best = &filtered[i]
		}
	}
	return best
}

func Metric(m Measurement, name string) (float64, bool) {
	switch name {
	case "weight_kg":
		return m.WeightKg, m.WeightKg > 0
	case "bmi":
		return m.BMI, m.BMI > 0
	case "body_fat_pct":
		return m.BodyFatPct, m.BodyFatPct > 0
	case "body_water_pct":
		return m.BodyWaterPct, m.BodyWaterPct > 0
	case "bone_mass_kg":
		return m.BoneMassKg, m.BoneMassKg > 0
	case "muscle_pct":
		return m.MusclePct, m.MusclePct > 0
	case "muscle_mass_kg":
		return m.MuscleMassKg, m.MuscleMassKg > 0
	case "skeletal_muscle_kg":
		return m.SkeletalMuscleKg, m.SkeletalMuscleKg > 0
	case "visceral_fat":
		return m.VisceralFat, m.VisceralFat > 0
	case "subcutaneous_fat_pct":
		return m.SubcutaneousPct, m.SubcutaneousPct > 0
	case "bmr":
		return m.BMR, m.BMR > 0
	case "body_age":
		return m.BodyAge, m.BodyAge > 0
	case "impedance":
		return m.Impedance, m.Impedance > 0
	}
	return 0, false
}

type TrendPoint struct {
	Start time.Time `json:"start"`
	Value float64   `json:"value"`
	Count int       `json:"count"`
}

type Trend struct {
	Metric       string       `json:"metric"`
	Points       []TrendPoint `json:"points"`
	Count        int          `json:"count"`
	First        *float64     `json:"first,omitempty"`
	Last         *float64     `json:"last,omitempty"`
	Change       *float64     `json:"change,omitempty"`
	Min          *float64     `json:"min,omitempty"`
	Max          *float64     `json:"max,omitempty"`
	Avg          *float64     `json:"avg,omitempty"`
	SlopePerWeek *float64     `json:"slope_per_week,omitempty"`
}

func BuildTrend(rows []Measurement, roleID, metric string, since, until time.Time) Trend {
	filtered := Filter(rows, roleID, since, until)
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].MeasuredAt.Before(filtered[j].MeasuredAt) })
	buckets := map[time.Time]*TrendPoint{}
	var order []time.Time
	values := []float64{}
	times := []float64{}
	trend := Trend{Metric: metric, Points: []TrendPoint{}}
	for _, row := range filtered {
		value, ok := Metric(row, metric)
		if !ok {
			continue
		}
		start := row.MeasuredAt.UTC().Truncate(24 * time.Hour)
		start = start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
		point := buckets[start]
		if point == nil {
			point = &TrendPoint{Start: start}
			buckets[start] = point
			order = append(order, start)
		}
		point.Value, point.Count = value, point.Count+1
		values = append(values, value)
		times = append(times, float64(row.MeasuredAt.Unix()))
	}
	sort.Slice(order, func(i, j int) bool { return order[i].Before(order[j]) })
	for _, start := range order {
		trend.Points = append(trend.Points, *buckets[start])
	}
	trend.Count = len(values)
	if len(values) == 0 {
		return trend
	}
	first, last := values[0], values[len(values)-1]
	min, max, sum := values[0], values[0], 0.0
	for _, value := range values {
		if value < min {
			min = value
		}
		if value > max {
			max = value
		}
		sum += value
	}
	avg := sum / float64(len(values))
	trend.First, trend.Last, trend.Min, trend.Max, trend.Avg = &first, &last, &min, &max, &avg
	change := last - first
	trend.Change = &change
	if len(values) >= 2 {
		slope := leastSquares(times, values)
		trend.SlopePerWeek = &slope
	}
	return trend
}

func leastSquares(xs, ys []float64) float64 {
	var sx, sy, sxx, sxy float64
	n := float64(len(xs))
	for i := range xs {
		sx += xs[i]
		sy += ys[i]
		sxx += xs[i] * xs[i]
		sxy += xs[i] * ys[i]
	}
	den := n*sxx - sx*sx
	if den == 0 {
		return 0
	}
	return (n*sxy - sx*sy) / den * 604800
}

func Compare(rows []Measurement, roleID string, from, to time.Time) (Measurement, Measurement, error) {
	before := latestAtOrBefore(Filter(rows, roleID, time.Time{}, from))
	after := latestAtOrBefore(Filter(rows, roleID, time.Time{}, to))
	if before == nil || after == nil {
		return Measurement{}, Measurement{}, errors.New("no measurement at one of the comparison times")
	}
	return *before, *after, nil
}

func latestAtOrBefore(rows []Measurement) *Measurement {
	var best *Measurement
	for i := range rows {
		if best == nil || rows[i].MeasuredAt.After(best.MeasuredAt) {
			best = &rows[i]
		}
	}
	return best
}

type Stats struct {
	Count int      `json:"count"`
	Min   *float64 `json:"min,omitempty"`
	Max   *float64 `json:"max,omitempty"`
	Avg   *float64 `json:"avg,omitempty"`
}

func BuildStats(rows []Measurement, roleID, metric string, since, until time.Time) Stats {
	values := []float64{}
	for _, row := range Filter(rows, roleID, since, until) {
		if value, ok := Metric(row, metric); ok {
			values = append(values, value)
		}
	}
	stats := Stats{Count: len(values)}
	if len(values) == 0 {
		return stats
	}
	min, max, sum := values[0], values[0], 0.0
	for _, value := range values {
		if value < min {
			min = value
		}
		if value > max {
			max = value
		}
		sum += value
	}
	avg := sum / float64(len(values))
	stats.Min, stats.Max, stats.Avg = &min, &max, &avg
	return stats
}
