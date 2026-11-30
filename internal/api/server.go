package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sync/singleflight"
)

const (
	defaultCacheTTL  = 5 * time.Minute
	girthCacheTTL    = 5 * time.Minute
	analysisCacheTTL = 24 * time.Hour
	configDirName    = ".picooc-mcp"
	configFileName   = "config.json"
)

type girthCacheEntry struct {
	result *picooc.GirthResult
	at     time.Time
}

type analysisCacheEntry struct {
	data map[string]any
	at   time.Time
}

type Profile struct {
	Email    string        `json:"email,omitempty"`
	Password string        `json:"password,omitempty"`
	DeviceID string        `json:"deviceId,omitempty"`
	UserID   string        `json:"userId,omitempty"`
	RoleID   string        `json:"roleId,omitempty"`
	Roles    []picooc.Role `json:"roles,omitempty"`
	APIBase  string        `json:"apiBase,omitempty"`
	AppVer   string        `json:"appVer,omitempty"`
	LoginVer string        `json:"loginVer,omitempty"`
}

type Config struct {
	Region      string             `json:"region"`
	HistoryDays int                `json:"historyDays"`
	Profiles    map[string]Profile `json:"profiles"`
	path        string
	key         []byte
	mu          sync.Mutex
	raw         map[string]json.RawMessage
}

type SetupInput struct {
	Email    string
	Password string
	Region   string
	Profile  string
}

type AuthStatus struct {
	Configured   bool   `json:"configured"`
	Profile      string `json:"profile"`
	Region       string `json:"region"`
	UserID       string `json:"user_id,omitempty"`
	RoleID       string `json:"role_id,omitempty"`
	Roles        int    `json:"roles"`
	PasswordSet  bool   `json:"password_set"`
	ConfigPath   string `json:"config_path"`
	CacheAgeSecs int64  `json:"cache_age_seconds"`
	Message      string `json:"message,omitempty"`
}

type ctxUserKey struct{}

func WithUser(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, ctxUserKey{}, name)
}

func UserID(ctx context.Context) string {
	name, _ := ctx.Value(ctxUserKey{}).(string)
	return name
}

type accountState struct {
	mu        sync.Mutex
	snapshot  *picooc.Snapshot
	fetchedAt time.Time
	lastErr   string
	flight    singleflight.Group
}

type Server struct {
	mcp        *mcp.Server
	cfg        *Config
	cfgMu      sync.Mutex
	statesMu   sync.Mutex
	states     map[string]*accountState
	cacheTTL   time.Duration
	girthMu    sync.Mutex
	girths     map[string]girthCacheEntry
	analysisMu sync.Mutex
	analyses   map[string]analysisCacheEntry
}

func New(ms *mcp.Server) (*Server, error) {
	cfg, err := Load()
	if err != nil {
		return nil, err
	}
	return NewWithConfig(ms, cfg), nil
}

func NewWithConfig(ms *mcp.Server, cfg *Config) *Server {
	ttl := defaultCacheTTL
	if raw := strings.TrimSpace(os.Getenv("PICOOC_CACHE_TTL")); raw != "" {
		if value, err := time.ParseDuration(raw); err == nil && value > 0 {
			ttl = value
		}
	}
	return &Server{
		mcp: ms, cfg: cfg, states: map[string]*accountState{}, cacheTTL: ttl,
		girths: map[string]girthCacheEntry{}, analyses: map[string]analysisCacheEntry{},
	}
}

func (s *Server) MCP() *mcp.Server { return s.mcp }

func (s *Server) ConfigPath() string { return s.cfg.path }

func (s *Server) configSnapshot() (string, int) {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	return s.cfg.Region, s.cfg.HistoryDays
}

func (s *Server) state(name string) *accountState {
	if name == "" {
		name = "default"
	}
	s.statesMu.Lock()
	defer s.statesMu.Unlock()
	state := s.states[name]
	if state == nil {
		state = &accountState{}
		s.states[name] = state
	}
	return state
}

func (s *Server) Snapshot(ctx context.Context, refresh bool) (*picooc.Snapshot, error) {
	name := UserID(ctx)
	if name == "" {
		name = "default"
	}
	state := s.state(name)
	state.mu.Lock()
	if !refresh && state.snapshot != nil && time.Since(state.fetchedAt) < s.cacheTTL {
		snapshot := state.snapshot
		state.mu.Unlock()
		return snapshot, nil
	}
	state.mu.Unlock()

	ch := state.flight.DoChan("snapshot", func() (any, error) {
		return s.fetch(context.WithoutCancel(ctx), name)
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-ch:
		if result.Err != nil {
			return nil, result.Err
		}
		return result.Val.(*picooc.Snapshot), nil
	}
}

func (s *Server) Refresh(ctx context.Context) (*picooc.Snapshot, error) {
	name := UserID(ctx)
	if name == "" {
		name = "default"
	}
	s.clearGirth(name)
	return s.Snapshot(ctx, true)
}

func (s *Server) clearGirth(name string) {
	s.girthMu.Lock()
	defer s.girthMu.Unlock()
	for key := range s.girths {
		if strings.HasPrefix(key, name+"|") {
			delete(s.girths, key)
		}
	}
}

func (s *Server) clearProfile(name string) {
	state := s.state(name)
	state.mu.Lock()
	state.snapshot, state.fetchedAt, state.lastErr = nil, time.Time{}, ""
	state.mu.Unlock()
	s.clearGirth(name)
	s.analysisMu.Lock()
	defer s.analysisMu.Unlock()
	for key := range s.analyses {
		if strings.HasPrefix(key, name+"|") {
			delete(s.analyses, key)
		}
	}
}

func (s *Server) Girth(ctx context.Context, roleID string) (*picooc.GirthResult, error) {
	name := UserID(ctx)
	if name == "" {
		name = "default"
	}
	region, days := s.configSnapshot()
	key := fmt.Sprintf("%s|%s|%d", name, roleID, days)
	s.girthMu.Lock()
	if entry, ok := s.girths[key]; ok && time.Since(entry.at) < girthCacheTTL {
		s.girthMu.Unlock()
		return entry.result, nil
	}
	s.girthMu.Unlock()
	profile := s.cfg.GetProfile(name)
	if profile == nil {
		return nil, fmt.Errorf("profile %q is not configured", name)
	}
	client := picooc.NewClient(picooc.Credentials{
		Email: profile.Email, Password: profile.Password, DeviceID: profile.DeviceID,
		Region: region, APIBase: profile.APIBase, AppVer: profile.AppVer, LoginVer: profile.LoginVer,
	})
	result, err := client.Girth(ctx, roleID, days)
	if err != nil {
		return nil, err
	}
	s.girthMu.Lock()
	s.girths[key] = girthCacheEntry{result: result, at: time.Now()}
	s.girthMu.Unlock()
	return result, nil
}

func (s *Server) Analysis(ctx context.Context, roleID, bodyIndexID string) (map[string]any, error) {
	name := UserID(ctx)
	if name == "" {
		name = "default"
	}
	key := name + "|" + roleID + "|" + bodyIndexID
	s.analysisMu.Lock()
	if entry, ok := s.analyses[key]; ok && time.Since(entry.at) < analysisCacheTTL {
		s.analysisMu.Unlock()
		return entry.data, nil
	}
	s.analysisMu.Unlock()
	region, _ := s.configSnapshot()
	profile := s.cfg.GetProfile(name)
	if profile == nil {
		return nil, fmt.Errorf("profile %q is not configured", name)
	}
	client := picooc.NewClient(picooc.Credentials{
		Email: profile.Email, Password: profile.Password, DeviceID: profile.DeviceID,
		Region: region, APIBase: profile.APIBase, AppVer: profile.AppVer, LoginVer: profile.LoginVer,
	})
	data, err := client.BodyAnalysis(ctx, roleID, bodyIndexID)
	if err != nil {
		return nil, err
	}
	s.analysisMu.Lock()
	s.analyses[key] = analysisCacheEntry{data: data, at: time.Now()}
	s.analysisMu.Unlock()
	return data, nil
}

func (s *Server) fetch(ctx context.Context, name string) (*picooc.Snapshot, error) {
	profile := s.cfg.GetProfile(name)
	if profile == nil {
		return nil, fmt.Errorf("profile %q is not configured", name)
	}
	s.cfgMu.Lock()
	region, days := s.cfg.Region, s.cfg.HistoryDays
	s.cfgMu.Unlock()
	if profile.DeviceID == "" {
		profile.DeviceID = picooc.NewDeviceID()
	}
	client := picooc.NewClient(picooc.Credentials{
		Email: profile.Email, Password: profile.Password, DeviceID: profile.DeviceID,
		Region: region, APIBase: profile.APIBase, AppVer: profile.AppVer, LoginVer: profile.LoginVer,
	})
	snapshot, err := client.Sync(ctx, days)
	if err != nil {
		s.state(name).mu.Lock()
		s.state(name).lastErr = err.Error()
		s.state(name).mu.Unlock()
		return nil, err
	}
	session := client.Session()
	profile.UserID = snapshot.UserID
	profile.RoleID = session.RoleID
	profile.Roles = snapshot.Roles
	profile.DeviceID = session.DeviceID
	if err := s.cfg.PutProfile(name, *profile); err != nil {
		return nil, err
	}
	if err := s.cfg.Save(); err != nil {
		return nil, err
	}
	state := s.state(name)
	state.mu.Lock()
	state.snapshot, state.fetchedAt, state.lastErr = snapshot, time.Now(), ""
	state.mu.Unlock()
	return snapshot, nil
}

func (s *Server) Setup(ctx context.Context, in SetupInput) (*Profile, error) {
	email := strings.TrimSpace(in.Email)
	password := in.Password
	region := strings.ToLower(strings.TrimSpace(in.Region))
	if region == "" {
		region, _ = s.configSnapshot()
	}
	switch region {
	case "intl", "ru", "cn":
	default:
		return nil, fmt.Errorf("region must be intl, ru or cn")
	}
	if email == "" || password == "" {
		return nil, errors.New("email and password are required")
	}
	name := strings.TrimSpace(in.Profile)
	if name == "" {
		name = "default"
	}
	deviceID := picooc.NewDeviceID()
	base := strings.TrimSpace(os.Getenv("PICOOC_API_BASE"))
	client := picooc.NewClient(picooc.Credentials{Email: email, Password: password, DeviceID: deviceID, Region: region, APIBase: base})
	session, err := client.Login(ctx)
	if err != nil {
		return nil, err
	}
	profile := &Profile{Email: email, Password: password, DeviceID: deviceID, UserID: session.UserID, RoleID: session.RoleID, Roles: session.Roles, APIBase: base}
	oldProfile := s.cfg.GetProfile(name)
	oldRegion, _ := s.configSnapshot()
	s.clearProfile(name)
	if err := s.cfg.PutProfile(name, *profile); err != nil {
		return nil, err
	}
	s.cfgMu.Lock()
	s.cfg.Region = region
	s.cfgMu.Unlock()
	if err := s.cfg.Save(); err != nil {
		if oldProfile != nil {
			_ = s.cfg.PutProfile(name, *oldProfile)
		} else {
			s.cfg.DeleteProfile(name)
		}
		s.cfgMu.Lock()
		s.cfg.Region = oldRegion
		s.cfgMu.Unlock()
		return nil, err
	}
	return profile, nil
}

func (s *Server) AuthStatus(ctx context.Context) AuthStatus {
	name := UserID(ctx)
	if name == "" {
		name = "default"
	}
	region, _ := s.configSnapshot()
	profile := s.cfg.GetProfile(name)
	status := AuthStatus{Profile: name, Region: region, ConfigPath: s.cfg.Path()}
	if profile == nil {
		status.Message = "No profile is configured. Call setup_credentials with the Picooc email and password."
		return status
	}
	status.Configured = strings.TrimSpace(profile.Email) != "" && profile.Password != ""
	status.PasswordSet = status.Configured
	status.UserID, status.RoleID = profile.UserID, profile.RoleID
	status.Roles = len(profile.Roles)
	state := s.state(name)
	state.mu.Lock()
	if state.snapshot != nil {
		status.CacheAgeSecs = int64(time.Since(state.fetchedAt).Seconds())
	}
	status.Message = state.lastErr
	state.mu.Unlock()
	if status.Configured && status.Message == "" {
		status.Message = "Credentials are configured. Call list_users or get_latest_measurement to fetch data."
	}
	return status
}

func ToolResult(data any, failed bool) (*mcp.CallToolResult, any, error) {
	redacted := Redact(data)
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return ErrorResult("encode_result", err.Error(), "Report this error.")
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(encoded)}},
		IsError: failed,
	}, nil, nil
}

func ErrorResult(code, message, hint string) (*mcp.CallToolResult, any, error) {
	payload := map[string]any{"error": map[string]any{"code": code, "message": message}}
	if hint != "" {
		payload["error"].(map[string]any)["hint"] = hint
	}
	encoded, _ := json.Marshal(payload)
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(encoded)}},
		IsError: true,
	}, nil, nil
}

var secretKeys = map[string]bool{
	"password": true, "sign": true, "push_token": true, "token": true,
	"access_token": true, "refresh_token": true, "authorization": true,
	"cookie": true, "set-cookie": true,
}

func Redact(value any) any {
	data, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return value
	}
	return redactJSON(decoded)
}

func redactJSON(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if secretKeys[strings.ToLower(key)] {
				continue
			}
			out[key] = redactJSON(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = redactJSON(v[i])
		}
		return out
	default:
		return value
	}
}

// Config loading and saving.

func Path() string {
	if value := strings.TrimSpace(os.Getenv("PICOOC_CONFIG")); value != "" {
		return value
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(configDirName, configFileName)
	}
	return filepath.Join(home, configDirName, configFileName)
}

func Load() (*Config, error) {
	path := Path()
	key, err := configKey()
	if err != nil {
		return nil, err
	}
	cfg := &Config{Region: picooc.DefaultRegion, HistoryDays: picooc.DefaultDays, Profiles: map[string]Profile{}, path: path, key: key, raw: map[string]json.RawMessage{}}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &cfg.raw); err != nil {
			return nil, fmt.Errorf("read config: %w", err)
		}
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("read config: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	cfg.path = path
	if cfg.Region == "" {
		cfg.Region = picooc.DefaultRegion
	}
	if cfg.HistoryDays <= 0 {
		cfg.HistoryDays = picooc.DefaultDays
	}
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]Profile{}
	}
	if err := openProfiles(cfg.Profiles, cfg.key); err != nil {
		return nil, fmt.Errorf("decrypt config: %w", err)
	}
	if region := strings.TrimSpace(os.Getenv("PICOOC_REGION")); region != "" {
		cfg.Region = strings.ToLower(region)
	}
	if days := strings.TrimSpace(os.Getenv("PICOOC_HISTORY_DAYS")); days != "" {
		if value, err := strconv.Atoi(days); err == nil && value > 0 {
			cfg.HistoryDays = value
		}
	}
	if base := strings.TrimSpace(os.Getenv("PICOOC_API_BASE")); base != "" {
		profile := cfg.Profiles["default"]
		profile.APIBase = base
		cfg.Profiles["default"] = profile
	}
	if email := strings.TrimSpace(os.Getenv("PICOOC_EMAIL")); email != "" {
		profile := cfg.Profiles["default"]
		profile.Email = email
		profile.Password = os.Getenv("PICOOC_PASSWORD")
		cfg.Profiles["default"] = profile
	}
	return cfg, nil
}

func (c *Config) Path() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.path
}

func (c *Config) GetProfile(name string) *Profile {
	c.mu.Lock()
	defer c.mu.Unlock()
	profile, ok := c.Profiles[name]
	if !ok {
		return nil
	}
	return &profile
}

func (c *Config) PutProfile(name string, profile Profile) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Profiles == nil {
		c.Profiles = map[string]Profile{}
	}
	c.Profiles[name] = profile
	return nil
}

func (c *Config) DeleteProfile(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.Profiles, name)
}

func (c *Config) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.raw == nil {
		c.raw = map[string]json.RawMessage{}
	}
	profiles, err := sealProfiles(c.Profiles, c.key)
	if err != nil {
		return err
	}
	for key, value := range map[string]any{"region": c.Region, "historyDays": c.HistoryDays, "profiles": profiles} {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		c.raw[key] = data
	}
	data, err := json.MarshalIndent(c.raw, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dir, 0o700); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, c.path)
}
