package catalog

import (
	"strings"
	"testing"
)

func TestLookups(t *testing.T) {
	if ByBin("psql").Name != "psql" || ByBin("pg_dump").Name != "psql" {
		t.Fatal("psql bins")
	}
	if ByBin("python3").Name != "python" || ByBin("cargo").Name != "rust" {
		t.Fatal("runtime bins")
	}
	for in, want := range map[string]string{"nodejs": "node", "golang": "go", "temurin": "java", "protobuf": "protoc", "NODE": "node"} {
		if got := Canonical(in); got != want {
			t.Errorf("Canonical(%s) = %s", in, got)
		}
	}
	for _, tool := range All() {
		if len(tool.Bins) == 0 {
			t.Errorf("%s has no bins", tool.Name)
		}
		if tool.Feature != "" && !strings.HasPrefix(tool.Feature, "ghcr.io/devcontainers/features/") {
			t.Errorf("%s: only official features are used, got %s", tool.Name, tool.Feature)
		}
	}
}

func TestPackageToBins(t *testing.T) {
	cases := map[string]string{
		"protobuf-compiler": "protoc",
		"jq=1.6-2":          "jq",
		"postgresql-client": "psql",
		"gettext-base":      "envsubst",
		"ffmpeg":            "ffmpeg",
		"libpq":             "psql",
	}
	for pkg, bin := range cases {
		got := PackageToBins(pkg)
		if !contains(got, bin) {
			t.Errorf("PackageToBins(%s) = %v, want %s", pkg, got, bin)
		}
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func TestInstallHint(t *testing.T) {
	if h := InstallHint("node", "18.17.0", "darwin"); !strings.Contains(h, "mise use node@18.17.0") || !strings.Contains(h, "brew install node@18") {
		t.Errorf("node hint = %s", h)
	}
	if h := InstallHint("jq", "", "linux"); h != "sudo apt-get install -y jq" {
		t.Errorf("jq hint = %s", h)
	}
	if h := InstallHint("psql", "", "darwin"); !strings.Contains(h, "brew link --force libpq") {
		t.Errorf("psql hint = %s", h)
	}
	if h := InstallHint("mockgen", "", "darwin"); !strings.HasPrefix(h, "go install go.uber.org/mock/mockgen@latest") {
		t.Errorf("mockgen hint = %s", h)
	}
	if InstallHint("definitely-unknown", "", "linux") != "" {
		t.Error("unknown tool should have no hint")
	}
}

func TestBaseline(t *testing.T) {
	for _, b := range []string{"echo", "cd", "export"} {
		if !IsShellWord(b) {
			t.Errorf("%s is a shell word", b)
		}
	}
	for _, b := range []string{"git", "curl", "sed", "awk"} {
		if !IsBaseline(b) {
			t.Errorf("%s is baseline", b)
		}
	}
	for _, b := range []string{"jq", "timeout", "envsubst", "wget", "sha256sum"} {
		if IsBaseline(b) {
			t.Errorf("%s is not everywhere (macOS lacks it)", b)
		}
	}
	if !IsCargoBuiltin("build") || IsCargoBuiltin("nextest") {
		t.Error("cargo builtins")
	}
	if b := NPMBins("typescript"); !contains(b, "tsc") {
		t.Error("typescript -> tsc")
	}
	if b := NPMBins("@scope/thing"); b[0] != "thing" {
		t.Error("scoped default bin")
	}
}
