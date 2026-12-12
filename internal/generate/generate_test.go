package generate

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/RehmanaliMomin/womm/internal/analyze"
	"github.com/RehmanaliMomin/womm/internal/detect"
	"github.com/RehmanaliMomin/womm/internal/probe"
	"github.com/RehmanaliMomin/womm/internal/spec"
)

// copyFixture copies a fixture into a temp dir so tests may write to it.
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

var laptop = probe.Fake{
	"node":     {Installed: true, Version: "22.4.0"},
	"pnpm":     {Installed: true, Version: "9.1.0"},
	"make":     {Installed: true, Version: "3.81"},
	"jq":       {Installed: true, Version: "1.7.1"},
	"envsubst": {Installed: true, Version: "0.22.5"},
	"ffmpeg":   {Installed: true, Version: "7.0"},
	"go":       {Installed: true, Version: "1.22.5"},
	"python":   {Installed: true, Version: "3.11.9"},
}

func plan(t *testing.T, dir string, opt Options) (*analyze.Report, map[string]string) {
	t.Helper()
	p, err := detect.Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := analyze.Analyze(context.Background(), p, laptop, nil, analyze.Options{GOOS: "linux"})
	files := map[string]string{}
	for _, f := range Plan(r, opt) {
		files[f.Path] = f.Content
	}
	return r, files
}

func devcontainerOf(t *testing.T, content string) map[string]any {
	t.Helper()
	var dc map[string]any
	if err := json.Unmarshal([]byte(detect.StripJSONC(content)), &dc); err != nil {
		t.Fatalf("devcontainer.json is not valid JSONC: %v\n%s", err, content)
	}
	return dc
}

func TestPlanNodeApp(t *testing.T) {
	dir := copyFixture(t, "node-app")
	_, files := plan(t, dir, Options{Mise: true, Nix: true, Version: "test"})
	dcText := files[".devcontainer/devcontainer.json"]
	dc := devcontainerOf(t, dcText)
	feats := dc["features"].(map[string]any)
	node := feats["ghcr.io/devcontainers/features/node:1"].(map[string]any)
	if node["version"] != "18.17.0" {
		t.Errorf("node feature version = %v (the project pin wins over the laptop)", node["version"])
	}
	onCreate := dc["onCreateCommand"].(string)
	for _, pkg := range []string{"jq", "gettext-base", "postgresql-client", "ffmpeg", "protobuf-compiler"} {
		if !strings.Contains(onCreate, pkg) {
			t.Errorf("onCreateCommand missing %s: %s", pkg, onCreate)
		}
	}
	if pc := dc["postCreateCommand"].(string); !strings.Contains(pc, "corepack enable") || !strings.Contains(pc, "pnpm install --frozen-lockfile") {
		t.Errorf("postCreateCommand = %s", pc)
	}
	if files[".devcontainer/docker-compose.yml"] == "" {
		t.Fatal("services need a compose file")
	}
	dcf := dc["dockerComposeFile"].([]any)
	if dcf[0] != "../docker-compose.yml" {
		t.Errorf("should merge the existing compose file: %v", dcf)
	}
	var compose map[string]any
	if err := yaml.Unmarshal([]byte(files[".devcontainer/docker-compose.yml"]), &compose); err != nil {
		t.Fatalf("compose is not YAML: %v", err)
	}
	svcs := compose["services"].(map[string]any)
	if _, ok := svcs["dev"]; !ok || len(svcs) != 1 {
		t.Errorf("existing compose already defines db/cache; only dev should be added: %v", svcs)
	}
	if !strings.Contains(files[".env.example"], "STRIPE_SECRET_KEY=\n") {
		t.Errorf(".env.example = %s", files[".env.example"])
	}
	if strings.Contains(strings.Join(mapValues(files), "\n"), "WOMM_CANARY") {
		t.Fatal("a value from .env leaked into generated files")
	}
	if !strings.Contains(files["mise.toml"], `node = "18.17.0"`) || !strings.Contains(files["mise.toml"], `jq = "1.7.1"`) {
		t.Errorf("mise.toml = %s", files["mise.toml"])
	}
	if !strings.Contains(files["flake.nix"], "nodejs_18") {
		t.Errorf("flake.nix = %s", files["flake.nix"])
	}
	var sp spec.Spec
	if err := json.Unmarshal([]byte(files["womm.json"]), &sp); err != nil {
		t.Fatal(err)
	}
	if sp.Test != "make test" || len(sp.Env) != 5 || len(sp.Services) != 2 {
		t.Errorf("spec = %+v", sp)
	}
}

func mapValues(m map[string]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func TestPlanInferredServices(t *testing.T) {
	dir := copyFixture(t, "go-svc")
	_, files := plan(t, dir, Options{})
	dc := devcontainerOf(t, files[".devcontainer/devcontainer.json"])
	if dc["dockerComposeFile"].([]any)[0] != "docker-compose.yml" {
		t.Errorf("no existing compose: %v", dc["dockerComposeFile"])
	}
	var compose struct {
		Services map[string]struct {
			Image       string            `yaml:"image"`
			Environment map[string]string `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(files[".devcontainer/docker-compose.yml"]), &compose); err != nil {
		t.Fatal(err)
	}
	if compose.Services["postgres"].Image == "" || compose.Services["redis"].Image == "" {
		t.Errorf("compose services = %+v", compose.Services)
	}
	if compose.Services["postgres"].Environment["POSTGRES_PASSWORD"] == "" {
		t.Error("postgres needs a local password to start")
	}
	go1 := dc["features"].(map[string]any)["ghcr.io/devcontainers/features/go:1"].(map[string]any)
	if go1["version"] != "1.22.3" {
		t.Errorf("go version = %v", go1["version"])
	}
	if oc := dc["onCreateCommand"].(string); !strings.Contains(oc, "go install github.com/golangci/golangci-lint") {
		t.Errorf("golangci-lint install missing: %s", oc)
	}
	if _, ok := files[".env.example"]; !ok {
		t.Error("should create .env.example when none exists")
	}
}

func TestPlanNoServicesUsesImage(t *testing.T) {
	dir := copyFixture(t, "rust-cli")
	_, files := plan(t, dir, Options{})
	dc := devcontainerOf(t, files[".devcontainer/devcontainer.json"])
	if dc["image"] != BaseImage {
		t.Errorf("image = %v", dc["image"])
	}
	if _, ok := files[".devcontainer/docker-compose.yml"]; ok {
		t.Error("no services, no compose")
	}
	oc, _ := dc["onCreateCommand"].(string)
	if !strings.Contains(oc, "cargo install --locked cargo-nextest") {
		t.Errorf("onCreate = %s", oc)
	}
}

func TestApplyNeverOverwritesWithoutForce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := []File{{Path: "a.txt", Content: "womm's\n"}, {Path: "sub/b.txt", Content: "new\n"}}
	outs, err := Apply(dir, files, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if outs[0].Action != Conflict || !strings.Contains(outs[0].Diff, "-mine") || !strings.Contains(outs[0].Diff, "+womm's") {
		t.Errorf("outcome = %+v", outs[0])
	}
	if b, _ := os.ReadFile(path); string(b) != "mine\n" {
		t.Fatal("file overwritten without --force")
	}
	if outs[1].Action != Create {
		t.Errorf("b = %+v", outs[1])
	}
	outs, _ = Apply(dir, files, true, false)
	if outs[0].Action != Update || outs[1].Action != Unchanged {
		t.Errorf("force outcomes = %+v", outs)
	}
	if b, _ := os.ReadFile(path); string(b) != "womm's\n" {
		t.Fatal("--force did not write")
	}
	if _, err := Apply(dir, []File{{Path: "../escape", Content: "x"}}, true, false); err == nil {
		t.Fatal("path traversal must be refused")
	}
}

func TestApplyDryRun(t *testing.T) {
	dir := t.TempDir()
	outs, err := Apply(dir, []File{{Path: "x/y.txt", Content: "hi"}}, false, true)
	if err != nil || outs[0].Action != Create {
		t.Fatalf("%v %+v", err, outs)
	}
	if _, err := os.Stat(filepath.Join(dir, "x", "y.txt")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote a file")
	}
}

func TestUnifiedDiff(t *testing.T) {
	a := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n"
	b := "1\n2\n3\nfour\n5\n6\n7\n8\n9\n10\n11\n"
	d := UnifiedDiff("f", a, b)
	for _, want := range []string{"--- a/f", "+++ b/f", "-4", "+four", "+11", "@@ -1,"} {
		if !strings.Contains(d, want) {
			t.Errorf("diff missing %q:\n%s", want, d)
		}
	}
	if UnifiedDiff("f", a, a) != "" {
		t.Error("identical texts must produce no diff")
	}
}
