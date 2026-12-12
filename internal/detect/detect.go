package detect

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/RehmanaliMomin/womm/internal/catalog"
	"github.com/RehmanaliMomin/womm/internal/spec"
)

// Detect inspects the project rooted at dir.
func Detect(dir string) (*Project, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	p := newProject(abs)
	if err := p.walk(); err != nil {
		return nil, err
	}
	p.loadDocs()
	p.detectVersionManagers()
	p.detectNode()
	p.detectPython()
	p.detectGo()
	p.detectRuby()
	p.detectRust()
	p.detectJava()
	p.detectPHP()
	p.detectDotnet()
	p.detectElixir()
	p.detectDocker()
	p.detectMake()
	p.detectTaskRunners()
	p.detectShellScripts()
	p.detectCI()
	p.detectEnvExamples()
	p.scanCode()
	p.envFromDocs()
	p.inferServicesFromDeps()
	p.inferServicesFromEnv()
	p.finalizeServices()
	p.detectSpec()
	p.detectOwnBins()
	p.classifyUsages()
	p.detectCommands()
	sort.Strings(p.Notes)
	return p, nil
}

// loadDocs keeps README-ish files for "is it documented in prose" checks.
func (p *Project) loadDocs() {
	for _, f := range p.files {
		base := strings.ToLower(path.Base(f))
		depth := strings.Count(f, "/")
		isDoc := (depth == 0 && (strings.HasPrefix(base, "readme") || strings.HasPrefix(base, "contributing") || strings.HasPrefix(base, "development") || strings.HasPrefix(base, "hacking") || strings.HasPrefix(base, "install") || strings.HasPrefix(base, "building") || strings.HasPrefix(base, "setup"))) ||
			(depth <= 2 && strings.HasPrefix(f, "docs/") && (strings.Contains(base, "contributing") || strings.Contains(base, "develop") || strings.Contains(base, "setup") || strings.Contains(base, "install") || strings.Contains(base, "getting") || strings.Contains(base, "build"))) ||
			(depth == 1 && strings.HasPrefix(f, ".github/") && strings.HasPrefix(base, "contributing"))
		if !isDoc {
			continue
		}
		if c, ok := p.read(f); ok {
			p.docs[f] = c
		}
	}
}

// envFromDocs counts env var names explained in README/CONTRIBUTING as
// documented, even without an .env.example (common for CLIs and libraries).
func (p *Project) envFromDocs() {
	files := make([]string, 0, len(p.docs))
	for f := range p.docs {
		files = append(files, f)
	}
	sort.Strings(files)
	for name := range p.Env.Used {
		if _, ok := p.Env.Documented[name]; ok {
			continue
		}
		for _, f := range files {
			if ln := wordLine(p.docs[f], name); ln > 0 { // case-sensitive: PORT, not "port"
				p.Env.Documented[name] = Source{File: f, Line: ln, Note: "docs"}
				break
			}
		}
	}
}

// detectSpec reads womm.json written by `womm init`: it declares tools.
func (p *Project) detectSpec() {
	c, ok := p.read(spec.File)
	if !ok {
		return
	}
	var s spec.Spec
	if err := json.Unmarshal([]byte(c), &s); err != nil {
		p.note("could not parse %s: %v", spec.File, err)
		return
	}
	for _, t := range s.Tools {
		src := Source{File: spec.File, Line: lineOf(c, `"`+t.Name+`"`, 1)}
		for _, b := range t.Bins {
			p.declare(b, src)
		}
		p.declareTool(t.Name, src)
	}
}

// detectOwnBins records binaries the project builds itself (cmd/<name>,
// the module or crate name) so calls to them are not treated as deps.
func (p *Project) detectOwnBins() {
	for d := range p.dirs {
		if strings.HasPrefix(d, "cmd/") && strings.Count(d, "/") == 1 {
			p.scripts[path.Base(d)] = true
		}
	}
	if c, ok := p.read("go.mod"); ok {
		if ln := strings.SplitN(c, "\n", 2)[0]; strings.HasPrefix(ln, "module ") {
			p.scripts[path.Base(strings.TrimSpace(strings.TrimPrefix(ln, "module ")))] = true
		}
	}
	p.scripts[path.Base(p.Root)] = true
}

// pythonBinsFromRuntime are module-style executables the python runtime provides.
var runtimeProvided = map[string]string{
	"npm": "node", "npx": "node", "corepack": "node", "pip": "python", "pip3": "python",
	"gofmt": "go", "bundle": "ruby", "bundler": "ruby", "gem": "ruby", "rake": "ruby", "irb": "ruby",
	"javac": "java", "jar": "java", "jshell": "java", "cargo": "rust", "rustup": "rust", "rustfmt": "rust",
	"cargo-clippy": "rust", "mix": "elixir", "iex": "elixir",
}

// classifyUsages turns raw command usages into toolchain evidence or
// external-tool candidates, and drops project-local binaries.
func (p *Project) classifyUsages() {
	for bin, u := range p.Usages {
		drop := func() { delete(p.Usages, bin) }
		if catalog.IsShellWord(bin) || catalog.IsBaseline(bin) {
			drop()
			continue
		}
		if u.Local {
			drop()
			continue
		}
		t := catalog.ByBin(bin)
		// language-local binaries (node_modules/.bin, venv, bundle)
		if p.Deps.NPMBins[bin] {
			drop()
			continue
		}
		if t != nil && p.providedByDeps(t) {
			drop()
			continue
		}
		if t == nil && (p.scripts[bin] || p.Deps.Python[normPy(bin)] || p.Deps.Ruby[bin] || p.Deps.PHP[bin] || p.Deps.NPM[bin]) {
			drop()
			continue
		}
		if t != nil && (t.Kind == catalog.Runtime || t.Kind == catalog.PackageManager) {
			for _, src := range u.Sources {
				if prov, ok := runtimeProvided[bin]; ok {
					p.evidence(prov, src)
					if _, needed := p.Tools[t.Name]; needed && t.Name != prov {
						p.evidence(t.Name, src)
					}
				} else {
					p.evidence(t.Name, src)
				}
			}
			drop()
			continue
		}
		if t == nil {
			// unknown executable only used from npm scripts: almost
			// certainly a node_modules bin we could not map.
			if u.ctx[ctxNPM] && len(u.ctx) == 1 {
				drop()
				continue
			}
		}
	}
}

func (p *Project) providedByDeps(t *catalog.Tool) bool {
	switch {
	case t.NPM != "" && p.Deps.NPM[t.NPM]:
		return true
	case t.Pip != "" && p.Deps.Python[normPy(t.Pip)]:
		return true
	case t.Gem != "" && p.Deps.Ruby[t.Gem]:
		return true
	}
	return false
}

// Contexts returns where a usage was seen (make, npm-script, ci, ...).
func (u *Usage) Contexts() []string {
	var out []string
	for c := range u.ctx {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// CIOnly reports usages that only appear in CI pipelines. CI runners ship
// many tools preinstalled, so these are lower-confidence findings.
func (u *Usage) CIOnly() bool {
	return len(u.ctx) == 1 && u.ctx[ctxCI]
}
