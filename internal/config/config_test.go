package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadCreatesDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "etc", "config.json")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PanelName == "" || cfg.Listen == "" || cfg.DataDir == "" {
		t.Fatalf("defaults missing: %+v", cfg)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config file not created: %v", err)
	}
}

func TestSaveAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PanelName = "测试面板"
	cfg.Listen = "0.0.0.0:12345"
	cfg.MaxUploadMB = 512
	cfg.TLS.Mode = "off"
	cfg.Nginx.Enabled = false
	cfg.Acme.Email = "ops@example.com"
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.PanelName != "测试面板" || loaded.Listen != "0.0.0.0:12345" ||
		loaded.MaxUploadMB != 512 || loaded.TLS.Mode != "off" ||
		loaded.Acme.Email != "ops@example.com" {
		t.Fatalf("reload mismatch: %+v", loaded)
	}
}

func TestNormalizeFillsMissingFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	// 手写一份只有极少字段的配置，模拟用户手工编辑
	if err := os.WriteFile(path, []byte(`{"panel_name":"x","listen":"127.0.0.1:9999"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir == "" || cfg.StatePath == "" || cfg.WebRoot == "" || len(cfg.AllowedRoots) == 0 {
		t.Fatalf("normalize did not fill paths: %+v", cfg)
	}
	if cfg.TLS.Mode != "selfsigned" && cfg.TLS.Mode != "off" {
		t.Fatalf("unexpected TLS mode after normalize: %q", cfg.TLS.Mode)
	}
}
