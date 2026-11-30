package picooc

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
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

func MD5Upper(value string) string {
	sum := md5.Sum([]byte(value))
	return strings.ToUpper(fmt.Sprintf("%x", sum))
}

func Sign(deviceID, timestamp, method, appver string) string {
	return MD5Upper(deviceID + MD5Upper(timestamp+MD5Upper(method)+MD5Upper(appver)))
}

func NewDeviceID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("picooc: crypto/rand: " + err.Error())
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return strings.ToUpper(fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]))
}

type Client struct {
	creds   Credentials
	http    *http.Client
	session Session
	mu      sync.Mutex
}

func NewClient(creds Credentials) *Client {
	if strings.TrimSpace(creds.Region) == "" {
		creds.Region = DefaultRegion
	}
	if strings.TrimSpace(creds.DeviceID) == "" {
		creds.DeviceID = NewDeviceID()
	}
	return &Client{creds: creds, http: &http.Client{Timeout: 20 * time.Second}, session: Session{DeviceID: creds.DeviceID}}
}

func (c *Client) Session() Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session
}

func (c *Client) region() Region {
	r := ResolveRegion(c.creds.Region)
	if strings.TrimSpace(c.creds.APIBase) != "" {
		r.Base = strings.TrimRight(strings.TrimSpace(c.creds.APIBase), "/")
	}
	if strings.TrimSpace(c.creds.AppVer) != "" {
		r.AppVer = strings.TrimSpace(c.creds.AppVer)
	}
	if strings.TrimSpace(c.creds.LoginVer) != "" {
		r.LoginVer = strings.TrimSpace(c.creds.LoginVer)
	}
	return r
}

func (c *Client) params(region Region, method, appver string) url.Values {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	values := url.Values{
		"appver":     {appver},
		"timestamp":  {timestamp},
		"lang":       {region.Lang},
		"timezone":   {region.Timezone},
		"method":     {method},
		"sign":       {Sign(c.creds.DeviceID, timestamp, method, appver)},
		"push_token": {"android::" + c.creds.DeviceID},
		"device_id":  {c.creds.DeviceID},
	}
	if region.OSParams {
		values.Set("os", "android")
		values.Set("version", "4.3.0")
	}
	return values
}

func (c *Client) Login(ctx context.Context) (Session, error) {
	region := c.region()
	method := "user_login_new"
	params := c.params(region, method, region.LoginVer)
	req := map[string]any{
		"app_channel": "", "app_version": region.AppVer,
		"email": c.creds.Email, "password": c.creds.Password,
		"phone": "", "phone_system": "", "phone_type": "",
	}
	payload := valuesMap(params)
	payload["req"] = req
	data, err := json.Marshal(payload)
	if err != nil {
		return Session{}, err
	}
	params.Set("reqData", string(data))

	body, err := c.postForm(ctx, region.Base+"/account/login", params)
	if err != nil {
		return Session{}, err
	}
	envelope, err := decodeEnvelope(body)
	if err != nil {
		return Session{}, err
	}
	if err := envelopeError(envelope); err != nil {
		return Session{}, err
	}
	resp, _ := envelope["resp"].(map[string]any)
	userID := String(resp["user_id"])
	roleID := String(resp["role_id"])
	if userID == "" || roleID == "" {
		return Session{}, errors.New("picooc: login response missing user or role")
	}
	roles := []Role{{ID: roleID, Name: "main", Main: true}}
	for _, raw := range listValue(resp["roles"]) {
		row, _ := raw.(map[string]any)
		id := String(row["role_id"])
		if id == "" {
			continue
		}
		name := String(row["role_name"])
		if name == "" {
			name = "profile " + id
		}
		found := false
		for i := range roles {
			if roles[i].ID == id {
				roles[i].Name, roles[i].Main = name, true
				found = true
			}
		}
		if !found {
			roles = append(roles, Role{ID: id, Name: name})
		}
	}
	session := Session{UserID: userID, RoleID: roleID, DeviceID: c.creds.DeviceID, Roles: roles}
	c.mu.Lock()
	c.session = session
	c.mu.Unlock()
	return session, nil
}

func (c *Client) Sync(ctx context.Context, days int) (*Snapshot, error) {
	region := c.region()
	session, err := c.Login(ctx)
	if err != nil {
		return nil, err
	}
	if days <= 0 {
		days = DefaultDays
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days)
	snapshot := &Snapshot{
		UserID:    session.UserID,
		Roles:     session.Roles,
		FetchedAt: time.Now().UTC(),
		Raw:       map[string]any{"roles": session.Roles},
	}
	names := map[string]string{}
	for _, role := range session.Roles {
		names[role.ID] = role.Name
	}
	var bodyRaw, pressureRaw []any
	for _, role := range session.Roles {
		bodyRows, err := c.records(ctx, region, "bodyIndex/bodyIndexList", "bodyIndexList", session.UserID, role.ID)
		if err != nil {
			return nil, err
		}
		pressureRows, err := c.records(ctx, region, "bloodPressure/pressuresDataList", "pressuresDataList", session.UserID, role.ID)
		if err != nil {
			return nil, err
		}
		for _, row := range bodyRows {
			bodyRaw = append(bodyRaw, row)
		}
		for _, row := range pressureRows {
			pressureRaw = append(pressureRaw, row)
		}
		for _, row := range bodyRows {
			if m, ok := parseMeasurement(row, role.ID, names[role.ID]); ok && !m.MeasuredAt.Before(cutoff) {
				snapshot.Measurements = append(snapshot.Measurements, m)
			}
		}
		for _, row := range pressureRows {
			if p, ok := parsePressure(row, role.ID, names[role.ID]); ok && !p.MeasuredAt.Before(cutoff) {
				snapshot.Pressures = append(snapshot.Pressures, p)
			}
		}
	}
	sort.Slice(snapshot.Measurements, func(i, j int) bool {
		return snapshot.Measurements[i].MeasuredAt.After(snapshot.Measurements[j].MeasuredAt)
	})
	sort.Slice(snapshot.Pressures, func(i, j int) bool {
		return snapshot.Pressures[i].MeasuredAt.After(snapshot.Pressures[j].MeasuredAt)
	})
	snapshot.Raw["body"] = bodyRaw
	snapshot.Raw["blood_pressure"] = pressureRaw
	return snapshot, nil
}

func (c *Client) Girth(ctx context.Context, roleID string, days int) (*GirthResult, error) {
	region := c.region()
	session, err := c.Login(ctx)
	if err != nil {
		return nil, err
	}
	if days <= 0 {
		days = DefaultDays
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days)
	result := &GirthResult{Errors: map[string]string{}}
	for typ := 1; typ <= 12; typ++ {
		rows, err := c.girthType(ctx, region, &session, roleID, typ, cutoff)
		if err != nil {
			result.Errors[GirthPartName(typ)] = err.Error()
			continue
		}
		result.Rows = append(result.Rows, rows...)
	}
	if len(result.Errors) == 12 {
		return nil, fmt.Errorf("picooc: body girth unavailable: %s", result.Errors[GirthPartName(1)])
	}
	sort.Slice(result.Rows, func(i, j int) bool {
		return result.Rows[i].MeasuredAt.After(result.Rows[j].MeasuredAt)
	})
	return result, nil
}

func (c *Client) girthType(ctx context.Context, region Region, session *Session, roleID string, typ int, cutoff time.Time) ([]Girth, error) {
	var out []Girth
	seen := map[string]bool{}
	var cursor int64
	for page := 0; page < 20; page++ {
		requestData := map[string]any{
			"userId": session.UserID, "roleId": roleID, "mainRoleId": session.RoleID,
			"isMainRole": strconv.FormatBool(roleID == session.RoleID), "type": strconv.Itoa(typ),
			"orderType": "desc", "count": "40",
		}
		if cursor > 0 {
			requestData["time"] = strconv.FormatInt(cursor, 10)
		}
		body, err := c.getAPI(ctx, region, "bodyGirth/list", "bodyGirth/list", requestData)
		if err != nil {
			return nil, err
		}
		envelope, err := decodeEnvelope(body)
		if err != nil {
			return nil, err
		}
		if err := envelopeError(envelope); err != nil {
			return nil, err
		}
		rows := responseRows(envelope["resp"])
		if len(rows) == 0 {
			return out, nil
		}
		added := 0
		for _, raw := range rows {
			row, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			item, ok := parseGirth(row, roleID, GirthPartName(typ))
			if !ok {
				continue
			}
			key := fmt.Sprintf("%d|%d|%s", typ, item.MeasuredAt.Unix(), strconv.FormatFloat(item.MeasureCM, 'f', -1, 64))
			if seen[key] {
				continue
			}
			seen[key] = true
			added++
			if !item.MeasuredAt.Before(cutoff) {
				out = append(out, item)
			}
		}
		if len(rows) < 40 || added == 0 {
			return out, nil
		}
		var oldest int64
		for _, raw := range rows {
			row, _ := raw.(map[string]any)
			if at, ok := ParseTime(firstValue(row, "createTime", "create_time", "time")); ok {
				if oldest == 0 || at.Unix() < oldest {
					oldest = at.Unix()
				}
			}
		}
		if oldest == 0 || oldest == cursor {
			return out, nil
		}
		cursor = oldest
	}
	return nil, errors.New("picooc: body girth pagination limit reached")
}

func (c *Client) BodyAnalysis(ctx context.Context, roleID, bodyIndexID string) (map[string]any, error) {
	region := c.region()
	session, err := c.Login(ctx)
	if err != nil {
		return nil, err
	}
	requestData := map[string]any{
		"userId": session.UserID, "roleId": roleID, "mainRoleId": session.RoleID,
		"isMainRole": strconv.FormatBool(roleID == session.RoleID), "bodyIndexId": bodyIndexID,
	}
	body, err := c.getAPI(ctx, region, "analyze/bodyIndexAnalyze", "analyze/bodyIndexAnalyze", requestData)
	if err != nil {
		return nil, err
	}
	envelope, err := decodeEnvelope(body)
	if err != nil {
		return nil, err
	}
	if err := envelopeError(envelope); err != nil {
		return nil, err
	}
	if resp, ok := envelope["resp"].(map[string]any); ok {
		return resp, nil
	}
	return envelope, nil
}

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

func (c *Client) records(ctx context.Context, region Region, path, method, userID, roleID string) ([]map[string]any, error) {
	cursor := time.Now().Unix()
	var rows []map[string]any
	for page := 0; page < 500; page++ {
		requestData := map[string]any{
			"userId": userID, "roleId": roleID, "pageSize": "100",
			"time": strconv.FormatInt(cursor, 10), "orderType": "-1",
			"deviceId": c.creds.DeviceID,
		}
		params := c.params(region, region.MethodBase+method, region.AppVer)
		for key, value := range requestData {
			params.Set(key, String(value))
		}
		if region.ReqData {
			requestJSON, _ := json.Marshal(requestData)
			payload := valuesMap(params)
			payload["request"] = string(requestJSON)
			data, _ := json.Marshal(payload)
			params.Set("reqData", string(data))
		}
		body, err := c.get(ctx, region.Base+"/"+path, params)
		if err != nil {
			return nil, err
		}
		envelope, err := decodeEnvelope(body)
		if err != nil {
			return nil, err
		}
		if err := envelopeError(envelope); err != nil {
			return nil, err
		}
		resp, _ := envelope["resp"].(map[string]any)
		pageRows := listValue(resp["records"])
		for _, raw := range pageRows {
			if row, ok := raw.(map[string]any); ok {
				rows = append(rows, row)
			}
		}
		if !Bool(resp["continue"]) {
			return rows, nil
		}
		next := int64(Number(resp["lastTime"]))
		if next == 0 || next == cursor {
			return nil, errors.New("picooc: non-advancing pagination cursor")
		}
		cursor = next
	}
	return nil, errors.New("picooc: pagination limit reached")
}

// getAPI adds the per-request body that RU/CN endpoints expect and signs the dialect-specific method.
func (c *Client) getAPI(ctx context.Context, region Region, path, method string, requestData map[string]any) ([]byte, error) {
	params := c.params(region, region.MethodBase+method, region.AppVer)
	for key, value := range requestData {
		params.Set(key, String(value))
	}
	if region.ReqData {
		requestJSON, _ := json.Marshal(requestData)
		payload := valuesMap(params)
		payload["request"] = string(requestJSON)
		data, _ := json.Marshal(payload)
		params.Set("reqData", string(data))
	}
	return c.get(ctx, region.Base+"/"+path, params)
}

func (c *Client) get(ctx context.Context, endpoint string, params url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	return c.do(req)
}

func (c *Client) postForm(ctx context.Context, endpoint string, params url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req)
}

func (c *Client) do(req *http.Request) ([]byte, error) {
	res, err := c.http.Do(req)
	if err != nil {
		return nil, sanitizeError(err)
	}
	defer res.Body.Close()
	var buf strings.Builder
	if _, err := fmt.Fprint(&buf, ""); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(res.Body)
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return nil, fmt.Errorf("picooc: invalid response: %w", err)
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 500 {
		return nil, fmt.Errorf("picooc: HTTP %d", res.StatusCode)
	}
	return data, nil
}

func sanitizeError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Errorf("%s request failed: %v", urlErr.Op, urlErr.Err)
	}
	return err
}

func decodeEnvelope(data []byte) (map[string]any, error) {
	var envelope map[string]any
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, fmt.Errorf("picooc: invalid JSON: %w", err)
	}
	return envelope, nil
}

func envelopeError(envelope map[string]any) error {
	code := int(Number(envelope["code"]))
	if code == 0 || code == 200 {
		return nil
	}
	message := String(envelope["msg"])
	if message == "" {
		message = String(envelope["message"])
	}
	return &APIError{Code: code, Message: message}
}

func valuesMap(values url.Values) map[string]any {
	out := make(map[string]any, len(values))
	for key, list := range values {
		if len(list) > 0 {
			out[key] = list[0]
		}
	}
	return out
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
