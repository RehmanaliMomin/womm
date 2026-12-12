package detect

import (
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/RehmanaliMomin/womm/internal/catalog"
)

var (
	fromRe     = regexp.MustCompile(`(?im)^\s*FROM\s+(?:--platform=\S+\s+)?(\S+)`)
	argRe      = regexp.MustCompile(`(?im)^\s*ARG\s+([A-Za-z_][A-Za-z0-9_]*)=("?)([^"\s]+)("?)`)
	runRe      = regexp.MustCompile(`(?im)^\s*RUN\s+`)
	leadVerRe  = regexp.MustCompile(`^v?([0-9]+(?:\.[0-9]+){0,2})`)
	jdkInTagRe = regexp.MustCompile(`(?:temurin|jdk|openjdk|corretto|zulu|java)-?([0-9]{1,2})\b`)
	composeVar = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?:[:?-][^}]*)?\}`)
	// ${VAR}, ${VAR:?err}, ${VAR?err}: no default value, so the variable is required
	composeRequiredVar = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::?\?[^}]*)?\}`)
)

// imageTools maps Docker image repositories to (tool, isRuntimeImage).
var imageTools = map[string]string{
	"node": "node", "golang": "go", "python": "python", "ruby": "ruby", "rust": "rust",
	"openjdk": "java", "eclipse-temurin": "java", "amazoncorretto": "java", "azul/zulu-openjdk": "java",
	"maven": "maven", "gradle": "gradle", "php": "php", "composer": "composer", "denoland/deno": "deno",
	"oven/bun": "bun", "mcr.microsoft.com/dotnet/sdk": "dotnet", "elixir": "elixir", "erlang": "erlang",
	"cimg/node": "node", "cimg/go": "go", "cimg/python": "python", "cimg/ruby": "ruby", "cimg/rust": "rust",
	"cimg/openjdk": "java", "cimg/php": "php", "circleci/node": "node", "circleci/python": "python",
	"swift": "swift", "dart": "flutter", "haskell": "ghc", "julia": "julia", "zig": "zig",
}

// splitImage splits "docker.io/library/node:18-alpine@sha256:.." into ("node", "18-alpine").
func splitImage(img string) (repo, tag string) {
	img = strings.SplitN(img, "@", 2)[0]
	if i := strings.LastIndex(img, ":"); i > strings.LastIndex(img, "/") {
		repo, tag = img[:i], img[i+1:]
	} else {
		repo = img
	}
	repo = strings.TrimPrefix(repo, "docker.io/")
	repo = strings.TrimPrefix(repo, "library/")
	return strings.ToLower(repo), tag
}

// imageHint records the runtime version implied by a Docker image.
func (p *Project) imageHint(img string, src Source) {
	repo, tag := splitImage(img)
	tool, ok := imageTools[repo]
	if !ok {
		return
	}
	if m := leadVerRe.FindStringSubmatch(tag); m != nil {
		v := m[1]
		if tool == "java" {
			v = javaMajor(v)
		}
		src.Note = strings.TrimSpace("image " + repo + ":" + tag + " " + src.Note)
		p.require(tool, v, Hint, src)
	} else if tool != "" {
		p.evidence(tool, src)
	}
	// maven:3.9-eclipse-temurin-17, gradle:8.5-jdk17
	if tool == "maven" || tool == "gradle" {
		if m := jdkInTagRe.FindStringSubmatch(tag); m != nil {
			p.require("java", m[1], Hint, Source{File: src.File, Line: src.Line, Note: "image " + repo + ":" + tag})
		}
	}
}

func (p *Project) detectDocker() {
	for _, f := range p.filesNamed(func(b string) bool {
		lb := strings.ToLower(b)
		return lb == "dockerfile" || strings.HasPrefix(lb, "dockerfile.") || strings.HasSuffix(lb, ".dockerfile") || lb == "containerfile"
	}, 3) {
		if strings.HasPrefix(f, ".devcontainer/") {
			continue
		}
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.stack("docker")
		args := map[string]string{}
		for _, m := range argRe.FindAllStringSubmatch(content, -1) {
			args[m[1]] = m[3]
		}
		for _, m := range fromRe.FindAllStringSubmatch(content, -1) {
			img := composeVar.ReplaceAllStringFunc(m[1], func(v string) string {
				name := composeVar.FindStringSubmatch(v)[1]
				return args[name]
			})
			img = regexp.MustCompile(`\$([A-Za-z_][A-Za-z0-9_]*)`).ReplaceAllStringFunc(img, func(v string) string { return args[v[1:]] })
			p.imageHint(img, Source{File: f, Line: lineOf(content, m[0], 1)})
		}
		// RUN instructions only declare things (they run inside the image)
		lines := strings.Split(content, "\n")
		for i := 0; i < len(lines); i++ {
			if loc := runRe.FindStringIndex(lines[i]); loc != nil {
				start := i + 1
				cmd := lines[i][loc[1]:]
				for strings.HasSuffix(strings.TrimSpace(cmd), "\\") && i+1 < len(lines) {
					cmd = strings.TrimSuffix(strings.TrimSpace(cmd), "\\") + " " + strings.TrimSpace(lines[i+1])
					i++
				}
				p.addScript(cmd, f, start, ctxDocker)
			}
		}
	}
	p.detectCompose()
	p.detectDevcontainer()
	p.detectBrewfile()
}

var composePreference = map[string]int{"docker-compose.yml": 0, "docker-compose.yaml": 1, "compose.yml": 2, "compose.yaml": 3}

func (p *Project) detectCompose() {
	files := p.filesNamed(func(b string) bool {
		lb := strings.ToLower(b)
		return (strings.HasPrefix(lb, "docker-compose") || strings.HasPrefix(lb, "compose")) && (strings.HasSuffix(lb, ".yml") || strings.HasSuffix(lb, ".yaml"))
	}, 2)
	rank := func(f string) int {
		if path.Dir(f) != "." {
			return 10
		}
		if r, ok := composePreference[strings.ToLower(f)]; ok {
			return r
		}
		return 5
	}
	sort.SliceStable(files, func(i, j int) bool { return rank(files[i]) < rank(files[j]) })
	for _, f := range files {
		if strings.HasPrefix(f, ".devcontainer/") {
			continue
		}
		content, ok := p.read(f)
		if !ok {
			continue
		}
		var doc yaml.Node
		if yaml.Unmarshal([]byte(content), &doc) != nil {
			continue
		}
		p.stack("docker")
		p.declare("docker", Source{File: f, Note: "compose file"})
		// services count as "in compose" only for the one root compose file
		// that the generated devcontainer will merge with
		candidate := path.Dir(f) == "." && (p.ExistingCompose == "" || p.ExistingCompose == f || f == overrideFor(p.ExistingCompose))
		infra := 0
		forEachMap(mapGet(docRoot(&doc), "services"), func(name string, svc *yaml.Node) {
			img := mapGet(svc, "image")
			if img == nil || mapGet(svc, "build") != nil {
				return // the app itself
			}
			kind, port := serviceForImage(img.Value)
			if kind == "" {
				return
			}
			infra++
			s := p.service(kind)
			if s.Image == "" {
				s.Image = composeVar.ReplaceAllString(img.Value, "")
			}
			if candidate && s.Compose == "" {
				s.Compose = name
			}
			if hp := hostPort(mapGet(svc, "ports")); hp > 0 {
				port = hp
			}
			if s.Port == 0 {
				s.Port = port
			}
			s.Evidence = appendSource(s.Evidence, Source{File: f, Line: img.Line, Note: "compose service " + name})
		})
		if infra > 0 && candidate && p.ExistingCompose == "" {
			p.ExistingCompose = f
			if o := overrideFor(f); p.has(o) {
				// docker compose merges X.override.yml automatically; so do we
				p.ComposeOverride = o
			}
		}
		// ${VAR} interpolations without a default are names the stack needs
		for i, line := range strings.Split(content, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			for _, m := range composeRequiredVar.FindAllStringSubmatch(line, -1) {
				p.useEnv(m[1], Source{File: f, Line: i + 1}, false)
			}
		}
	}
}

// overrideFor returns the conventional override file for a compose file.
func overrideFor(f string) string {
	if f == "" {
		return ""
	}
	ext := path.Ext(f)
	return strings.TrimSuffix(f, ext) + ".override" + ext
}

// hostPort extracts the first published port mapping's container port.
func hostPort(ports *yaml.Node) int {
	for _, it := range seqItems(ports) {
		v := it.Value
		if t := mapGet(it, "target"); t != nil {
			v = t.Value
		}
		parts := strings.Split(strings.SplitN(v, "/", 2)[0], ":")
		if n, err := strconv.Atoi(parts[len(parts)-1]); err == nil {
			return n
		}
	}
	return 0
}

// detectDevcontainer reads an existing devcontainer definition: its
// features declare tools, its lifecycle commands may install more.
func (p *Project) detectDevcontainer() {
	for _, f := range []string{".devcontainer/devcontainer.json", ".devcontainer.json"} {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.ExistingDevcontainer = f
		var dc map[string]any
		if err := json.Unmarshal([]byte(StripJSONC(content)), &dc); err != nil {
			p.note("could not parse %s: %v", f, err)
			continue
		}
		if img, ok := dc["image"].(string); ok && !IsGenerated(content) {
			p.imageHint(img, Source{File: f, Line: lineOf(content, `"image"`, 1)})
		}
		for ref, opts := range asMap(dc["features"]) {
			name := featureTool(ref)
			if name == "" {
				continue
			}
			src := Source{File: f, Line: lineOf(content, ref, 1), Note: "devcontainer feature"}
			p.declareTool(name, src)
			if IsGenerated(content) {
				// womm's own output declares tools but is not a new requirement
			} else if v, ok := asMap(opts)["version"].(string); ok && v != "" && v != "latest" && v != "lts" && v != "os-provided" && v != "none" {
				p.require(name, v, Hint, src)
			} else if s, ok := opts.(string); ok && s != "" && s != "latest" {
				p.require(name, s, Hint, src)
			}
			if name == "java" {
				if asMap(opts)["installMaven"] == "true" || asMap(opts)["installMaven"] == true {
					p.declareTool("maven", src)
				}
				if asMap(opts)["installGradle"] == "true" || asMap(opts)["installGradle"] == true {
					p.declareTool("gradle", src)
				}
			}
		}
		for _, key := range []string{"onCreateCommand", "updateContentCommand", "postCreateCommand", "postStartCommand"} {
			for _, cmd := range lifecycleCommands(dc[key]) {
				p.addScript(cmd, f, lineOf(content, key, 1), ctxDocker)
			}
		}
	}
}

// featureTool maps "ghcr.io/devcontainers/features/node:1" to "node".
func featureTool(ref string) string {
	base := path.Base(strings.SplitN(ref, ":", 2)[0])
	switch base {
	case "docker-in-docker", "docker-outside-of-docker", "docker-from-docker":
		return "docker"
	case "kubectl-helm-minikube":
		return "kubectl"
	case "github-cli":
		return "gh"
	case "aws-cli":
		return "aws"
	case "azure-cli":
		return "az"
	case "common-utils", "git", "sshd", "desktop-lite":
		return ""
	}
	return catalog.Canonical(base)
}

func lifecycleCommands(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var parts []string
		for _, it := range x {
			parts = append(parts, toString(it))
		}
		return []string{strings.Join(parts, " ")}
	case map[string]any:
		var out []string
		for _, it := range x {
			out = append(out, lifecycleCommands(it)...)
		}
		return out
	}
	return nil
}

func toString(v any) string {
	s, _ := v.(string)
	return s
}

func (p *Project) detectBrewfile() {
	re := regexp.MustCompile(`(?m)^\s*(brew|cask)\s+["']([^"']+)["']`)
	for _, f := range p.filesNamed(named("Brewfile"), 1) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		for _, m := range re.FindAllStringSubmatch(content, -1) {
			src := Source{File: f, Line: lineOf(content, m[0], 1), Note: "Brewfile"}
			pkg := path.Base(m[2])
			for _, b := range catalog.PackageToBins(pkg) {
				p.declare(b, src)
			}
			p.declareTool(pkg, src)
		}
	}
}

// StripJSONC removes // and /* */ comments and trailing commas so that
// devcontainer.json (JSON with comments) can be parsed with encoding/json.
func StripJSONC(s string) string {
	var b strings.Builder
	inStr, esc := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			b.WriteByte(c)
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch {
		case c == '"':
			inStr = true
			b.WriteByte(c)
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			for i < len(s) && s[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i++
		default:
			b.WriteByte(c)
		}
	}
	return regexp.MustCompile(`,(\s*[}\]])`).ReplaceAllString(b.String(), "$1")
}
