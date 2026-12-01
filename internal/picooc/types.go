package picooc

import (
	"fmt"
	"strings"
	"time"
)

const (
	DefaultRegion = "intl"
	DefaultDays   = 2200
)

// Region describes one Picooc API dialect. The app uses different method names
// and request envelopes in the international and RU/CN builds.
type Region struct {
	Name       string
	Base       string
	AppVer     string
	LoginVer   string
	Lang       string
	Timezone   string
	ReqData    bool
	OSParams   bool
	MethodBase string
}

func ResolveRegion(name string) Region {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "ru", "russia":
		return Region{Name: "ru", Base: "https://api2.picoocru.com/v1/api", AppVer: "i4.3.0.1", LoginVer: "i4.2.0.1", Lang: "ru", Timezone: "Europe/Moscow", ReqData: true, OSParams: true, MethodBase: "v1/api/"}
	case "cn", "china":
		return Region{Name: "cn", Base: "https://api2.picooc.com/v1/api", AppVer: "i4.3.0.1", LoginVer: "i4.2.0.1", Lang: "zh", Timezone: "Asia/Shanghai", ReqData: true, OSParams: true, MethodBase: "v1/api/"}
	default:
		return Region{Name: "intl", Base: "https://api2.picooc-int.com/v1/api", AppVer: "i4.1.11.0", LoginVer: "i4.1.11.0", Lang: "en", Timezone: "", MethodBase: ""}
	}
}

type Credentials struct {
	Email    string
	Password string
	Region   string
	APIBase  string
	AppVer   string
	LoginVer string
	DeviceID string
}

type Role struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Main bool   `json:"main,omitempty"`
}

type Measurement struct {
	RoleID           string         `json:"suid"`
	RoleName         string         `json:"role_name,omitempty"`
	MeasuredAt       time.Time      `json:"measured_at"`
	WeightKg         float64        `json:"weight_kg,omitempty"`
	BMI              float64        `json:"bmi,omitempty"`
	BodyFatPct       float64        `json:"body_fat_pct,omitempty"`
	BodyWaterPct     float64        `json:"body_water_pct,omitempty"`
	BoneMassKg       float64        `json:"bone_mass_kg,omitempty"`
	MusclePct        float64        `json:"muscle_pct,omitempty"`
	MuscleMassKg     float64        `json:"muscle_mass_kg,omitempty"`
	SkeletalMuscleKg float64        `json:"skeletal_muscle_kg,omitempty"`
	VisceralFat      float64        `json:"visceral_fat,omitempty"`
	SubcutaneousPct  float64        `json:"subcutaneous_fat_pct,omitempty"`
	BMR              float64        `json:"bmr,omitempty"`
	BodyAge          float64        `json:"body_age,omitempty"`
	PhysiqueRating   float64        `json:"physique_rating,omitempty"`
	Impedance        float64        `json:"impedance,omitempty"`
	MAC              string         `json:"mac,omitempty"`
	DataSource       float64        `json:"data_source,omitempty"`
	BodyIndexID      string         `json:"body_index_id,omitempty"`
	Raw              map[string]any `json:"-"`
}

type Pressure struct {
	RoleID     string         `json:"suid"`
	RoleName   string         `json:"role_name,omitempty"`
	MeasuredAt time.Time      `json:"measured_at"`
	Systolic   float64        `json:"systolic,omitempty"`
	Diastolic  float64        `json:"diastolic,omitempty"`
	Pulse      float64        `json:"pulse,omitempty"`
	Raw        map[string]any `json:"-"`
}

type Girth struct {
	RoleID     string         `json:"suid"`
	RoleName   string         `json:"role_name,omitempty"`
	Type       int            `json:"type"`
	Part       string         `json:"part"`
	MeasuredAt time.Time      `json:"measured_at"`
	MeasureCM  float64        `json:"measure_cm"`
	Raw        map[string]any `json:"-"`
}

type GirthResult struct {
	Rows   []Girth           `json:"rows"`
	Errors map[string]string `json:"errors,omitempty"`
}

type Snapshot struct {
	UserID       string         `json:"user_id"`
	Roles        []Role         `json:"roles"`
	Measurements []Measurement  `json:"measurements"`
	Pressures    []Pressure     `json:"pressures"`
	FetchedAt    time.Time      `json:"fetched_at"`
	Raw          map[string]any `json:"-"`
}

type Session struct {
	UserID   string `json:"userId"`
	RoleID   string `json:"roleId"`
	DeviceID string `json:"deviceId"`
	Roles    []Role `json:"roles,omitempty"`
}

type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("picooc API error %d", e.Code)
	}
	return fmt.Sprintf("picooc API error %d: %s", e.Code, e.Message)
}
