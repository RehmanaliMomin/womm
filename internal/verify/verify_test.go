package verify

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RehmanaliMomin/womm/internal/analyze"
)

type call struct {
	name string
	args []string
}

type fakeRunner struct {
	have  map[string]bool
	fail  map[string]bool // keyed by "name subcommand"
	calls []call
	out   map[string]string
}

func (f *fakeRunner) Run(_ context.Context, _ string, out io.Writer, name string, args ...string) error {
	f.calls = append(f.calls, call{name, args})
	key := name
	if len(args) > 0 {
		key += " " + args[0]
	}
	if s, ok := f.out[key]; ok {
		_, _ = io.WriteString(out, s)
	}
	if f.fail[key] {
		return errors.New("exit status 1")
	}
	return nil
}

func (f *fakeRunner) LookPath(name string) bool { return f.have[name] }

func report(t *testing.T, withDevcontainer bool) *analyze.Report {
	dir := t.TempDir()
	if withDevcontainer {
		_ = os.MkdirAll(filepath.Join(dir, ".devcontainer"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, ".devcontainer", "devcontainer.json"), []byte("{}"), 0o644)
	}
	return &analyze.Report{
		Root:   dir,
		Stacks: []string{"node"},
		Tools:  []analyze.ToolCheck{{Tool: "node", Suggested: "18.17.0"}},
		Setup:  []string{"npm ci"},
		Test:   []string{"npm test"},
	}
}

func TestSkipWithoutDocker(t *testing.T) {
	res := Run(context.Background(), report(t, false), Options{Runner: &fakeRunner{have: map[string]bool{}}})
	if res.Status != Skipped || !strings.Contains(res.Reason, "docker") {
		t.Fatalf("%+v", res)
	}
	r := &fakeRunner{have: map[string]bool{"docker": true}, fail: map[string]bool{"docker info": true}}
	res = Run(context.Background(), report(t, false), Options{Runner: r})
	if res.Status != Skipped || !strings.Contains(res.Reason, "daemon") {
		t.Fatalf("%+v", res)
	}
}

func TestNoCommandSkips(t *testing.T) {
	rep := report(t, false)
	rep.Test = nil
	res := Run(context.Background(), rep, Options{Runner: &fakeRunner{have: map[string]bool{"docker": true}}})
	if res.Status != Skipped || !strings.Contains(res.Reason, "--cmd") {
		t.Fatalf("%+v", res)
	}
}

func TestDockerFallback(t *testing.T) {
	r := &fakeRunner{have: map[string]bool{"docker": true}, out: map[string]string{"docker run": "ok 12 tests\n"}}
	rep := report(t, true)
	res := Run(context.Background(), rep, Options{Runner: r})
	if res.Status != Passed || res.Image != "node:18" || !strings.Contains(res.Reason, "devcontainer CLI not found") {
		t.Fatalf("%+v", res)
	}
	last := r.calls[len(r.calls)-1]
	joined := strings.Join(last.args, " ")
	if !strings.Contains(joined, rep.Root+":/src:ro") || !strings.Contains(joined, "npm ci && npm test") {
		t.Fatalf("docker args = %s", joined)
	}
	if len(res.Tail) == 0 || res.Tail[0] != "ok 12 tests" {
		t.Fatalf("tail = %v", res.Tail)
	}
}

func TestDevcontainerCLI(t *testing.T) {
	r := &fakeRunner{
		have: map[string]bool{"docker": true, "devcontainer": true},
		out:  map[string]string{"devcontainer up": "building...\n{\"outcome\":\"success\",\"containerId\":\"abc123\"}\n"},
	}
	res := Run(context.Background(), report(t, true), Options{Runner: r, Cmd: "make test"})
	if res.Status != Passed || res.Method != "devcontainer CLI" || res.Command != "make test" {
		t.Fatalf("%+v", res)
	}
	var sawExec, sawRm bool
	for _, c := range r.calls {
		if c.name == "devcontainer" && c.args[0] == "exec" && c.args[len(c.args)-1] == "make test" {
			sawExec = true
		}
		if c.name == "docker" && c.args[0] == "rm" && c.args[2] == "abc123" {
			sawRm = true
		}
	}
	if !sawExec || !sawRm {
		t.Fatalf("calls = %+v", r.calls)
	}
}

func TestDevcontainerFailure(t *testing.T) {
	r := &fakeRunner{have: map[string]bool{"docker": true, "devcontainer": true}, fail: map[string]bool{"devcontainer exec": true}}
	res := Run(context.Background(), report(t, true), Options{Runner: r})
	if res.Status != Failed {
		t.Fatalf("%+v", res)
	}
}

func TestFallbackImages(t *testing.T) {
	cases := map[string]string{"go": "golang:1.22", "python": "python:3.11", "java": "eclipse-temurin:17-jdk", "zzz": "mcr.microsoft.com/devcontainers/base:ubuntu"}
	versions := map[string]string{"go": "1.22.3", "python": "3.11", "java": "17"}
	for stack, want := range cases {
		rep := &analyze.Report{Stacks: []string{stack}, Tools: []analyze.ToolCheck{{Tool: stack, Suggested: versions[stack]}}}
		if got := fallbackImage(rep); got != want {
			t.Errorf("%s: %s want %s", stack, got, want)
		}
	}
}
