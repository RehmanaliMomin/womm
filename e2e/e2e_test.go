// Package e2e builds the real womm binary and runs it against copies of the
// synthetic fixtures on this machine. Assertions avoid depending on which
// tools happen to be installed here.
package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var bin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "womm-e2e")
	if err != nil {
		panic(err)
	}
	bin = filepath.Join(dir, "womm")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "../cmd/womm")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		panic("building womm: " + err.Error())
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	src, _ := filepath.Abs(filepath.Join("..", "testdata", "fixtures", name))
	dst := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("cp", "-R", src, dst).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	return dst
}

func womm(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "WOMM_AI=off", "NO_COLOR=1", "WOMM_CONFIG="+filepath.Join(t.TempDir(), "none.toml"))
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "WOMM_CANARY") {
		t.Fatalf("womm printed a value from .env:\n%s", out.String())
	}
	return code, out.String()
}

func TestBinaryLifecycle(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	for _, name := range []string{"node-app", "go-svc", "python-api", "ruby-app", "java-gradle", "rust-cli", "empty"} {
		t.Run(name, func(t *testing.T) {
			dir := fixture(t, name)
			code, out := womm(t, dir, "--json")
			if code != 0 {
				t.Fatalf("scan exit %d\n%s", code, out)
			}
			var rep map[string]any
			if err := json.Unmarshal([]byte(out), &rep); err != nil {
				t.Fatalf("scan --json is not JSON: %v\n%s", err, out)
			}
			code, out = womm(t, dir, "init", "--force")
			if code != 0 {
				t.Fatalf("init exit %d\n%s", code, out)
			}
			if _, err := os.Stat(filepath.Join(dir, ".devcontainer", "devcontainer.json")); err != nil {
				t.Fatal("no devcontainer written")
			}
			if _, err := os.Stat(filepath.Join(dir, "womm.json")); err != nil {
				t.Fatal("no womm.json written")
			}
			// idempotent: a second init changes nothing
			_, out = womm(t, dir, "init")
			if strings.Contains(out, "exists, differs") {
				t.Fatalf("second init is not a no-op:\n%s", out)
			}
			code, out = womm(t, dir, "doctor", "--no-services", "--json")
			if code != 0 && code != 1 {
				t.Fatalf("doctor exit %d\n%s", code, out)
			}
			if err := json.Unmarshal([]byte(out), &rep); err != nil {
				t.Fatalf("doctor --json: %v\n%s", err, out)
			}
		})
	}
}
