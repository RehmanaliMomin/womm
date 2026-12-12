// Package quip produces womm's one-line commentary. Built-in templates are
// always available; a local Ollama model is used if it is running (provider
// "auto"); Anthropic or OpenAI only when explicitly configured.
//
// Privacy: the only facts ever placed in a prompt are the situation, a
// count, and detected tool names with versions. Never file contents,
// paths, environment values or project names.
package quip

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/RehmanaliMomin/womm/internal/config"
)

// Situation is what just happened.
type Situation string

// Situations.
const (
	ScanClean     Situation = "scan-clean"
	ScanRisks     Situation = "scan-risks"
	InitDone      Situation = "init-done"
	DoctorPass    Situation = "doctor-pass"
	DoctorFail    Situation = "doctor-fail"
	VerifyPass    Situation = "verify-pass"
	VerifyFail    Situation = "verify-fail"
	VerifySkipped Situation = "verify-skipped"
)

// Facts are the only data a model may see.
type Facts struct {
	Count int      // number of findings
	Tools []string // "node 22.4.0", "jq"
	Seed  string   // used only to pick a template deterministically; never sent
}

var templates = map[Situation][]string{
	ScanClean: {
		"Everything this project needs is written down. Suspiciously responsible.",
		"No undocumented dependencies found. Either you're a saint or your Makefile is empty.",
		"Works on your machine, and on paper. That's rarer than you'd think.",
	},
	ScanRisks: {
		"Found %d thing(s) that only work because of your machine. Your teammates found them the hard way.",
		"%d works-on-my-machine landmine(s) detected. Your laptop has been carrying this project.",
		"%d undocumented assumption(s). Somewhere, a new hire's first day just got longer.",
		"Your machine knows %d secret(s) this repo doesn't. Time to write them down.",
	},
	InitDone: {
		"Congratulations, it now works on everyone's machine. You have no more excuses.",
		"Your machine has been successfully cloned into a container. It's free real estate.",
		"Dev environment generated. \"Works on my machine\" is now a team-wide guarantee.",
	},
	DoctorPass: {
		"Your machine meets the spec. Whatever breaks next is genuinely your code.",
		"Clean bill of health. If it doesn't work now, it's a real bug. Sorry.",
		"All tools present and accounted for. Go forth and ship.",
	},
	DoctorFail: {
		"%d problem(s) between you and a working build. The fixes are listed above.",
		"Your machine and this project disagree on %d thing(s). The project is right.",
		"%d issue(s) found. On the bright side, now you know why it didn't work.",
	},
	VerifyPass: {
		"Certified Works On My Machine. And in a clean container. And therefore everywhere.",
		"It builds in a fresh container. The excuse has officially been retired.",
	},
	VerifyFail: {
		"It does not work in a clean container. So it never really worked on your machine either.",
		"The container disagrees with your laptop. The container is the impartial one.",
	},
	VerifySkipped: {
		"Docker isn't available, so we'll take your machine's word for it. This once.",
	},
}

// Template returns a built-in line, chosen deterministically from the seed.
func Template(s Situation, f Facts) string {
	ts := templates[s]
	if len(ts) == 0 {
		return ""
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(string(s) + f.Seed))
	t := ts[int(h.Sum32())%len(ts)]
	if strings.Contains(t, "%d") {
		return fmt.Sprintf(t, f.Count)
	}
	return t
}

// Line returns a quip and the name of its source ("built-in", "ollama:<model>",
// "anthropic:<model>", "openai:<model>"). It never fails: on any problem it
// falls back to a built-in template.
func Line(ctx context.Context, cfg config.AI, s Situation, f Facts) (string, string) {
	fallback := Template(s, f)
	var (
		line, src string
		err       error
	)
	switch cfg.Provider {
	case config.ProviderOff, "":
		return fallback, "built-in"
	case config.ProviderAuto:
		line, src, err = ollama(ctx, cfg, s, f)
	case config.ProviderOllama:
		line, src, err = ollama(ctx, cfg, s, f)
	case config.ProviderAnthropic:
		line, src, err = anthropicLine(ctx, cfg, s, f)
	case config.ProviderOpenAI:
		line, src, err = openaiLine(ctx, cfg, s, f)
	default:
		return fallback, "built-in"
	}
	if err != nil || line == "" {
		return fallback, "built-in"
	}
	return line, src
}

// Prompt builds the model prompt. Exported for tests that assert it never
// contains anything beyond names, versions and counts.
func Prompt(s Situation, f Facts) string {
	desc := map[Situation]string{
		ScanClean:     "the scan found no undocumented dependencies",
		ScanRisks:     fmt.Sprintf("the scan found %d things that only work because of this developer's machine", f.Count),
		InitDone:      "a reproducible devcontainer was just generated for the project",
		DoctorPass:    "a teammate's machine passed every environment check",
		DoctorFail:    fmt.Sprintf("a teammate's machine failed %d environment checks", f.Count),
		VerifyPass:    "the project built and passed tests inside a fresh container",
		VerifyFail:    "the project failed to build inside a fresh container",
		VerifySkipped: "the container check was skipped because Docker is not available",
	}[s]
	tools := "none"
	if len(f.Tools) > 0 {
		tools = strings.Join(f.Tools, ", ")
	}
	return "You write one-line jokes for womm, a CLI whose name means \"Works On My Machine\". " +
		"It turns \"works on my machine\" into \"works on every machine\". " +
		"Situation: " + desc + ". Tools involved: " + tools + ". " +
		"Reply with a single dry, good-natured sentence under 25 words. No emoji, no hashtags, no quotes."
}

// Sanitize keeps a model reply safe for a terminal: one line, printable
// characters only (no escape sequences), bounded length.
func Sanitize(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)
	s = strings.Trim(s, `"'`+"`* ")
	if len([]rune(s)) > 200 {
		s = string([]rune(s)[:200])
	}
	return s
}

var httpClient = &http.Client{}

func ollama(ctx context.Context, cfg config.AI, s Situation, f Facts) (string, string, error) {
	base := strings.TrimRight(cfg.OllamaURL, "/")
	if !isLocal(base) {
		return "", "", errors.New("ollama_url must point at this machine")
	}
	pctx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(pctx, http.MethodGet, base+"/api/tags", nil)
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	err = json.NewDecoder(resp.Body).Decode(&tags)
	_ = resp.Body.Close()
	if err != nil || len(tags.Models) == 0 {
		return "", "", errors.New("no ollama models")
	}
	model := tags.Models[0].Name
	for _, m := range tags.Models {
		if cfg.OllamaModel != "" && (m.Name == cfg.OllamaModel || strings.HasPrefix(m.Name, cfg.OllamaModel+":")) {
			model = m.Name
		}
	}
	body, _ := json.Marshal(map[string]any{
		"model": model, "prompt": Prompt(s, f), "stream": false,
		"options": map[string]any{"temperature": 0.9, "num_predict": 80},
	})
	gctx, cancel2 := context.WithTimeout(ctx, 12*time.Second)
	defer cancel2()
	req, _ = http.NewRequestWithContext(gctx, http.MethodPost, base+"/api/generate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err = httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Response string `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", "", err
	}
	return Sanitize(stripThink(out.Response)), "ollama:" + model, nil
}

// stripThink removes <think>...</think> blocks some local models emit.
func stripThink(s string) string {
	for {
		i := strings.Index(s, "<think>")
		j := strings.Index(s, "</think>")
		if i < 0 || j < i {
			return s
		}
		s = s[:i] + s[j+len("</think>"):]
	}
}

func isLocal(u string) bool {
	return strings.HasPrefix(u, "http://localhost") || strings.HasPrefix(u, "http://127.0.0.1") || strings.HasPrefix(u, "http://[::1]")
}

func anthropicLine(ctx context.Context, cfg config.AI, s Situation, f Facts) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	client := anthropic.NewClient(option.WithMaxRetries(1))
	resp, err := client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:        cfg.AnthropicModel,
		MaxTokens:    1024,
		OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(Prompt(s, f))),
		},
	})
	if err != nil {
		return "", "", err
	}
	if resp.StopReason == anthropic.StopReasonRefusal {
		return "", "", errors.New("refused")
	}
	for _, block := range resp.Content {
		if tb, ok := block.AsAny().(anthropic.TextBlock); ok && strings.TrimSpace(tb.Text) != "" {
			return Sanitize(tb.Text), "anthropic:" + cfg.AnthropicModel, nil
		}
	}
	return "", "", errors.New("empty response")
}

// openaiLine calls an OpenAI-compatible chat completions endpoint.
func openaiLine(ctx context.Context, cfg config.AI, s Situation, f Facts) (string, string, error) {
	key := os.Getenv("OPENAI_API_KEY")
	if key == "" {
		return "", "", errors.New("OPENAI_API_KEY not set")
	}
	body, _ := json.Marshal(map[string]any{
		"model":    cfg.OpenAIModel,
		"messages": []map[string]string{{"role": "user", "content": Prompt(s, f)}},
	})
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(cfg.OpenAIURL, "/")+"/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return "", "", fmt.Errorf("openai: HTTP %d", resp.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || len(out.Choices) == 0 {
		return "", "", errors.New("openai: bad response")
	}
	return Sanitize(out.Choices[0].Message.Content), "openai:" + cfg.OpenAIModel, nil
}
