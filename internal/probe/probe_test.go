package probe

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestExtractVersion(t *testing.T) {
	cases := []struct{ tool, out, want string }{
		{"node", "v26.15.0\n", "26.15.0"},
		{"go", "go version go1.22.3 darwin/arm64", "1.22.3"},
		{"java", `openjdk version "17.0.2" 2022-01-18`, "17.0.2"},
		{"java", `java version "1.8.0_292"`, "8"},
		{"python", "Python 3.12.1", "3.12.1"},
		{"jq", "jq-1.7.1", "1.7.1"},
		{"psql", "psql (PostgreSQL) 16.1", "16.1"},
		{"gradle", "\n------\nGradle 8.5\n------\nKotlin: 1.9.20", "8.5"},
		{"maven", "Apache Maven 3.9.5 (57804ffe)\nJava version: 17", "3.9.5"},
	}
	for _, tc := range cases {
		if got := extractVersion(tc.tool, tc.out); got != tc.want {
			t.Errorf("extractVersion(%s, %q) = %q want %q", tc.tool, tc.out, got, tc.want)
		}
	}
}

// writeTool creates a fake executable on a private PATH.
func writeTool(t *testing.T, dir, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestMachineProbe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	bin := t.TempDir()
	writeTool(t, bin, "jq", "echo jq-1.7.1")
	writeTool(t, bin, "protoc", "echo 'dyld: Library not loaded' >&2; exit 134")
	writeTool(t, bin, "mystery", "echo should never run; touch "+filepath.Join(bin, "ran"))
	t.Setenv("PATH", bin)
	m := NewMachine(t.TempDir())
	ctx := context.Background()
	if r := m.Bin(ctx, "jq"); !r.Installed || r.Version != "1.7.1" {
		t.Errorf("jq = %+v", r)
	}
	if r := m.Bin(ctx, "protoc"); !r.Installed || !r.Broken || r.Version != "" {
		t.Errorf("broken protoc = %+v", r)
	}
	if r := m.Bin(ctx, "mystery"); !r.Installed || r.Version != "" {
		t.Errorf("mystery = %+v", r)
	}
	if _, err := os.Stat(filepath.Join(bin, "ran")); err == nil {
		t.Fatal("unknown executables must never be executed")
	}
	if r := m.Tool(ctx, "node"); r.Installed {
		t.Errorf("node should be missing: %+v", r)
	}
	tools, bins := ProbeAll(ctx, m, []string{"jq", "node"}, []string{"protoc"})
	if !tools["jq"].Installed || tools["node"].Installed || !bins["protoc"].Broken {
		t.Errorf("ProbeAll = %+v %+v", tools, bins)
	}
}

func TestFake(t *testing.T) {
	f := Fake{"python": {Installed: true, Version: "3.11.2"}}
	if r := f.Bin(context.Background(), "python3"); !r.Installed {
		t.Error("bin lookup should fall back to tool")
	}
	if r := f.Tool(context.Background(), "go"); r.Installed {
		t.Error("absent tool")
	}
}
