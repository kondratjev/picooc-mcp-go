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

func TestDeleteProfile(t *testing.T) {
	t.Setenv("PICOOC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("PICOOC_CONFIG_KEY", "test-key")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.PutProfile("default", Profile{Email: "one@example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.PutProfile("other", Profile{Email: "two@example.com"}); err != nil {
		t.Fatal(err)
	}
	cfg.DeleteProfile("default")
	if profile := cfg.GetProfile("default"); profile != nil {
		t.Fatalf("deleted profile still present: %+v", profile)
	}
	if profile := cfg.GetProfile("other"); profile == nil || profile.Email != "two@example.com" {
		t.Fatalf("other profile = %+v", profile)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if profile := loaded.GetProfile("default"); profile != nil {
		t.Fatalf("deleted profile persisted: %+v", profile)
	}
}
