package detect

import (
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

var matrixRefRe = regexp.MustCompile(`\$\{\{\s*matrix\.([A-Za-z0-9_-]+)\s*\}\}`)

// setupActions maps GitHub Actions that install a toolchain to the tool
// and the `with:` key that carries the version.
var setupActions = map[string][2]string{
	"actions/setup-node":            {"node", "node-version"},
	"actions/setup-go":              {"go", "go-version"},
	"actions/setup-python":          {"python", "python-version"},
	"ruby/setup-ruby":               {"ruby", "ruby-version"},
	"actions/setup-java":            {"java", "java-version"},
	"actions/setup-dotnet":          {"dotnet", "dotnet-version"},
	"dtolnay/rust-toolchain":        {"rust", "toolchain"},
	"actions-rs/toolchain":          {"rust", "toolchain"},
	"pnpm/action-setup":             {"pnpm", "version"},
	"oven-sh/setup-bun":             {"bun", "bun-version"},
	"denoland/setup-deno":           {"deno", "deno-version"},
	"shivammathur/setup-php":        {"php", "php-version"},
	"erlef/setup-beam":              {"elixir", "elixir-version"},
	"astral-sh/setup-uv":            {"uv", "version"},
	"snok/install-poetry":           {"poetry", "version"},
	"arduino/setup-protoc":          {"protoc", "version"},
	"bufbuild/buf-setup-action":     {"buf", "version"},
	"bufbuild/buf-action":           {"buf", "version"},
	"golangci/golangci-lint-action": {"golangci-lint", "version"},
	"hashicorp/setup-terraform":     {"terraform", "terraform_version"},
	"opentofu/setup-opentofu":       {"tofu", "tofu_version"},
	"azure/setup-helm":              {"helm", "version"},
	"azure/setup-kubectl":           {"kubectl", "version"},
	"jdx/mise-action":               {"mise", "version"},
	"extractions/setup-just":        {"just", "just-version"},
	"arduino/setup-task":            {"task", "version"},
	"goreleaser/goreleaser-action":  {"goreleaser", "version"},
	"supabase/setup-cli":            {"supabase", "version"},
	"federicocarboni/setup-ffmpeg":  {"ffmpeg", "ffmpeg-version"},
	"docker/setup-buildx-action":    {"docker", ""},
	"gradle/actions/setup-gradle":   {"gradle", "gradle-version"},
	"gradle/gradle-build-action":    {"gradle", "gradle-version"},
	"aws-actions/setup-sam":         {"sam", ""},
	"pulumi/actions":                {"pulumi", ""},
	"cachix/install-nix-action":     {"nix", ""},
	"mlugg/setup-zig":               {"zig", "version"},
}

// runtimeTools are the tools whose CI versions are worth reporting as hints.
var runtimeTools = map[string]bool{
	"node": true, "go": true, "python": true, "ruby": true, "java": true, "dotnet": true, "rust": true,
	"pnpm": true, "bun": true, "deno": true, "php": true, "elixir": true,
}

func (p *Project) detectCI() {
	for _, f := range p.files {
		if !strings.HasPrefix(f, ".github/workflows/") || !(strings.HasSuffix(f, ".yml") || strings.HasSuffix(f, ".yaml")) {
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
		forEachMap(mapGet(docRoot(&doc), "jobs"), func(_ string, job *yaml.Node) {
			matrix := map[string][]string{}
			forEachMap(mapGet(mapGet(job, "strategy"), "matrix"), func(k string, v *yaml.Node) {
				matrix[k] = scalarStrings(v)
			})
			if c := mapGet(job, "container"); c != nil {
				img := c
				if c.Kind == yaml.MappingNode {
					img = mapGet(c, "image")
				}
				if img != nil {
					p.imageHint(img.Value, Source{File: f, Line: img.Line, Note: "CI container"})
				}
			}
			forEachMap(mapGet(job, "services"), func(name string, svc *yaml.Node) {
				if img := mapGet(svc, "image"); img != nil {
					p.ciService(img.Value, Source{File: f, Line: img.Line, Note: "CI service " + name})
				}
			})
			for _, step := range seqItems(mapGet(job, "steps")) {
				if uses := mapGet(step, "uses"); uses != nil {
					p.ciAction(uses.Value, mapGet(step, "with"), matrix, Source{File: f, Line: uses.Line, Note: "CI"})
				}
				if run := mapGet(step, "run"); run != nil && run.Kind == yaml.ScalarNode {
					p.addScript(stripGHAExpr(run.Value), f, scalarLine(run), ctxCI)
				}
			}
		})
	}
	p.detectGitLab()
	p.detectCircle()
}

func stripGHAExpr(s string) string {
	return regexp.MustCompile(`\$\{\{[^}]*\}\}`).ReplaceAllString(s, "x")
}

func (p *Project) ciAction(uses string, with *yaml.Node, matrix map[string][]string, src Source) {
	name, ref, _ := strings.Cut(uses, "@")
	lname := strings.ToLower(name)
	spec, ok := setupActions[lname]
	if !ok {
		if lname == "taiki-e/install-action" {
			if t := mapGet(with, "tool"); t != nil {
				for _, tool := range strings.Split(t.Value, ",") {
					tool = strings.TrimSpace(strings.SplitN(tool, "@", 2)[0])
					if tool != "" {
						p.declareTool(tool, src)
					}
				}
			} else if ref != "" && !strings.HasPrefix(ref, "v") {
				p.declareTool(ref, src)
			}
		}
		return
	}
	tool, key := spec[0], spec[1]
	src.Note = "CI " + name
	p.declareTool(tool, src)
	if tool == "php" {
		if t := mapGet(with, "tools"); t != nil {
			for _, x := range strings.Split(t.Value, ",") {
				p.declareTool(strings.TrimSpace(strings.SplitN(x, ":", 2)[0]), src)
			}
		}
	}
	if !runtimeTools[tool] {
		return
	}
	var versions []string
	if key != "" {
		if v := mapGet(with, key); v != nil {
			src.Line = v.Line
			for _, raw := range append(scalarStrings(v), "") {
				if raw == "" {
					continue
				}
				if m := matrixRefRe.FindStringSubmatch(raw); m != nil {
					versions = append(versions, matrix[m[1]]...)
				} else if !strings.Contains(raw, "${{") {
					versions = append(versions, raw)
				}
			}
		}
	}
	// dtolnay/rust-toolchain@1.75 carries the version in the ref
	if tool == "rust" && len(versions) == 0 && ref != "" && ref != "master" && !strings.HasPrefix(ref, "v") {
		versions = append(versions, ref)
	}
	var clean []string
	for _, v := range versions {
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if v == "" || strings.Contains(v, "/") && !strings.HasPrefix(v, "lts/") || strings.HasPrefix(v, ".") {
			continue // version files are read directly
		}
		if tool == "java" {
			v = javaMajor(v)
		}
		clean = append(clean, v)
	}
	if len(clean) > 0 {
		p.require(tool, strings.Join(clean, " || "), Hint, src)
	} else {
		p.evidence(tool, src)
	}
}

func (p *Project) ciService(img string, src Source) {
	kind, port := serviceForImage(img)
	if kind == "" {
		return
	}
	s := p.service(kind)
	if s.Image == "" {
		s.Image = img
	}
	if s.Port == 0 {
		s.Port = port
	}
	s.Evidence = appendSource(s.Evidence, src)
}

func (p *Project) detectGitLab() {
	content, ok := p.read(".gitlab-ci.yml")
	if !ok {
		return
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(content), &doc) != nil {
		return
	}
	root := docRoot(&doc)
	handleJob := func(job *yaml.Node) {
		if img := mapGet(job, "image"); img != nil {
			if img.Kind == yaml.MappingNode {
				img = mapGet(img, "name")
			}
			if img != nil {
				p.imageHint(img.Value, Source{File: ".gitlab-ci.yml", Line: img.Line, Note: "CI image"})
			}
		}
		for _, svc := range seqItems(mapGet(job, "services")) {
			v := svc
			if svc.Kind == yaml.MappingNode {
				v = mapGet(svc, "name")
			}
			if v != nil {
				p.ciService(v.Value, Source{File: ".gitlab-ci.yml", Line: v.Line, Note: "CI service"})
			}
		}
		for _, key := range []string{"before_script", "script", "after_script"} {
			for _, line := range seqItems(mapGet(job, key)) {
				if line.Kind == yaml.ScalarNode {
					p.addScript(line.Value, ".gitlab-ci.yml", scalarLine(line), ctxCI)
				}
			}
		}
	}
	handleJob(root)
	forEachMap(root, func(_ string, v *yaml.Node) {
		if v.Kind == yaml.MappingNode {
			handleJob(v)
		}
	})
}

func (p *Project) detectCircle() {
	content, ok := p.read(".circleci/config.yml")
	if !ok {
		return
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(content), &doc) != nil {
		return
	}
	f := ".circleci/config.yml"
	forEachMap(mapGet(docRoot(&doc), "jobs"), func(_ string, job *yaml.Node) {
		for i, d := range seqItems(mapGet(job, "docker")) {
			if img := mapGet(d, "image"); img != nil {
				if i == 0 {
					p.imageHint(img.Value, Source{File: f, Line: img.Line, Note: "CI image"})
				} else {
					p.ciService(img.Value, Source{File: f, Line: img.Line, Note: "CI service"})
				}
			}
		}
		for _, step := range seqItems(mapGet(job, "steps")) {
			run := mapGet(step, "run")
			if run == nil {
				continue
			}
			if run.Kind == yaml.MappingNode {
				run = mapGet(run, "command")
			}
			if run != nil && run.Kind == yaml.ScalarNode {
				p.addScript(run.Value, f, scalarLine(run), ctxCI)
			}
		}
	})
}
