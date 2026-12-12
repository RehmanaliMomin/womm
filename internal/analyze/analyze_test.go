package analyze

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/RehmanaliMomin/womm/internal/detect"
	"github.com/RehmanaliMomin/womm/internal/probe"
	"github.com/RehmanaliMomin/womm/internal/spec"
)

func fixtureDir(name string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures", name)
}

// laptop is a developer machine with node 22, jq and envsubst, no postgres tools.
var laptop = probe.Fake{
	"node":     {Installed: true, Version: "22.4.0", Path: "/usr/local/bin/node"},
	"pnpm":     {Installed: true, Version: "9.1.0"},
	"make":     {Installed: true, Version: "3.81"},
	"jq":       {Installed: true, Version: "1.7.1"},
	"envsubst": {Installed: true, Version: "0.22.5"},
	"ffmpeg":   {Installed: true, Version: "7.0"},
	"protoc":   {Installed: true, Version: "25.1"},
}

func analyzeFixture(t *testing.T, name string, pr probe.Prober, sp *spec.Spec) *Report {
	t.Helper()
	p, err := detect.Detect(fixtureDir(name))
	if err != nil {
		t.Fatal(err)
	}
	return Analyze(context.Background(), p, pr, sp, Options{GOOS: "darwin"})
}

func tool(r *Report, name string) ToolCheck {
	for _, t := range r.Tools {
		if t.Tool == name {
			return t
		}
	}
	return ToolCheck{}
}

func command(r *Report, bin string) CommandCheck {
	for _, c := range r.Commands {
		if c.Bin == bin {
			return c
		}
	}
	return CommandCheck{}
}

func TestAnalyzeNodeApp(t *testing.T) {
	r := analyzeFixture(t, "node-app", laptop, nil)
	node := tool(r, "node")
	if node.Status != Mismatch || node.Found != "22.4.0" || node.Required != "18.17.0" {
		t.Errorf("node = %+v", node)
	}
	if node.Fix == "" {
		t.Error("mismatch should come with a fix")
	}
	if pn := tool(r, "pnpm"); pn.Status != Provided {
		t.Errorf("pnpm (corepack) = %+v", pn)
	}
	jq := command(r, "jq")
	if jq.Status != Undocumented || !jq.Installed {
		t.Errorf("jq = %+v", jq)
	}
	if ff := command(r, "ffmpeg"); ff.Status != Documented {
		t.Errorf("ffmpeg mentioned in README: %+v", ff)
	}
	if pc := command(r, "protoc"); pc.Status != Declared {
		t.Errorf("protoc installed in CI: %+v", pc)
	}
	psql := command(r, "psql")
	if psql.Installed || psql.Fix == "" {
		t.Errorf("psql = %+v", psql)
	}
	s := r.Summary
	if s.UndocumentedHere != 2 { // jq, envsubst
		t.Errorf("UndocumentedHere = %d", s.UndocumentedHere)
	}
	if s.Conflicts != 1 || s.EnvMissing != 3 || s.Mismatched != 1 {
		t.Errorf("summary = %+v", s)
	}
	// psql+createdb+dropdb+pg_isready count once, plus timeout
	if s.Missing != 2 {
		t.Errorf("Missing = %d", s.Missing)
	}
}

func TestDriftAndUnpinned(t *testing.T) {
	pr := probe.Fake{"node": {Installed: true, Version: "18.19.1"}, "pnpm": {Installed: true, Version: "8.15.4"}}
	r := analyzeFixture(t, "node-app", pr, nil)
	if n := tool(r, "node"); n.Status != Drift {
		t.Errorf("18.19.1 vs pin 18.17.0 should be drift: %+v", n)
	}
	r = analyzeFixture(t, "ruby-app", probe.Fake{"ruby": {Installed: true, Version: "3.2.2"}, "node": {Installed: true, Version: "20.1.0"}}, nil)
	if y := tool(r, "yarn"); y.Status != Missing {
		t.Errorf("yarn = %+v", y)
	}
	if b := tool(r, "bundler"); b.Status != Missing {
		t.Errorf("bundler = %+v", b)
	}
}

func TestBrokenTool(t *testing.T) {
	pr := probe.Fake{"jq": {Installed: true, Broken: true, Path: "/opt/homebrew/bin/jq"}}
	r := analyzeFixture(t, "node-app", pr, nil)
	jq := command(r, "jq")
	if jq.Installed || !jq.Broken || jq.Fix == "" {
		t.Errorf("broken jq = %+v", jq)
	}
}

func TestSpecOnlyTools(t *testing.T) {
	sp := &spec.Spec{Version: 1, Tools: []spec.Tool{{Name: "terraform"}, {Name: "mystery-cli", Bins: []string{"mystery-cli"}}}}
	r := analyzeFixture(t, "empty", probe.Fake{"terraform": {Installed: true, Version: "1.8.0"}}, sp)
	tf := command(r, "terraform")
	if tf.Status != Declared || !tf.Installed {
		t.Errorf("terraform = %+v", tf)
	}
	if m := command(r, "mystery-cli"); m.Installed {
		t.Errorf("mystery = %+v", m)
	}
	if r.Summary.MachineProblems() != 0 {
		// unknown tools are not counted as missing; terraform is present
		t.Errorf("problems = %d", r.Summary.MachineProblems())
	}
}

func TestSuggestVersion(t *testing.T) {
	cases := []struct {
		constraint string
		local      string
		want       string
	}{
		{"18.17.0", "22.4.0", "18.17.0"},
		{">=18", "22.4.0", "22.4"},
		{">=18", "16.0.0", "18"},
		{">=3.10,<3.13", "3.14.0", "3.10"},
		{"", "3.12.1", "3.12"},
		{"stable", "1.80.0", "1.80"},
	}
	for _, tc := range cases {
		var prim *detect.Requirement
		if tc.constraint != "" {
			prim = &detect.Requirement{Constraint: tc.constraint}
		}
		got := suggestVersion(nil, prim, probe.Result{Installed: true, Version: tc.local}, 1)
		if got != tc.want {
			t.Errorf("suggest(%q, %s) = %q, want %q", tc.constraint, tc.local, got, tc.want)
		}
	}
}

func TestSuggestPrefersWhatTheProjectRuns(t *testing.T) {
	n := &detect.ToolNeed{Tool: "java", Requirements: []detect.Requirement{
		{Constraint: ">=17", Strength: detect.Manifest},
		{Constraint: "17.0.9", Strength: detect.Hint},
	}}
	if got := suggestVersion(n, &n.Requirements[0], probe.Result{Installed: true, Version: "21.0.2"}, 1); got != "17" {
		t.Fatalf("got %q: CI/devcontainer's 17 should win over the laptop's 21", got)
	}
}

func TestToolNamesHaveNoPaths(t *testing.T) {
	r := analyzeFixture(t, "node-app", laptop, nil)
	for _, n := range r.ToolNames() {
		for _, bad := range []string{"/", "node-app", "WOMM_CANARY", "="} {
			if contains(n, bad) {
				t.Errorf("ToolNames leaks %q in %q", bad, n)
			}
		}
	}
}

func contains(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
