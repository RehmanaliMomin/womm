// Package generate turns an analysis into files: a devcontainer (with
// official features), a compose file for services, optional mise.toml and
// flake.nix, an updated .env.example (names only), and womm.json.
package generate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/RehmanaliMomin/womm/internal/analyze"
	"github.com/RehmanaliMomin/womm/internal/catalog"
	"github.com/RehmanaliMomin/womm/internal/detect"
	"github.com/RehmanaliMomin/womm/internal/spec"
	"github.com/RehmanaliMomin/womm/internal/version"
)

// Options select what to generate.
type Options struct {
	Mise      bool
	Nix       bool
	NoCompose bool
	Version   string // womm version, recorded in womm.json
}

// File is one generated file.
type File struct {
	Path    string // project-relative, slash separated
	Content string
	Why     string // shown to the user next to the file name
}

// BaseImage is the devcontainer base image.
const BaseImage = "mcr.microsoft.com/devcontainers/base:ubuntu"

// Plan computes the files to write.
func Plan(r *analyze.Report, opt Options) []File {
	env := buildEnv(r)
	var files []File
	dc, compose := devcontainer(r, env, opt)
	files = append(files, File{Path: ".devcontainer/devcontainer.json", Content: dc, Why: "reproducible dev environment"})
	if compose != "" {
		files = append(files, File{Path: ".devcontainer/docker-compose.yml", Content: compose, Why: "backing services"})
	}
	if opt.Mise {
		files = append(files, File{Path: "mise.toml", Content: miseToml(r, env), Why: "pins tool versions for mise users"})
	}
	if opt.Nix {
		files = append(files, File{Path: "flake.nix", Content: flake(r, env), Why: "Nix dev shell (experimental)"})
	}
	if ex := envExample(r); ex.Path != "" {
		files = append(files, ex)
	}
	files = append(files, File{Path: spec.File, Content: string(buildSpec(r, env, opt).Marshal()), Why: "spec for `womm doctor` on teammates' machines"})
	return files
}

// toolEnv is the resolved set of things to install.
type toolEnv struct {
	runtimes []resolved // tools with versions (node, python, pnpm, ...)
	external []analyze.CommandCheck
	unknown  []string // executables we could not map to an installer
}

type resolved struct {
	tool     string
	version  string
	source   string
	provided string
	observed string
}

func buildEnv(r *analyze.Report) toolEnv {
	var e toolEnv
	for _, t := range r.Tools {
		e.runtimes = append(e.runtimes, resolved{tool: t.Tool, version: t.Suggested, source: t.Source, provided: providedOf(r, t.Tool), observed: t.Found})
	}
	for _, c := range r.Commands {
		if c.CIOnly {
			continue
		}
		if !c.Known {
			if c.Installed {
				e.unknown = append(e.unknown, c.Bin)
			}
			continue
		}
		dup := false
		for _, x := range e.external {
			if x.Tool == c.Tool {
				dup = true
			}
		}
		if !dup {
			e.external = append(e.external, c)
		}
	}
	return e
}

func providedOf(r *analyze.Report, tool string) string {
	if r.Project == nil {
		return ""
	}
	if n := r.Project.Tools[tool]; n != nil {
		return n.Provided
	}
	return ""
}

func (e toolEnv) has(tool string) bool {
	for _, r := range e.runtimes {
		if r.tool == tool {
			return true
		}
	}
	return false
}

// ---- devcontainer -----------------------------------------------------------

type devcontainerJSON struct {
	Name              string                    `json:"name"`
	Image             string                    `json:"image,omitempty"`
	DockerComposeFile []string                  `json:"dockerComposeFile,omitempty"`
	Service           string                    `json:"service,omitempty"`
	WorkspaceFolder   string                    `json:"workspaceFolder,omitempty"`
	Features          map[string]map[string]any `json:"features,omitempty"`
	ForwardPorts      []int                     `json:"forwardPorts,omitempty"`
	OnCreateCommand   string                    `json:"onCreateCommand,omitempty"`
	PostCreateCommand string                    `json:"postCreateCommand,omitempty"`
	RemoteEnv         map[string]string         `json:"remoteEnv,omitempty"`
	Customizations    map[string]any            `json:"customizations,omitempty"`
}

var vscodeExtensions = map[string][]string{
	"node":   {"dbaeumer.vscode-eslint"},
	"go":     {"golang.go"},
	"python": {"ms-python.python"},
	"rust":   {"rust-lang.rust-analyzer"},
	"ruby":   {"Shopify.ruby-lsp"},
	"java":   {"vscjava.vscode-java-pack"},
	"php":    {"bmewburn.vscode-intelephense-client"},
	"dotnet": {"ms-dotnettools.csdevkit"},
	"docker": {"ms-azuretools.vscode-docker"},
}

// featureVersion turns a suggested version into what features accept.
func featureVersion(v string) string {
	if v == "" {
		return "latest"
	}
	return v
}

func devcontainer(r *analyze.Report, env toolEnv, opt Options) (string, string) {
	dc := devcontainerJSON{Name: r.Name, Features: map[string]map[string]any{}}
	var onCreate, postCreate, header []string
	var apt []string
	addApt := func(pkgs string) {
		for _, p := range strings.Fields(pkgs) {
			if !contains(apt, p) {
				apt = append(apt, p)
			}
		}
	}
	needGoFeature, needNodeFeature, needPythonFeature, needRustFeature := false, false, false, false
	var miseTools []string

	for _, rt := range env.runtimes {
		t := catalog.Get(rt.tool)
		if t == nil {
			continue
		}
		switch rt.tool {
		case "node":
			dc.Features[t.Feature] = map[string]any{"version": featureVersion(rt.version)}
		case "go", "python", "ruby", "php", "dotnet":
			dc.Features[t.Feature] = map[string]any{"version": featureVersion(rt.version)}
		case "rust":
			v := rt.version
			if rt.provided != "" {
				v = "latest" // rustup reads rust-toolchain.toml itself
			}
			dc.Features[t.Feature] = map[string]any{"version": featureVersion(v)}
		case "java":
			dc.Features[t.Feature] = map[string]any{"version": featureVersion(majorOnly(rt.version))}
		case "maven", "gradle":
			if rt.provided != "" {
				continue
			}
			jf := catalog.Get("java").Feature
			if dc.Features[jf] == nil {
				dc.Features[jf] = map[string]any{"version": "latest"}
			}
			key := "installMaven"
			if rt.tool == "gradle" {
				key = "installGradle"
			}
			dc.Features[jf][key] = "true"
			if rt.version != "" {
				dc.Features[jf][rt.tool+"Version"] = rt.version
			}
		case "pnpm", "yarn":
			needNodeFeature = true
			if rt.provided != "" {
				postCreate = appendOnce(postCreate, "corepack enable")
			} else {
				postCreate = appendOnce(postCreate, "npm install -g "+rt.tool+versionSuffix(rt.version))
			}
		case "npm", "corepack", "bundler":
			// ship with their runtime
		case "poetry", "uv", "pipenv", "pdm", "hatch", "pipx":
			needPythonFeature = true
			if rt.tool != "pipx" {
				onCreate = appendOnce(onCreate, "pipx install "+rt.tool+pipVersion(rt.version))
			}
		case "bun", "deno":
			onCreate = appendOnce(onCreate, t.Script)
		case "elixir", "erlang", "zig", "kotlin", "swift", "lua":
			// no official devcontainer feature: use mise, which reads the
			// same .tool-versions/mise.toml the project may already have
			if t.Mise != "" {
				miseTools = append(miseTools, t.Mise+"@"+featureVersion(rt.version))
			} else if t.Apt != "" {
				addApt(t.Apt)
			}
		case "make":
			addApt("make")
		default:
			switch {
			case t.Feature != "":
				dc.Features[t.Feature] = map[string]any{}
			case t.Apt != "":
				addApt(t.Apt)
			default:
				header = append(header, fmt.Sprintf("install %s manually (%s)", rt.tool, catalog.InstallHint(rt.tool, rt.version, "linux")))
			}
		}
	}
	for _, c := range env.external {
		t := catalog.Get(c.Tool)
		if t == nil || env.has(t.Name) {
			continue
		}
		switch {
		case t.Feature != "":
			if dc.Features[t.Feature] == nil {
				dc.Features[t.Feature] = map[string]any{}
			}
		case t.Apt != "":
			addApt(t.Apt)
		case t.GoPkg != "":
			needGoFeature = true
			onCreate = appendOnce(onCreate, "go install "+t.GoPkg+"@latest")
		case t.NPM != "":
			needNodeFeature = true
			onCreate = appendOnce(onCreate, "npm install -g "+t.NPM)
		case t.Pip != "":
			needPythonFeature = true
			onCreate = appendOnce(onCreate, "pipx install "+t.Pip)
		case t.Cargo != "":
			needRustFeature = true
			onCreate = appendOnce(onCreate, "cargo install --locked "+t.Cargo)
		case t.Gem != "":
			onCreate = appendOnce(onCreate, "gem install "+t.Gem)
		case t.Script != "":
			header = append(header, fmt.Sprintf("%s: %s", t.Name, t.Script))
		default:
			header = append(header, "install "+t.Name+" manually")
		}
	}
	ensure := func(need bool, tool string) {
		if need {
			f := catalog.Get(tool).Feature
			if dc.Features[f] == nil {
				dc.Features[f] = map[string]any{"version": "latest"}
			}
		}
	}
	ensure(needGoFeature, "go")
	ensure(needNodeFeature, "node")
	ensure(needPythonFeature, "python")
	ensure(needRustFeature, "rust")
	if len(env.unknown) > 0 {
		header = append(header, "womm saw these on your machine but cannot install them automatically: "+strings.Join(env.unknown, ", "))
	}
	if len(miseTools) > 0 {
		onCreate = append(onCreate, "curl -fsSL https://mise.run | sh && ~/.local/bin/mise use --global "+strings.Join(miseTools, " "))
		dc.RemoteEnv = map[string]string{"PATH": "${containerEnv:HOME}/.local/share/mise/shims:${containerEnv:PATH}"}
	}
	sort.Strings(apt)
	if len(apt) > 0 {
		onCreate = append([]string{"sudo apt-get update && sudo apt-get install -y --no-install-recommends " + strings.Join(apt, " ")}, onCreate...)
	}
	postCreate = append(postCreate, r.Setup...)
	// dedupe "corepack enable" coming from Setup as well
	postCreate = uniq(postCreate)
	dc.OnCreateCommand = strings.Join(onCreate, " && ")
	dc.PostCreateCommand = strings.Join(postCreate, " && ")

	var exts []string
	for _, s := range r.Stacks {
		exts = append(exts, vscodeExtensions[s]...)
	}
	if len(exts) > 0 {
		sort.Strings(exts)
		dc.Customizations = map[string]any{"vscode": map[string]any{"extensions": uniq(exts)}}
	}
	if len(dc.Features) == 0 {
		dc.Features = nil
	}

	// services
	compose := ""
	var svcs []analyze.ServiceCheck
	for _, s := range r.Services {
		if s.Kind != "sql" && s.Image != "" && (s.InCompose || s.Confidence == "high") {
			svcs = append(svcs, s)
		}
	}
	existing := ""
	if r.Project != nil {
		existing = r.Project.ExistingCompose
	}
	if len(svcs) > 0 && !opt.NoCompose {
		compose = composeFile(r, svcs, existing)
		dc.Service = "dev"
		dc.WorkspaceFolder = "/workspaces/" + r.Name
		if existing != "" {
			dc.DockerComposeFile = []string{"../" + existing}
			if r.Project.ComposeOverride != "" {
				dc.DockerComposeFile = append(dc.DockerComposeFile, "../"+r.Project.ComposeOverride)
			}
			dc.DockerComposeFile = append(dc.DockerComposeFile, "docker-compose.yml")
		} else {
			dc.DockerComposeFile = []string{"docker-compose.yml"}
		}
		for _, s := range svcs {
			if s.Port > 0 && !containsInt(dc.ForwardPorts, s.Port) {
				dc.ForwardPorts = append(dc.ForwardPorts, s.Port)
			}
		}
	} else {
		dc.Image = BaseImage
	}

	var jb strings.Builder
	enc := json.NewEncoder(&jb)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(dc)
	b := strings.TrimRight(jb.String(), "\n")
	var out strings.Builder
	out.WriteString("// Generated by womm (https://github.com/RehmanaliMomin/womm). Edit freely.\n")
	if summary := detectedSummary(env, svcs); summary != "" {
		out.WriteString("// Detected: " + summary + "\n")
	}
	for _, h := range header {
		out.WriteString("// TODO: " + h + "\n")
	}
	if len(svcs) > 0 && !opt.NoCompose {
		out.WriteString("// Inside the container, services are reachable by name (e.g. " + svcs[0].Host + ":" + strconv.Itoa(svcs[0].Port) + "), not localhost.\n")
	}
	out.WriteString(b)
	out.WriteString("\n")
	return out.String(), compose
}

func detectedSummary(env toolEnv, svcs []analyze.ServiceCheck) string {
	var parts []string
	for _, rt := range env.runtimes {
		s := rt.tool
		if rt.version != "" {
			s += " " + rt.version
		}
		parts = append(parts, s)
	}
	for _, c := range env.external {
		parts = append(parts, c.Key())
	}
	for _, s := range svcs {
		parts = append(parts, s.Kind)
	}
	return strings.Join(parts, ", ")
}

func composeFile(r *analyze.Report, svcs []analyze.ServiceCheck, existing string) string {
	var b strings.Builder
	b.WriteString("# Generated by womm. Local development only: the credentials below are\n# throwaway defaults for containers on your machine, not secrets.\n")
	mount := "..:/workspaces/" + r.Name + ":cached"
	if existing != "" {
		b.WriteString("# Merged with ../" + existing + " (listed first in devcontainer.json), so relative\n# paths here resolve from the project root.\n")
		mount = ".:/workspaces/" + r.Name + ":cached"
	}
	b.WriteString("services:\n")
	b.WriteString("  dev:\n")
	b.WriteString("    image: " + BaseImage + "\n")
	b.WriteString("    volumes:\n      - " + mount + "\n")
	b.WriteString("    command: sleep infinity\n")
	var deps []string
	for _, s := range svcs {
		deps = append(deps, s.Host)
	}
	if len(deps) > 0 {
		b.WriteString("    depends_on:\n")
		for _, d := range deps {
			b.WriteString("      - " + d + "\n")
		}
	}
	for _, s := range svcs {
		if s.InCompose {
			continue // already defined in the project's compose file
		}
		k := detect.KindInfo(s.Kind)
		b.WriteString("\n  " + s.Kind + ":\n")
		b.WriteString("    image: " + s.Image + "\n")
		b.WriteString("    restart: unless-stopped\n")
		if k.Command != "" {
			b.WriteString("    command: " + k.Command + "\n")
		}
		if len(k.Env) > 0 {
			b.WriteString("    environment:\n")
			for _, kv := range k.Env {
				b.WriteString("      " + kv[0] + ": " + strconv.Quote(kv[1]) + "\n")
			}
		}
	}
	return b.String()
}

// ---- mise / nix ---------------------------------------------------------------

func miseToml(r *analyze.Report, env toolEnv) string {
	var b strings.Builder
	b.WriteString("# Generated by womm. `mise install` gets you the same tools as the devcontainer.\n[tools]\n")
	seen := map[string]bool{}
	add := func(name, ver string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		if ver == "" {
			ver = "latest"
		}
		fmt.Fprintf(&b, "%s = %q\n", name, ver)
	}
	for _, rt := range env.runtimes {
		t := catalog.Get(rt.tool)
		if t == nil || t.Mise == "" || rt.provided != "" && rt.tool != "rust" {
			continue
		}
		add(t.Mise, rt.version)
	}
	for _, c := range env.external {
		t := catalog.Get(c.Tool)
		if t == nil || t.Mise == "" {
			continue
		}
		v := ""
		if pv, ok := version.Parse(c.Found); ok && c.Found != "" {
			v = pv.String() // pin what works on this machine
		}
		add(t.Mise, v)
	}
	return b.String()
}

func flake(r *analyze.Report, env toolEnv) string {
	var pkgs []string
	for _, rt := range env.runtimes {
		if a := nixAttr(rt.tool, rt.version); a != "" && !contains(pkgs, a) {
			pkgs = append(pkgs, a)
		}
	}
	for _, c := range env.external {
		if t := catalog.Get(c.Tool); t != nil && t.Nix != "" && !contains(pkgs, t.Nix) {
			pkgs = append(pkgs, t.Nix)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, `# Generated by womm (experimental). Check that the versioned attributes
# exist in your nixpkgs revision; adjust as needed.
{
  description = "Development shell for %s";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in {
      devShells = forAll (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
`, r.Name)
	for _, p := range pkgs {
		b.WriteString("            " + p + "\n")
	}
	b.WriteString(`          ];
        };
      });
    };
}
`)
	return b.String()
}

func nixAttr(tool, ver string) string {
	v, ok := version.Parse(ver)
	switch tool {
	case "node":
		if ok {
			return "nodejs_" + strconv.Itoa(v.Major)
		}
		return "nodejs"
	case "python":
		if ok && v.Parts >= 2 {
			return fmt.Sprintf("python%d%d", v.Major, v.Minor)
		}
		return "python3"
	case "go":
		if ok && v.Parts >= 2 {
			return fmt.Sprintf("go_%d_%d", v.Major, v.Minor)
		}
		return "go"
	case "ruby":
		if ok && v.Parts >= 2 {
			return fmt.Sprintf("ruby_%d_%d", v.Major, v.Minor)
		}
		return "ruby"
	case "java":
		if ok {
			return "jdk" + strconv.Itoa(v.Major)
		}
		return "jdk"
	case "php":
		if ok && v.Parts >= 2 {
			return fmt.Sprintf("php%d%d", v.Major, v.Minor)
		}
		return "php"
	case "rust":
		return "cargo rustc"
	}
	if t := catalog.Get(tool); t != nil {
		return t.Nix
	}
	return ""
}

// ---- .env.example -----------------------------------------------------------

func envExample(r *analyze.Report) File {
	if len(r.Env.Missing) == 0 {
		return File{}
	}
	target := r.Env.ExampleFile
	if target == "" {
		target = ".env.example"
	}
	existing := ""
	if b, err := os.ReadFile(filepath.Join(r.Root, filepath.FromSlash(target))); err == nil {
		existing = string(b)
	}
	var b strings.Builder
	b.WriteString(existing)
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		b.WriteString("\n")
	}
	if existing != "" {
		b.WriteString("\n")
	}
	b.WriteString("# Added by womm: read by the code but missing from this file.\n# Values are intentionally blank. Never commit real secrets.\n")
	for _, m := range r.Env.Missing {
		b.WriteString("# used at " + m.At + "\n")
		b.WriteString(m.Name + "=\n")
	}
	return File{Path: target, Content: b.String(), Why: "documents env var names (no values)"}
}

// ---- womm.json ----------------------------------------------------------------

func buildSpec(r *analyze.Report, env toolEnv, opt Options) *spec.Spec {
	s := &spec.Spec{Version: 1, Generator: "womm " + opt.Version}
	if opt.Version == "" {
		s.Generator = "womm"
	}
	for _, t := range r.Tools {
		st := spec.Tool{Name: t.Tool, Version: t.Required, Source: t.Source}
		if t.Required == "" && t.Status == analyze.Unpinned && t.Found != "" {
			// pin the runtime that works on this machine, at the
			// granularity that matters for it
			if v, ok := version.Parse(t.Found); ok {
				ct := catalog.Get(t.Tool)
				st.Version = strconv.Itoa(v.Major)
				if ct != nil && ct.CompatParts >= 2 {
					st.Version = v.Short()
				}
				st.Source = "observed on the machine that ran womm init"
				st.Observed = t.Found
			}
		}
		s.Tools = append(s.Tools, st)
	}
	for _, c := range env.external {
		st := spec.Tool{Name: c.Tool, Observed: c.Found}
		if len(c.UsedAt) > 0 {
			st.Source = "used at " + c.UsedAt[0]
		}
		s.Tools = append(s.Tools, st)
	}
	for _, u := range env.unknown {
		s.Tools = append(s.Tools, spec.Tool{Name: u, Bins: []string{u}, Source: "used by project scripts"})
	}
	for _, sv := range r.Services {
		if sv.Kind == "sql" || !(sv.InCompose || sv.Confidence == "high") {
			continue
		}
		s.Services = append(s.Services, spec.Service{Kind: sv.Kind, Image: sv.Image, Port: sv.Port})
	}
	if r.Project != nil {
		for name := range r.Project.Env.Used {
			s.Env = append(s.Env, name)
		}
		for name := range r.Project.Env.Documented {
			if !contains(s.Env, name) {
				s.Env = append(s.Env, name)
			}
		}
		sort.Strings(s.Env)
	}
	s.Setup = strings.Join(r.Setup, " && ")
	if len(r.Test) > 0 {
		s.Test = r.Test[0]
	}
	return s
}

// ---- helpers --------------------------------------------------------------------

func versionSuffix(v string) string {
	if v == "" {
		return ""
	}
	return "@" + v
}

func pipVersion(v string) string {
	if v == "" {
		return ""
	}
	if _, err := strconv.Atoi(strings.ReplaceAll(v, ".", "")); err == nil {
		return "==" + v + strings.Repeat(".*", boolInt(strings.Count(v, ".") < 2))
	}
	return ""
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func majorOnly(v string) string {
	if v == "" {
		return ""
	}
	return strings.SplitN(v, ".", 2)[0]
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func containsInt(xs []int, n int) bool {
	for _, x := range xs {
		if x == n {
			return true
		}
	}
	return false
}

func appendOnce(xs []string, s string) []string {
	if s == "" || contains(xs, s) {
		return xs
	}
	return append(xs, s)
}

func uniq(xs []string) []string {
	var out []string
	for _, x := range xs {
		out = appendOnce(out, x)
	}
	return out
}
