package quip

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RehmanaliMomin/womm/internal/config"
)

func TestTemplateDeterministic(t *testing.T) {
	f := Facts{Count: 3, Seed: "proj"}
	a, b := Template(ScanRisks, f), Template(ScanRisks, f)
	if a != b || !strings.Contains(a, "3") {
		t.Fatalf("template = %q / %q", a, b)
	}
	for s := range templates {
		if Template(s, f) == "" {
			t.Errorf("no template for %s", s)
		}
	}
}

func TestOffUsesTemplate(t *testing.T) {
	line, src := Line(context.Background(), config.AI{Provider: config.ProviderOff}, InitDone, Facts{Seed: "x"})
	if src != "built-in" || line == "" {
		t.Fatalf("%q %q", line, src)
	}
}

func TestSanitize(t *testing.T) {
	in := "  \"Hello \x1b[31mworld\x1b[0m\"\nsecond line"
	got := Sanitize(in)
	if strings.ContainsRune(got, '\x1b') || strings.Contains(got, "second") || strings.HasPrefix(got, "\"") {
		t.Fatalf("Sanitize = %q", got)
	}
	if long := Sanitize(strings.Repeat("a", 500)); len(long) != 200 {
		t.Fatalf("len = %d", len(long))
	}
}

func TestPromptContainsOnlyFacts(t *testing.T) {
	p := Prompt(ScanRisks, Facts{Count: 2, Tools: []string{"node 22.4.0", "jq"}, Seed: "secret-project-name"})
	if strings.Contains(p, "secret-project-name") {
		t.Fatal("seed (project name) must never reach a prompt")
	}
	if !strings.Contains(p, "node 22.4.0, jq") || !strings.Contains(p, "2 things") {
		t.Fatalf("prompt = %s", p)
	}
}

func TestOllama(t *testing.T) {
	var gotPrompt string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"llama3.2:latest"},{"name":"qwen3:8b"}]}`))
		case "/api/generate":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotPrompt, _ = body["prompt"].(string)
			if body["model"] != "qwen3:8b" {
				t.Errorf("model = %v", body["model"])
			}
			_, _ = w.Write([]byte(`{"response":"<think>hmm</think>Your laptop is load-bearing infrastructure.\nignored"}`))
		}
	}))
	defer srv.Close()
	cfg := config.AI{Provider: config.ProviderAuto, OllamaURL: srv.URL, OllamaModel: "qwen3"}
	line, src := Line(context.Background(), cfg, ScanRisks, Facts{Count: 1, Tools: []string{"jq"}, Seed: "p"})
	if line != "Your laptop is load-bearing infrastructure." || src != "ollama:qwen3:8b" {
		t.Fatalf("line=%q src=%q", line, src)
	}
	if !strings.Contains(gotPrompt, "jq") {
		t.Fatalf("prompt = %q", gotPrompt)
	}
}

func TestOllamaDownFallsBack(t *testing.T) {
	cfg := config.AI{Provider: config.ProviderAuto, OllamaURL: "http://127.0.0.1:1"}
	line, src := Line(context.Background(), cfg, DoctorPass, Facts{Seed: "p"})
	if src != "built-in" || line == "" {
		t.Fatalf("%q %q", line, src)
	}
}

func TestOllamaMustBeLocal(t *testing.T) {
	cfg := config.AI{Provider: config.ProviderOllama, OllamaURL: "http://example.com:11434"}
	if _, src := Line(context.Background(), cfg, DoctorPass, Facts{}); src != "built-in" {
		t.Fatal("non-local ollama URL must be refused")
	}
}

func TestOpenAIWithoutKeyFallsBack(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	cfg := config.Default().AI
	cfg.Provider = config.ProviderOpenAI
	if _, src := Line(context.Background(), cfg, DoctorPass, Facts{}); src != "built-in" {
		t.Fatal("expected fallback")
	}
}
