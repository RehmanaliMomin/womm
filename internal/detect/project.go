// Package detect inspects a project directory (never the machine) and
// works out what it needs: toolchains and their versions, the external
// commands its scripts invoke, the services it talks to, and the names of
// the environment variables it reads.
//
// Detection is deterministic and offline. It never opens .env files or
// anything that looks like a secrets file, and it never records values.
package detect

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/RehmanaliMomin/womm/internal/catalog"
	"github.com/RehmanaliMomin/womm/internal/version"
)

// Strength ranks how authoritative a version requirement is.
type Strength int

const (
	// Hint comes from CI matrices, Docker base images and lockfile formats.
	Hint Strength = iota
	// Manifest comes from package manifests (engines, go.mod, pyproject).
	Manifest
	// Pin comes from dedicated version files (.nvmrc, .tool-versions, ...).
	Pin
)

func (s Strength) String() string {
	switch s {
	case Pin:
		return "pin"
	case Manifest:
		return "manifest"
	}
	return "hint"
}

// MarshalText renders the strength as a word in JSON output.
func (s Strength) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// Source points at the place in the project where something was found.
type Source struct {
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
	Note string `json:"note,omitempty"`
}

func (s Source) String() string {
	out := s.File
	if s.Line > 0 {
		out = fmt.Sprintf("%s:%d", s.File, s.Line)
	}
	if s.Note != "" {
		out += " (" + s.Note + ")"
	}
	return out
}

// Requirement is one statement of a version requirement for a tool.
type Requirement struct {
	Tool       string   `json:"tool"`
	Constraint string   `json:"constraint"`
	Strength   Strength `json:"strength"`
	Source     Source   `json:"source"`
}

// ToolNeed aggregates everything known about one toolchain tool.
type ToolNeed struct {
	Tool         string        `json:"tool"`
	Requirements []Requirement `json:"requirements,omitempty"`
	Evidence     []Source      `json:"evidence,omitempty"`
	// Provided explains why the tool need not be installed globally,
	// e.g. "./gradlew" (wrapper) or "corepack" (packageManager field).
	Provided string `json:"provided,omitempty"`
}

// Primary returns the most authoritative requirement, or nil.
func (n *ToolNeed) Primary() *Requirement {
	var best *Requirement
	for i := range n.Requirements {
		r := &n.Requirements[i]
		if best == nil || r.Strength > best.Strength {
			best = r
		}
	}
	return best
}

// Conflicts lists pairs of requirements that cannot both be satisfied,
// e.g. ".nvmrc says 18 but CI only tests 20".
func (n *ToolNeed) Conflicts() []string {
	var out []string
	seen := map[string]bool{}
	for i := 0; i < len(n.Requirements); i++ {
		for j := i + 1; j < len(n.Requirements); j++ {
			a, b := n.Requirements[i], n.Requirements[j]
			ca, err1 := version.ParseConstraint(a.Constraint)
			cb, err2 := version.ParseConstraint(b.Constraint)
			if err1 != nil || err2 != nil {
				continue
			}
			if !version.Overlaps(ca, cb) {
				msg := fmt.Sprintf("%s says %q but %s says %q", a.Source.File, a.Constraint, b.Source.File, b.Constraint)
				if !seen[msg] {
					seen[msg] = true
					out = append(out, msg)
				}
			}
		}
	}
	return out
}

// Usage is an external command invoked by the project's scripts.
type Usage struct {
	Bin     string   `json:"bin"`
	Sources []Source `json:"sources"`
	// Local is true when every invocation goes through a project-local
	// runner (npx, bundle exec, poetry run) or matches a declared
	// dependency: the binary comes from the project, not the machine.
	Local bool `json:"local,omitempty"`
	// Optional is set when a script checks for the tool before using it
	// (command -v / hash / which), which usually means there is a fallback.
	Optional bool `json:"optional,omitempty"`

	ctx map[string]bool
}

// Service is a backing service the project talks to.
type Service struct {
	Kind     string   `json:"kind"`
	Image    string   `json:"image,omitempty"`
	Port     int      `json:"port,omitempty"`
	Evidence []Source `json:"evidence"`
	// Compose is the service name in an existing compose file, if any.
	Compose string `json:"compose,omitempty"`
	// Confidence is "high" (compose file, framework adapter, or two
	// independent kinds of evidence), "low" (one kind, or CI only), or
	// "alternative" (another SQL engine scored higher).
	Confidence string `json:"confidence"`
}

// Env describes environment variable NAMES only.
type Env struct {
	Used map[string][]Source `json:"used"`
	// Required marks names read at least once without a fallback default.
	Required    map[string]bool   `json:"required"`
	Documented  map[string]Source `json:"documented"`
	ExampleFile string            `json:"exampleFile,omitempty"`
	// DotEnvFiles are local env files that exist (never opened).
	DotEnvFiles []string `json:"dotEnvFiles,omitempty"`
}

// Missing returns names the code requires (no default) that are absent
// from the example file.
func (e Env) Missing() []string {
	var out []string
	for n := range e.Used {
		if _, ok := e.Documented[n]; !ok && e.Required[n] {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// OptionalUndocumented returns undocumented names that always have a
// default in code.
func (e Env) OptionalUndocumented() []string {
	var out []string
	for n := range e.Used {
		if _, ok := e.Documented[n]; !ok && !e.Required[n] {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// Deps are the dependency names declared in language manifests.
type Deps struct {
	NPM     map[string]bool `json:"-"`
	NPMBins map[string]bool `json:"-"`
	Python  map[string]bool `json:"-"`
	Ruby    map[string]bool `json:"-"`
	Go      map[string]bool `json:"-"` // module paths and tool directives
	Rust    map[string]bool `json:"-"`
	PHP     map[string]bool `json:"-"`
	Elixir  map[string]bool `json:"-"`
}

// Project is the result of detection.
type Project struct {
	Root     string               `json:"root"`
	Stacks   []string             `json:"stacks"`
	Tools    map[string]*ToolNeed `json:"tools"`
	Usages   map[string]*Usage    `json:"usages"`
	Declared map[string][]Source  `json:"declared"`
	Services []*Service           `json:"services"`
	Env      Env                  `json:"env"`
	Setup    []string             `json:"setup,omitempty"`
	Test     []string             `json:"test,omitempty"`
	// ExistingCompose is the project's own compose file, if it defines
	// infrastructure services.
	ExistingCompose      string   `json:"existingCompose,omitempty"`
	ComposeOverride      string   `json:"composeOverride,omitempty"`
	ExistingDevcontainer string   `json:"existingDevcontainer,omitempty"`
	Notes                []string `json:"notes,omitempty"`

	Deps Deps `json:"-"`

	files     []string
	fileSet   map[string]bool
	dirs      map[string]bool
	docs      map[string]string // path -> content of README-like files, for mention search
	scripts   map[string]bool   // npm/composer script names, make targets, just recipes
	stackSeen map[string]bool
}

// skipDirs are never descended into.
var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "target": true, "dist": true, "build": true,
	".venv": true, "venv": true, "env": false, "__pycache__": true, ".next": true, ".nuxt": true,
	".tox": true, ".gradle": true, ".idea": true, ".vscode": false, "coverage": true, ".cache": true,
	".terraform": true, "bower_components": true, ".yarn": true, ".pnpm-store": true, "Pods": true,
	".mypy_cache": true, ".pytest_cache": true, ".ruff_cache": true, "out": true, ".output": true,
	"site-packages": true, ".bundle": true, "tmp": true, ".svelte-kit": true, ".turbo": true,
	"testdata": true, "fixtures": true, "__fixtures__": true, "third_party": true, "external": true,
}

const (
	maxFiles    = 50000
	maxFileSize = 1 << 20
)

// IsSecretFile reports files womm must never open: dotenv files (except
// templates), direnv files, and obvious credential stores.
func IsSecretFile(rel string) bool {
	base := strings.ToLower(path.Base(rel))
	if isEnvTemplate(base) {
		return false
	}
	switch {
	case base == ".env", strings.HasPrefix(base, ".env."), strings.HasSuffix(base, ".env"),
		base == ".envrc", base == ".netrc",
		strings.HasPrefix(base, "credentials"), strings.HasPrefix(base, "secrets."),
		strings.HasSuffix(base, ".pem"), strings.HasSuffix(base, ".key"), strings.HasSuffix(base, ".p12"),
		strings.HasSuffix(base, ".pfx"), strings.HasSuffix(base, ".keystore"), strings.HasSuffix(base, ".jks"),
		base == "id_rsa", base == "id_ed25519":
		return true
	}
	return false
}

func isEnvTemplate(base string) bool {
	if !strings.Contains(base, "env") {
		return false
	}
	for _, s := range []string{"example", "sample", "template", "dist", "tmpl", "defaults.example"} {
		if strings.Contains(base, s) {
			return true
		}
	}
	return false
}

func newProject(root string) *Project {
	return &Project{
		Root:      root,
		Tools:     map[string]*ToolNeed{},
		Usages:    map[string]*Usage{},
		Declared:  map[string][]Source{},
		Env:       Env{Used: map[string][]Source{}, Required: map[string]bool{}, Documented: map[string]Source{}},
		Deps:      Deps{NPM: map[string]bool{}, NPMBins: map[string]bool{}, Python: map[string]bool{}, Ruby: map[string]bool{}, Go: map[string]bool{}, Rust: map[string]bool{}, PHP: map[string]bool{}, Elixir: map[string]bool{}},
		fileSet:   map[string]bool{},
		dirs:      map[string]bool{},
		docs:      map[string]string{},
		scripts:   map[string]bool{},
		stackSeen: map[string]bool{},
	}
}

func (p *Project) walk() error {
	return filepath.WalkDir(p.Root, func(abs string, d fs.DirEntry, err error) error {
		if err != nil {
			if abs == p.Root {
				return err
			}
			return nil
		}
		rel, _ := filepath.Rel(p.Root, abs)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && (skipDirs[d.Name()] || (strings.HasPrefix(d.Name(), ".") && !allowedDotDir(rel))) {
				return filepath.SkipDir
			}
			if rel != "." {
				p.dirs[rel] = true
			}
			return nil
		}
		if len(p.files) >= maxFiles {
			return filepath.SkipAll
		}
		if !d.Type().IsRegular() {
			return nil
		}
		p.files = append(p.files, rel)
		p.fileSet[rel] = true
		return nil
	})
}

// allowedDotDir lists hidden directories that carry project configuration.
func allowedDotDir(rel string) bool {
	top := strings.SplitN(rel, "/", 2)[0]
	switch top {
	case ".github", ".devcontainer", ".circleci", ".gitlab", ".mvn", ".config", ".mise", ".husky", ".buildkite", ".tekton", ".vscode":
		return true
	}
	return false
}

// has reports whether a project-relative file exists.
func (p *Project) has(rel string) bool { return p.fileSet[rel] }

// read returns the content of a project file, refusing secrets and huge files.
func (p *Project) read(rel string) (string, bool) {
	if IsSecretFile(rel) {
		return "", false
	}
	abs := filepath.Join(p.Root, filepath.FromSlash(rel))
	st, err := os.Stat(abs)
	if err != nil || st.Size() > maxFileSize {
		return "", false
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// filesNamed returns files whose base name satisfies match, shallowest first.
func (p *Project) filesNamed(match func(base string) bool, maxDepth int) []string {
	var out []string
	for _, f := range p.files {
		if maxDepth >= 0 && strings.Count(f, "/") > maxDepth {
			continue
		}
		if match(path.Base(f)) {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.Count(out[i], "/") < strings.Count(out[j], "/") })
	return out
}

func named(names ...string) func(string) bool {
	set := map[string]bool{}
	for _, n := range names {
		set[n] = true
	}
	return func(b string) bool { return set[b] }
}

func (p *Project) stack(name string) {
	if !p.stackSeen[name] {
		p.stackSeen[name] = true
		p.Stacks = append(p.Stacks, name)
	}
}

func (p *Project) need(tool string) *ToolNeed {
	tool = catalog.Canonical(tool)
	n := p.Tools[tool]
	if n == nil {
		n = &ToolNeed{Tool: tool}
		p.Tools[tool] = n
	}
	return n
}

// require records a version requirement (and implicitly the need).
func (p *Project) require(tool, constraint string, s Strength, src Source) {
	constraint = strings.TrimSpace(constraint)
	n := p.need(tool)
	if constraint == "" {
		n.Evidence = append(n.Evidence, src)
		return
	}
	if _, err := version.ParseConstraint(constraint); err != nil {
		src.Note = strings.TrimSpace(src.Note + " unparseable: " + constraint)
		n.Evidence = append(n.Evidence, src)
		return
	}
	for _, r := range n.Requirements {
		if r.Constraint == constraint && r.Source.File == src.File {
			return
		}
	}
	n.Requirements = append(n.Requirements, Requirement{Tool: n.Tool, Constraint: constraint, Strength: s, Source: src})
}

func (p *Project) evidence(tool string, src Source) {
	n := p.need(tool)
	for _, e := range n.Evidence {
		if e.File == src.File {
			return
		}
	}
	n.Evidence = append(n.Evidence, src)
}

func (p *Project) declare(bin string, src Source) {
	for _, s := range p.Declared[bin] {
		if s.File == src.File {
			return
		}
	}
	p.Declared[bin] = append(p.Declared[bin], src)
}

// declareTool declares every executable of a catalog tool (or the bare name).
func (p *Project) declareTool(name string, src Source) {
	canon := catalog.Canonical(name)
	if t := catalog.Get(canon); t != nil {
		for _, b := range t.Bins {
			p.declare(b, src)
		}
		return
	}
	p.declare(name, src)
}

func (p *Project) note(format string, args ...any) {
	p.Notes = append(p.Notes, fmt.Sprintf(format, args...))
}

// lineOf returns the 1-based line of the first occurrence of needle at or
// after line `from` (1-based), or 0.
func lineOf(content, needle string, from int) int {
	lines := strings.Split(content, "\n")
	if from < 1 {
		from = 1
	}
	for i := from - 1; i < len(lines); i++ {
		if strings.Contains(lines[i], needle) {
			return i + 1
		}
	}
	return 0
}

// SortedTools returns tool needs in a stable order: runtimes first.
func (p *Project) SortedTools() []*ToolNeed {
	out := make([]*ToolNeed, 0, len(p.Tools))
	for _, n := range p.Tools {
		out = append(out, n)
	}
	rank := func(n *ToolNeed) int {
		if t := catalog.Get(n.Tool); t != nil {
			switch t.Kind {
			case catalog.Runtime:
				return 0
			case catalog.PackageManager:
				return 1
			}
		}
		return 2
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := rank(out[i]), rank(out[j])
		if ri != rj {
			return ri < rj
		}
		return out[i].Tool < out[j].Tool
	})
	return out
}

// SortedUsages returns usages sorted by binary name.
func (p *Project) SortedUsages() []*Usage {
	out := make([]*Usage, 0, len(p.Usages))
	for _, u := range p.Usages {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Bin < out[j].Bin })
	return out
}

// Documented returns the docs files (README, CONTRIBUTING, ...) that
// mention the binary or one of its package names.
func (p *Project) Documented(bin string) []Source {
	terms := []string{bin}
	if t := catalog.ByBin(bin); t != nil {
		terms = append(terms, t.Name)
		for _, pkg := range []string{strings.TrimPrefix(t.Brew, "--cask "), t.Apt} {
			for _, f := range strings.Fields(pkg) {
				if len(f) > 2 {
					terms = append(terms, f)
				}
			}
		}
	}
	var out []Source
	files := make([]string, 0, len(p.docs))
	for f := range p.docs {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		content := strings.ToLower(p.docs[f])
		for _, term := range terms {
			if ln := wordLine(content, strings.ToLower(term)); ln > 0 {
				out = append(out, Source{File: f, Line: ln})
				break
			}
		}
	}
	return out
}

// wordLine finds term as a whole word (identifier boundaries) and returns its line.
func wordLine(content, term string) int {
	idx := 0
	for {
		i := strings.Index(content[idx:], term)
		if i < 0 {
			return 0
		}
		start := idx + i
		end := start + len(term)
		if boundary(content, start-1) && boundary(content, end) {
			return strings.Count(content[:start], "\n") + 1
		}
		idx = start + 1
	}
}

func boundary(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return true
	}
	c := s[i]
	return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c >= 'A' && c <= 'Z')
}
