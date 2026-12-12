package detect

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/RehmanaliMomin/womm/internal/catalog"
)

type packageJSON struct {
	Name            string            `json:"name"`
	Engines         map[string]string `json:"engines"`
	Volta           map[string]string `json:"volta"`
	PackageManager  string            `json:"packageManager"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
	Optional        map[string]string `json:"optionalDependencies"`
	Peer            map[string]string `json:"peerDependencies"`
	Bin             json.RawMessage   `json:"bin"`
}

func (p *Project) detectNode() {
	pkgs := p.filesNamed(named("package.json"), 3)
	for _, f := range pkgs {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		var pj packageJSON
		if err := json.Unmarshal([]byte(content), &pj); err != nil {
			p.note("could not parse %s: %v", f, err)
			continue
		}
		p.stack("node")
		p.evidence("node", Source{File: f})
		for _, deps := range []map[string]string{pj.Dependencies, pj.DevDependencies, pj.Optional, pj.Peer} {
			for name := range deps {
				p.Deps.NPM[name] = true
				for _, b := range catalog.NPMBins(name) {
					p.Deps.NPMBins[b] = true
				}
			}
		}
		if pj.Name != "" {
			p.Deps.NPMBins[path.Base(pj.Name)] = true
		}
		var binMap map[string]string
		if json.Unmarshal(pj.Bin, &binMap) == nil {
			for b := range binMap {
				p.Deps.NPMBins[b] = true
			}
		}
		engLine := lineOf(content, `"engines"`, 1)
		for tool, c := range pj.Engines {
			ln := lineOf(content, `"`+tool+`"`, engLine)
			switch tool {
			case "node", "npm", "pnpm", "yarn", "bun", "deno":
				p.require(tool, c, Manifest, Source{File: f, Line: ln, Note: "engines." + tool})
			}
		}
		voltaLine := lineOf(content, `"volta"`, 1)
		for tool, c := range pj.Volta {
			if tool == "extends" {
				continue
			}
			p.require(tool, c, Pin, Source{File: f, Line: lineOf(content, `"`+tool+`"`, voltaLine), Note: "volta"})
		}
		if pm := pj.PackageManager; pm != "" {
			name, ver, _ := strings.Cut(pm, "@")
			ver = strings.SplitN(ver, "+", 2)[0]
			src := Source{File: f, Line: lineOf(content, `"packageManager"`, 1), Note: "packageManager"}
			p.require(name, ver, Pin, src)
			if name == "pnpm" || name == "yarn" {
				p.need(name).Provided = "corepack (packageManager field)"
			}
		}
		scriptsLine := lineOf(content, `"scripts"`, 1)
		for name := range pj.Scripts {
			p.scripts[name] = true
		}
		for name, cmd := range pj.Scripts {
			ln := lineOf(content, `"`+name+`"`, scriptsLine)
			p.addScript(cmd, f, ln, ctxNPM)
		}
	}
	// local bins actually installed
	for _, dir := range []string{"node_modules/.bin"} {
		entries, err := os.ReadDir(filepath.Join(p.Root, dir))
		if err == nil {
			for _, e := range entries {
				p.Deps.NPMBins[e.Name()] = true
			}
		}
	}
	for _, f := range p.filesNamed(named(".nvmrc", ".node-version"), 2) {
		if c, ok := p.read(f); ok {
			if v := firstToken(c); v != "" {
				p.require("node", v, Pin, Source{File: f, Line: 1})
			}
		}
	}
	// lockfiles reveal the package manager (and roughly its version)
	for _, f := range p.filesNamed(named("package-lock.json", "npm-shrinkwrap.json"), 2) {
		p.evidence("npm", Source{File: f})
	}
	for _, f := range p.filesNamed(named("pnpm-lock.yaml"), 2) {
		p.evidence("pnpm", Source{File: f})
		if c, ok := p.read(f); ok {
			if m := regexp.MustCompile(`(?m)^lockfileVersion:\s*'?"?([0-9.]+)`).FindStringSubmatch(c); m != nil {
				if hint := pnpmForLockfile(m[1]); hint != "" {
					p.require("pnpm", hint, Hint, Source{File: f, Line: 1, Note: "lockfileVersion " + m[1]})
				}
			}
		}
	}
	for _, f := range p.filesNamed(named("yarn.lock"), 2) {
		p.evidence("yarn", Source{File: f})
		if c, ok := p.read(f); ok {
			if strings.Contains(c, "# yarn lockfile v1") {
				p.require("yarn", "1", Hint, Source{File: f, Line: 1, Note: "classic lockfile"})
			} else if strings.Contains(c, "__metadata:") {
				p.require("yarn", ">=2", Hint, Source{File: f, Note: "berry lockfile"})
			}
		}
	}
	if yrc, ok := p.read(".yarnrc.yml"); ok {
		if m := regexp.MustCompile(`(?m)^yarnPath:\s*\S*yarn-([0-9][0-9.]*[0-9])\.c?js`).FindStringSubmatch(yrc); m != nil {
			p.require("yarn", m[1], Pin, Source{File: ".yarnrc.yml", Line: lineOf(yrc, "yarnPath", 1), Note: "yarnPath"})
			p.need("yarn").Provided = ".yarn/releases (yarnPath)"
		}
	}
	for _, f := range p.filesNamed(named("bun.lockb", "bun.lock", "bunfig.toml"), 2) {
		p.stack("node")
		p.evidence("bun", Source{File: f})
	}
	for _, f := range p.filesNamed(named("deno.json", "deno.jsonc", "deno.lock"), 2) {
		p.stack("deno")
		p.evidence("deno", Source{File: f})
	}
	// a package.json without a lockfile for another manager implies npm
	if p.stackSeen["node"] {
		_, pn := p.Tools["pnpm"]
		_, yn := p.Tools["yarn"]
		_, bn := p.Tools["bun"]
		if !pn && !yn && !bn {
			p.evidence("npm", Source{File: "package.json", Note: "default package manager"})
		}
	}
}

// pnpmForLockfile maps pnpm-lock.yaml lockfileVersion to the pnpm major
// that writes it.
func pnpmForLockfile(v string) string {
	switch {
	case strings.HasPrefix(v, "5.3"):
		return "6"
	case strings.HasPrefix(v, "5.4"):
		return "7"
	case strings.HasPrefix(v, "6."):
		return "8"
	case strings.HasPrefix(v, "9."):
		return ">=9"
	}
	return ""
}

// firstToken returns the first non-comment token of a version file.
func firstToken(c string) string {
	for _, line := range strings.Split(c, "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, "#"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line != "" {
			return strings.Fields(line)[0]
		}
	}
	return ""
}
