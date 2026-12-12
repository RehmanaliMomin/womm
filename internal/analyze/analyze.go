// Package analyze compares what a project needs (from detect and womm.json)
// with what the current machine has (from probe).
package analyze

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/RehmanaliMomin/womm/internal/catalog"
	"github.com/RehmanaliMomin/womm/internal/detect"
	"github.com/RehmanaliMomin/womm/internal/probe"
	"github.com/RehmanaliMomin/womm/internal/spec"
	"github.com/RehmanaliMomin/womm/internal/version"
)

// Status of a toolchain check.
type Status string

// Toolchain statuses.
const (
	OK        Status = "ok"
	Drift     Status = "drift"     // close enough to work, not what the project pins
	Mismatch  Status = "mismatch"  // violates the requirement
	Missing   Status = "missing"   // not installed
	Unpinned  Status = "unpinned"  // needed, but no version declared anywhere
	Unchecked Status = "unchecked" // requirement not machine-checkable (stable, lts/*)
	Provided  Status = "provided"  // not needed globally (wrapper, corepack, rustup)
)

// ToolCheck is one toolchain row.
type ToolCheck struct {
	Tool      string   `json:"tool"`
	Required  string   `json:"required,omitempty"`
	Source    string   `json:"source,omitempty"`
	Found     string   `json:"found,omitempty"`
	Path      string   `json:"path,omitempty"`
	Status    Status   `json:"status"`
	Detail    string   `json:"detail,omitempty"`
	Conflicts []string `json:"conflicts,omitempty"`
	Fix       string   `json:"fix,omitempty"`
	// Suggested is the concrete version womm would pin when generating.
	Suggested string `json:"suggested,omitempty"`
}

// DepStatus says how well an external command is documented.
type DepStatus string

// Command documentation statuses.
const (
	Declared     DepStatus = "declared"     // machine-readable: installed by CI/Dockerfile/Brewfile/mise/devcontainer/womm.json
	Documented   DepStatus = "documented"   // mentioned in README/CONTRIBUTING prose only
	Undocumented DepStatus = "undocumented" // nowhere
)

// CommandCheck is an external executable the project invokes.
type CommandCheck struct {
	Bin          string    `json:"bin"`
	Tool         string    `json:"tool,omitempty"`
	UsedAt       []string  `json:"usedAt"`
	Contexts     []string  `json:"contexts,omitempty"`
	DeclaredAt   []string  `json:"declaredAt,omitempty"`
	DocumentedAt []string  `json:"documentedAt,omitempty"`
	Status       DepStatus `json:"status"`
	Installed    bool      `json:"installed"`
	Found        string    `json:"found,omitempty"`
	Known        bool      `json:"known"`
	CIOnly       bool      `json:"ciOnly,omitempty"`
	Broken       bool      `json:"broken,omitempty"`
	Optional     bool      `json:"optional,omitempty"`
	MacMissing   bool      `json:"macMissing,omitempty"`
	Fix          string    `json:"fix,omitempty"`
}

// Key groups executables of the same tool (psql, createdb, pg_dump...).
func (c CommandCheck) Key() string {
	if c.Tool != "" {
		return c.Tool
	}
	return c.Bin
}

// ServiceCheck is a backing service, optionally with a reachability probe.
type ServiceCheck struct {
	Kind string `json:"kind"`
	// Host is the hostname inside the devcontainer network (the compose
	// service name).
	Host       string   `json:"host"`
	Name       string   `json:"name"`
	Image      string   `json:"image,omitempty"`
	Port       int      `json:"port,omitempty"`
	Evidence   []string `json:"evidence"`
	InCompose  bool     `json:"inCompose"`
	Confidence string   `json:"confidence"`
	Reachable  *bool    `json:"reachable,omitempty"`
}

// EnvName is an environment variable name and where it is read.
type EnvName struct {
	Name string `json:"name"`
	At   string `json:"at"`
}

// EnvCheck summarises env var names (never values).
type EnvCheck struct {
	Used       int       `json:"used"`
	Documented int       `json:"documented"`
	Missing    []EnvName `json:"missingFromExample"`
	// Optional are undocumented names that always have a default in code.
	Optional    []EnvName `json:"optionalUndocumented,omitempty"`
	ExampleFile string    `json:"exampleFile,omitempty"`
	DotEnv      []string  `json:"dotEnvFiles,omitempty"`
}

// Report is the full analysis.
type Report struct {
	Root     string          `json:"root"`
	Name     string          `json:"name"`
	Stacks   []string        `json:"stacks"`
	Tools    []ToolCheck     `json:"tools"`
	Commands []CommandCheck  `json:"commands"`
	Services []ServiceCheck  `json:"services"`
	Env      EnvCheck        `json:"env"`
	Setup    []string        `json:"setup,omitempty"`
	Test     []string        `json:"test,omitempty"`
	HasSpec  bool            `json:"hasSpec"`
	Notes    []string        `json:"notes,omitempty"`
	Summary  Summary         `json:"summary"`
	Project  *detect.Project `json:"-"`
	OS       string          `json:"os"`
}

// Summary counts the findings that matter.
type Summary struct {
	// WOMM risks: things that work here but will not work elsewhere.
	UndocumentedHere  int `json:"undocumentedInstalledHere"`
	Unpinned          int `json:"unpinnedRuntimes"`
	Conflicts         int `json:"versionConflicts"`
	EnvMissing        int `json:"envMissingFromExample"`
	ServicesUnmanaged int `json:"servicesWithoutCompose"`
	// Machine problems: this machine does not meet the project.
	Mismatched int `json:"mismatched"`
	Missing    int `json:"missing"`
	Drifted    int `json:"drifted"`
}

// Risks is the number of works-on-my-machine findings.
func (s Summary) Risks() int {
	return s.UndocumentedHere + s.Unpinned + s.Conflicts + s.EnvMissing + s.ServicesUnmanaged
}

// MachineProblems is the number of ways this machine fails the project.
func (s Summary) MachineProblems() int { return s.Mismatched + s.Missing }

// Options tune analysis.
type Options struct {
	GOOS string
	// CheckServices dials localhost ports (doctor only).
	CheckServices bool
}

// Analyze runs the comparison.
func Analyze(ctx context.Context, p *detect.Project, pr probe.Prober, sp *spec.Spec, opt Options) *Report {
	if opt.GOOS == "" {
		opt.GOOS = runtime.GOOS
	}
	r := &Report{Root: p.Root, Name: filepath.Base(p.Root), Stacks: p.Stacks, Setup: p.Setup, Test: p.Test, Notes: p.Notes, Project: p, HasSpec: sp != nil, OS: opt.GOOS,
		// empty lists render as [] in JSON, not null
		Tools: []ToolCheck{}, Commands: []CommandCheck{}, Services: []ServiceCheck{}}
	if r.Stacks == nil {
		r.Stacks = []string{}
	}

	// CLI tools that the scripts call are reported as commands (with their
	// version-manager pin as the declaration), not as toolchain rows.
	var needs []*detect.ToolNeed
	for _, n := range p.SortedTools() {
		if ct := catalog.Get(n.Tool); ct != nil && ct.Kind == catalog.CLI && usedByScripts(p, ct) {
			continue
		}
		needs = append(needs, n)
	}
	var toolNames, bins []string
	for _, n := range needs {
		toolNames = append(toolNames, n.Tool)
	}
	usages := p.SortedUsages()
	for _, u := range usages {
		bins = append(bins, u.Bin)
	}
	// spec-only tools (declared by womm init on another machine)
	var specOnly []spec.Tool
	if sp != nil {
		for _, t := range sp.Tools {
			if _, ok := p.Tools[t.Name]; ok {
				continue
			}
			if _, ok := p.Usages[t.Name]; ok {
				continue
			}
			specOnly = append(specOnly, t)
			bins = append(bins, specBin(t))
		}
	}
	toolRes, binRes := probe.ProbeAll(ctx, pr, toolNames, bins)

	for _, n := range needs {
		r.Tools = append(r.Tools, checkTool(n, toolRes[n.Tool], opt.GOOS))
	}
	for _, u := range usages {
		r.Commands = append(r.Commands, checkCommand(p, u, binRes[u.Bin], opt.GOOS))
	}
	for _, t := range specOnly {
		b := specBin(t)
		res := binRes[b]
		cc := CommandCheck{Bin: b, Tool: t.Name, Status: Declared, DeclaredAt: []string{spec.File}, Installed: res.Installed, Found: res.Version, Known: catalog.ByBin(b) != nil}
		if !res.Installed {
			cc.Fix = catalog.InstallHint(t.Name, "", opt.GOOS)
		}
		r.Commands = append(r.Commands, cc)
	}

	for _, s := range p.Services {
		host := s.Compose
		if host == "" {
			host = s.Kind
		}
		sc := ServiceCheck{Kind: s.Kind, Host: host, Name: detect.KindInfo(s.Kind).Name, Image: s.Image, Port: s.Port, InCompose: s.Compose != "", Confidence: s.Confidence}
		for _, e := range s.Evidence {
			sc.Evidence = append(sc.Evidence, e.String())
		}
		if opt.CheckServices && s.Port > 0 {
			ok := dial(s.Port)
			sc.Reachable = &ok
		}
		r.Services = append(r.Services, sc)
	}

	r.Env = EnvCheck{Used: len(p.Env.Used), Documented: len(p.Env.Documented), ExampleFile: p.Env.ExampleFile, DotEnv: p.Env.DotEnvFiles, Missing: []EnvName{}}
	for _, name := range p.Env.Missing() {
		r.Env.Missing = append(r.Env.Missing, EnvName{Name: name, At: p.Env.Used[name][0].String()})
	}
	for _, name := range p.Env.OptionalUndocumented() {
		r.Env.Optional = append(r.Env.Optional, EnvName{Name: name, At: p.Env.Used[name][0].String()})
	}
	r.Summary = summarize(r)
	return r
}

func usedByScripts(p *detect.Project, t *catalog.Tool) bool {
	for _, b := range t.Bins {
		if _, ok := p.Usages[b]; ok {
			return true
		}
	}
	return false
}

func specBin(t spec.Tool) string {
	if len(t.Bins) > 0 {
		return t.Bins[0]
	}
	if ct := catalog.Get(t.Name); ct != nil {
		return ct.Primary()
	}
	return t.Name
}

func checkTool(n *detect.ToolNeed, res probe.Result, goos string) ToolCheck {
	tc := ToolCheck{Tool: n.Tool, Found: res.Version, Path: res.Path, Conflicts: n.Conflicts()}
	prim := n.Primary()
	if prim != nil {
		tc.Required = prim.Constraint
		tc.Source = prim.Source.String()
	} else if len(n.Evidence) > 0 {
		tc.Source = n.Evidence[0].String()
	}
	ct := catalog.Get(n.Tool)
	compat := 1
	if ct != nil {
		compat = ct.CompatParts
	}
	tc.Suggested = suggestVersion(n, prim, res, compat)
	fix := func() string { return catalog.InstallHint(n.Tool, tc.Suggested, goos) }

	switch {
	case !res.Installed && n.Provided != "":
		tc.Status, tc.Detail = Provided, "via "+n.Provided
	case !res.Installed:
		tc.Status, tc.Fix = Missing, fix()
		if res.Broken {
			tc.Detail = "found on PATH but it does not run"
		}
	case res.Broken && n.Provided != "":
		tc.Status, tc.Detail = Provided, "via "+n.Provided+" (your global one is broken)"
	case res.Broken:
		tc.Status, tc.Detail, tc.Fix = Missing, "found "+res.Path+" but it failed to report a version", fix()
	case prim == nil:
		tc.Status = OK
		if ct != nil && ct.Kind == catalog.Runtime {
			tc.Status = Unpinned
			tc.Detail = "no version declared anywhere"
			if res.Version != "" {
				tc.Detail += "; works with your " + res.Version
			}
		}
	default:
		c, err := version.ParseConstraint(prim.Constraint)
		v, vok := res.Parsed()
		switch {
		case err != nil || c.Unknown:
			tc.Status, tc.Detail = Unchecked, fmt.Sprintf("%q cannot be checked mechanically", prim.Constraint)
		case !vok:
			tc.Status, tc.Detail = Unchecked, "could not read the installed version"
		case c.Check(v):
			tc.Status = OK
			if n.Provided != "" {
				tc.Detail = "also available via " + n.Provided
			}
		case prim.Strength == detect.Hint:
			tc.Status = Drift
			tc.Detail = fmt.Sprintf("only %s suggests %s", prim.Source.File, prim.Constraint)
		case c.Exact != nil && version.SamePrefix(v, *c.Exact, compat):
			tc.Status = Drift
			tc.Detail = fmt.Sprintf("project pins %s, you have %s", prim.Constraint, res.Version)
			tc.Fix = fix()
		case n.Provided != "":
			tc.Status, tc.Detail = Provided, "via "+n.Provided
		default:
			tc.Status = Mismatch
			tc.Detail = fmt.Sprintf("project says %s, you're on %s", prim.Constraint, res.Version)
			tc.Fix = fix()
		}
	}
	return tc
}

// suggestVersion chooses the concrete version to pin when generating an
// environment, in order of preference:
//  1. an explicit pin (.nvmrc, .tool-versions, ...);
//  2. an exact version the project already runs elsewhere (CI matrix,
//     Dockerfile, existing devcontainer) that satisfies the requirement;
//  3. this machine's version, if it satisfies the requirement (it
//     demonstrably works here);
//  4. the requirement's minimum.
func suggestVersion(n *detect.ToolNeed, prim *detect.Requirement, res probe.Result, compat int) string {
	local, lok := res.Parsed()
	short := func(v version.Version) string {
		if compat <= 1 && n != nil && n.Tool == "java" {
			return strconv.Itoa(v.Major)
		}
		return v.Short()
	}
	if prim == nil {
		if lok {
			return short(local)
		}
		return ""
	}
	c, err := version.ParseConstraint(prim.Constraint)
	if err != nil || c.Unknown || c.Any {
		if lok {
			return short(local)
		}
		return ""
	}
	if c.Exact != nil {
		if prim.Strength == detect.Pin {
			// keep the pin verbatim (erlang 28.5.0.9, elixir 1.17.3-otp-27)
			return strings.TrimLeft(prim.Constraint, "=v ")
		}
		return c.Exact.String()
	}
	if n != nil {
		for _, r := range n.Requirements {
			if r.Strength != detect.Hint {
				continue
			}
			if hc, err := version.ParseConstraint(r.Constraint); err == nil && hc.Exact != nil && c.Check(*hc.Exact) {
				return short(*hc.Exact)
			}
		}
	}
	if lok && c.Check(local) {
		return short(local)
	}
	if m, ok := c.Min(); ok {
		if m.Minor == 0 && m.Patch == 0 {
			return strconv.Itoa(m.Major)
		}
		return m.Short()
	}
	return ""
}

func checkCommand(p *detect.Project, u *detect.Usage, res probe.Result, goos string) CommandCheck {
	cc := CommandCheck{Bin: u.Bin, Contexts: u.Contexts(), CIOnly: u.CIOnly(), Optional: u.Optional, Installed: res.Installed && !res.Broken, Found: res.Version, Broken: res.Broken}
	for i, s := range u.Sources {
		if i >= 3 {
			cc.UsedAt = append(cc.UsedAt, fmt.Sprintf("+%d more", len(u.Sources)-3))
			break
		}
		cc.UsedAt = append(cc.UsedAt, s.String())
	}
	t := catalog.ByBin(u.Bin)
	if t != nil {
		cc.Tool, cc.Known, cc.MacMissing = t.Name, true, t.MacMissing
	}
	var decl []detect.Source
	decl = append(decl, p.Declared[u.Bin]...)
	if t != nil {
		for _, b := range t.Bins {
			if b != u.Bin {
				decl = append(decl, p.Declared[b]...)
			}
		}
		if n, ok := p.Tools[t.Name]; ok && len(n.Requirements) > 0 {
			decl = append(decl, n.Requirements[0].Source)
		}
	}
	seen := map[string]bool{}
	for _, d := range decl {
		if s := d.String(); !seen[s] {
			seen[s] = true
			cc.DeclaredAt = append(cc.DeclaredAt, s)
		}
	}
	for _, d := range p.Documented(u.Bin) {
		cc.DocumentedAt = append(cc.DocumentedAt, d.String())
	}
	switch {
	case len(cc.DeclaredAt) > 0:
		cc.Status = Declared
	case len(cc.DocumentedAt) > 0:
		cc.Status = Documented
	default:
		cc.Status = Undocumented
	}
	if !cc.Installed && t != nil {
		cc.Fix = catalog.InstallHint(t.Name, "", goos)
		if cc.Broken {
			cc.Fix = strings.NewReplacer("brew install", "brew reinstall", "apt-get install", "apt-get install --reinstall").Replace(cc.Fix)
		}
	}
	return cc
}

func summarize(r *Report) Summary {
	var s Summary
	for _, t := range r.Tools {
		switch t.Status {
		case Mismatch:
			s.Mismatched++
		case Missing:
			s.Missing++
		case Drift:
			s.Drifted++
		case Unpinned:
			s.Unpinned++
		}
		s.Conflicts += len(t.Conflicts)
	}
	here, missing := map[string]bool{}, map[string]bool{}
	for _, c := range r.Commands {
		if !c.Known && !c.Installed {
			continue // unrecognised and absent: probably not a real dependency
		}
		if c.Optional {
			continue // the scripts check for it and have a fallback
		}
		if c.Status == Undocumented && c.Installed && !c.CIOnly {
			here[c.Key()] = true
		}
		if !c.Installed && !c.CIOnly && c.Known {
			missing[c.Key()] = true
		}
	}
	s.UndocumentedHere += len(here)
	s.Missing += len(missing)
	s.EnvMissing = len(r.Env.Missing)
	for _, sv := range r.Services {
		if !sv.InCompose && sv.Kind != "sql" && sv.Confidence == "high" {
			s.ServicesUnmanaged++
		}
	}
	return s
}

func dial(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// VisibleCommands filters out noise: unrecognised executables that are not
// installed here are probably typos, shell functions, or parse artefacts.
func (r *Report) VisibleCommands(verbose bool) []CommandCheck {
	var out []CommandCheck
	for _, c := range r.Commands {
		if !verbose && !c.Known && !c.Installed {
			continue
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		rank := func(c CommandCheck) int {
			switch {
			case c.Status == Undocumented && c.Installed:
				return 0
			case c.Status == Undocumented:
				return 1
			case c.Status == Documented:
				return 2
			}
			return 3
		}
		if rank(out[i]) != rank(out[j]) {
			return rank(out[i]) < rank(out[j])
		}
		return out[i].Bin < out[j].Bin
	})
	return out
}

// ToolNames lists tools and versions for AI quips (names and versions only).
func (r *Report) ToolNames() []string {
	var out []string
	for _, t := range r.Tools {
		s := t.Tool
		if t.Found != "" {
			s += " " + t.Found
		}
		out = append(out, s)
	}
	for _, c := range r.Commands {
		if c.Status == Undocumented && c.Installed && c.Known {
			out = append(out, c.Bin)
		}
	}
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

// Trim keeps output tidy in summaries.
func Trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.TrimSpace(s[:n-1]) + "…"
}
