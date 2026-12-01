package picooc

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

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
