package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/RehmanaliMomin/womm/internal/probe"
)

func TestMain(m *testing.M) {
	// never talk to a local Ollama or a cloud model from tests
	_ = os.Setenv("WOMM_AI", "off")
	_ = os.Setenv("WOMM_CONFIG", filepath.Join(os.TempDir(), "womm-test-no-config.toml"))
	os.Exit(m.Run())
}

func copyFixture(t *testing.T, name string) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	src := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures", name)
	dst := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("cp", "-R", src, dst).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	return dst
}

type fakeRunner struct{ docker bool }

func (f fakeRunner) Run(context.Context, string, io.Writer, string, ...string) error { return nil }
func (f fakeRunner) LookPath(name string) bool                                       { return f.docker && name == "docker" }

// laptop has what the node-app author has: everything except the postgres client tools.
var laptop = probe.Fake{
	"node":     {Installed: true, Version: "18.17.0"},
	"pnpm":     {Installed: true, Version: "8.15.4"},
	"make":     {Installed: true, Version: "3.81"},
	"jq":       {Installed: true, Version: "1.7.1"},
	"envsubst": {Installed: true, Version: "0.22.5"},
	"ffmpeg":   {Installed: true, Version: "7.0"},
	"protoc":   {Installed: true, Version: "25.1"},
	"timeout":  {Installed: true, Version: "9.4"},
}

func withPsql() probe.Fake {
	f := probe.Fake{}
	for k, v := range laptop {
		f[k] = v
	}
	f["psql"] = probe.Result{Installed: true, Version: "16.1"}
	return f
}

func run(t *testing.T, pr probe.Prober, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, Env{
		Stdout: &out, Stderr: &errb,
		Prober: func(string) probe.Prober { return pr },
		Runner: fakeRunner{}, GOOS: "linux",
	})
	if strings.Contains(out.String()+errb.String(), "WOMM_CANARY") {
		t.Fatalf("womm printed a value from .env!\n%s", out.String())
	}
	return code, out.String(), errb.String()
}

func TestScanText(t *testing.T) {
	dir := copyFixture(t, "node-app")
	code, out, _ := run(t, laptop, "scan", dir, "--no-color")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"TOOLCHAIN", "WORKS ON YOUR MACHINE ONLY", "jq", "Makefile:9", "STRIPE_SECRET_KEY", "Verdict:", "womm init", "PostgreSQL"} {
		if !strings.Contains(out, want) {
			t.Errorf("scan output missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b[") {
		t.Error("--no-color output contains ANSI escapes")
	}
}

func TestScanJSONAndStrict(t *testing.T) {
	dir := copyFixture(t, "node-app")
	code, out, _ := run(t, laptop, dir, "--json", "--strict")
	if code != ExitProblems {
		t.Fatalf("--strict with risks should exit 1, got %d", code)
	}
	var rep struct {
		Tools    []map[string]any `json:"tools"`
		Commands []map[string]any `json:"commands"`
		Summary  map[string]int   `json:"summary"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if rep.Summary["undocumentedInstalledHere"] != 3 || rep.Summary["envMissingFromExample"] != 3 {
		t.Errorf("summary = %v", rep.Summary)
	}
	empty := copyFixture(t, "empty")
	if code, _, _ := run(t, laptop, "scan", empty, "--strict", "-q"); code != 0 {
		t.Fatalf("empty project should pass --strict, got %d", code)
	}
}

func TestInitDoctorLifecycle(t *testing.T) {
	dir := copyFixture(t, "node-app")
	code, out, _ := run(t, laptop, "init", dir, "--no-color", "--mise")
	if code != 0 {
		t.Fatalf("init exit %d\n%s", code, out)
	}
	for _, f := range []string{".devcontainer/devcontainer.json", ".devcontainer/docker-compose.yml", "womm.json", "mise.toml"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s not written: %v", f, err)
		}
	}
	if !strings.Contains(out, "exists, differs") || !strings.Contains(out, "+STRIPE_SECRET_KEY=") {
		t.Errorf("existing .env.example must be diffed, not overwritten:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".env.example")); strings.Contains(string(b), "STRIPE") {
		t.Fatal(".env.example changed without --force")
	}
	if !strings.Contains(out, "img.shields.io") {
		t.Error("init should offer the badge")
	}
	// second run: everything unchanged except the pending .env.example
	_, out, _ = run(t, laptop, "init", dir, "--no-color", "--mise")
	if strings.Count(out, "unchanged") != 4 {
		t.Errorf("re-running init should be idempotent:\n%s", out)
	}
	run(t, laptop, "init", dir, "--force", "-q")
	if b, _ := os.ReadFile(filepath.Join(dir, ".env.example")); !strings.Contains(string(b), "STRIPE_SECRET_KEY=\n") {
		t.Fatal("--force should update .env.example")
	}

	// a teammate without psql: doctor fails with a fix
	code, out, _ = run(t, laptop, "doctor", dir, "--no-color", "--no-services")
	if code != ExitProblems || !strings.Contains(out, "postgresql-client") || !strings.Contains(out, "womm.json") {
		t.Fatalf("doctor exit %d\n%s", code, out)
	}
	// a fully equipped teammate passes
	code, out, _ = run(t, withPsql(), "doctor", dir, "--no-color", "--no-services")
	if code != 0 || !strings.Contains(out, "has everything") {
		t.Fatalf("doctor should pass, exit %d\n%s", code, out)
	}
	// after init, previously undocumented tools are declared (womm.json / devcontainer)
	_, out, _ = run(t, withPsql(), "scan", dir, "--json")
	var rep struct {
		Summary map[string]int `json:"summary"`
	}
	_ = json.Unmarshal([]byte(out), &rep)
	if rep.Summary["undocumentedInstalledHere"] != 0 || rep.Summary["envMissingFromExample"] != 0 {
		t.Errorf("after init the risks should be gone: %v", rep.Summary)
	}
}

func TestDryRun(t *testing.T) {
	dir := copyFixture(t, "go-svc")
	_, out, _ := run(t, laptop, "init", dir, "--dry-run", "--no-color")
	if !strings.Contains(out, "would create") {
		t.Fatalf("%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".devcontainer")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote files")
	}
}

func TestVerifySkipsWithoutDocker(t *testing.T) {
	dir := copyFixture(t, "node-app")
	code, out, _ := run(t, laptop, "verify", dir, "--no-color")
	if code != 0 || !strings.Contains(out, "SKIP") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if code, _, _ := run(t, laptop, "verify", dir, "--require-docker", "-q"); code != ExitProblems {
		t.Fatalf("--require-docker should fail without docker, got %d", code)
	}
	code, out, _ = run(t, laptop, "verify", dir, "--json")
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil || res["status"] != "skipped" || code != 0 {
		t.Fatalf("%v %v %s", err, code, out)
	}
}

func TestBadgeAndVersion(t *testing.T) {
	_, out, _ := run(t, laptop, "badge")
	if !strings.Contains(out, "img.shields.io/badge/certified") {
		t.Fatal(out)
	}
	svg := filepath.Join(t.TempDir(), "b.svg")
	_, out, _ = run(t, laptop, "badge", "--style", "classic", "--svg", svg)
	if b, err := os.ReadFile(svg); err != nil || !strings.Contains(string(b), "<svg") || !strings.Contains(out, "b.svg") {
		t.Fatalf("%v %s", err, out)
	}
	_, out, _ = run(t, laptop, "version")
	if !strings.HasPrefix(out, "womm ") {
		t.Fatal(out)
	}
	_, out, _ = run(t, laptop, "--help")
	if !strings.Contains(out, "womm doctor") {
		t.Fatal(out)
	}
}

func TestUsageErrors(t *testing.T) {
	if code, _, errOut := run(t, laptop, "scan", "--bogus"); code != ExitUsage || !strings.Contains(errOut, "bogus") {
		t.Fatalf("exit %d %s", code, errOut)
	}
	if code, _, _ := run(t, laptop, "scan", "/no/such/dir"); code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	if code, _, _ := run(t, laptop, "scan", "a", "b"); code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
}
