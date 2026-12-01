package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigEncryptsPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("PICOOC_CONFIG", path)
	t.Setenv("PICOOC_CONFIG_KEY", "test-key")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.PutProfile("default", Profile{Email: "user@example.com", Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret") || !strings.Contains(string(data), sealedPrefix) {
		t.Fatalf("password was not encrypted: %s", data)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if profile := loaded.GetProfile("default"); profile == nil || profile.Password != "secret" {
		t.Fatalf("profile = %+v", profile)
	}
}

func TestEncryptedConfigRequiresKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("PICOOC_CONFIG", path)
	t.Setenv("PICOOC_CONFIG_KEY", "test-key")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.PutProfile("default", Profile{Email: "user@example.com", Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PICOOC_CONFIG_KEY", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PICOOC_CONFIG_KEY") {
		t.Fatalf("Load error = %v, want key error", err)
	}
}
