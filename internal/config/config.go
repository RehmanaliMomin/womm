// Package config loads womm's optional user configuration from
// $WOMM_CONFIG, $XDG_CONFIG_HOME/womm/config.toml or ~/.config/womm/config.toml.
// Everything works without it; it only controls the AI garnish.
package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// AI providers.
const (
	ProviderOff       = "off"
	ProviderAuto      = "auto" // local Ollama if it is running, else built-in lines
	ProviderOllama    = "ollama"
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"
)

// Config is the user configuration.
type Config struct {
	AI AI `toml:"ai"`
}

// AI configures the optional witty-line generator. Cloud providers are
// only used when explicitly selected here (or via WOMM_AI). Only tool names
// and versions are ever sent: never file contents, paths or env values.
type AI struct {
	Provider       string `toml:"provider"`
	OllamaURL      string `toml:"ollama_url"`
	OllamaModel    string `toml:"ollama_model"`
	AnthropicModel string `toml:"anthropic_model"`
	OpenAIModel    string `toml:"openai_model"`
	OpenAIURL      string `toml:"openai_url"`
}

// Default returns the built-in defaults.
func Default() Config {
	return Config{AI: AI{
		Provider:       ProviderAuto,
		OllamaURL:      "http://localhost:11434",
		AnthropicModel: "claude-haiku-5-5",
		OpenAIModel:    "gpt-6-luna",
		OpenAIURL:      "https://api.openai.com/v1",
	}}
}

// Path returns the config file location.
func Path() string {
	if p := os.Getenv("WOMM_CONFIG"); p != "" {
		return p
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "womm", "config.toml")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "womm", "config.toml")
}

// Load reads the config file (if any) over the defaults, then applies the
// WOMM_AI environment override.
func Load() (Config, error) {
	cfg := Default()
	if p := Path(); p != "" {
		var file Config
		_, err := toml.DecodeFile(p, &file)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return cfg, err
		default:
			merge(&cfg.AI, file.AI)
		}
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("WOMM_AI"))); v != "" {
		cfg.AI.Provider = v
	}
	return cfg, nil
}

func merge(dst *AI, src AI) {
	if src.Provider != "" {
		dst.Provider = strings.ToLower(src.Provider)
	}
	if src.OllamaURL != "" {
		dst.OllamaURL = src.OllamaURL
	}
	if src.OllamaModel != "" {
		dst.OllamaModel = src.OllamaModel
	}
	if src.AnthropicModel != "" {
		dst.AnthropicModel = src.AnthropicModel
	}
	if src.OpenAIModel != "" {
		dst.OpenAIModel = src.OpenAIModel
	}
	if src.OpenAIURL != "" {
		dst.OpenAIURL = src.OpenAIURL
	}
}
