package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[ai]\nprovider = \"Anthropic\"\nanthropic_model = \"claude-haiku-5-5\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WOMM_CONFIG", path)
	t.Setenv("WOMM_AI", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AI.Provider != ProviderAnthropic || cfg.AI.OllamaURL != "http://localhost:11434" {
		t.Fatalf("cfg = %+v", cfg)
	}
	t.Setenv("WOMM_AI", "off")
	cfg, _ = Load()
	if cfg.AI.Provider != ProviderOff {
		t.Fatal("WOMM_AI override")
	}
}

func TestDefaultsWithoutFile(t *testing.T) {
	t.Setenv("WOMM_CONFIG", filepath.Join(t.TempDir(), "missing.toml"))
	t.Setenv("WOMM_AI", "")
	cfg, err := Load()
	if err != nil || cfg.AI.Provider != ProviderAuto || cfg.AI.AnthropicModel != "claude-haiku-5-5" {
		t.Fatalf("%v %+v", err, cfg)
	}
}

func TestBadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.toml")
	_ = os.WriteFile(path, []byte("[ai\n"), 0o600)
	t.Setenv("WOMM_CONFIG", path)
	if _, err := Load(); err == nil {
		t.Fatal("expected parse error")
	}
}
