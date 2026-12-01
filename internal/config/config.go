package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/kondratjev/picooc-mcp-go/internal/picooc"
)

const (
	configDirName  = ".picooc-mcp"
	configFileName = "config.json"
)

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
