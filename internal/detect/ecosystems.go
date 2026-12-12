package detect

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

var (
	pyReqNameRe     = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)`)
	pyRequiresRe    = regexp.MustCompile(`python_requires\s*=\s*['"]([^'"]+)['"]`)
	pyRequiresCfgRe = regexp.MustCompile(`(?m)^\s*python_requires\s*=\s*(.+)$`)
	gemfileRubyRe   = regexp.MustCompile(`(?m)^\s*ruby\s+['"]([^'"]+)['"]`)
	gemRe           = regexp.MustCompile(`(?m)^\s*gem\s+['"]([^'"]+)['"]`)
	lockRubyRe      = regexp.MustCompile(`(?m)^RUBY VERSION\s*\n\s+ruby\s+([0-9][^\s]*)`)
	lockBundlerRe   = regexp.MustCompile(`(?m)^BUNDLED WITH\s*\n\s+([0-9][^\s]*)`)
	lockSpecRe      = regexp.MustCompile(`(?m)^    ([A-Za-z0-9_.-]+) \(`)
	goDirectiveRe   = regexp.MustCompile(`(?m)^go\s+([0-9][0-9.]*)`)
	goToolchainRe   = regexp.MustCompile(`(?m)^toolchain\s+go([0-9][0-9.]*)`)
	goRequireRe     = regexp.MustCompile(`(?m)^\s*(?:require\s+)?([a-z0-9][a-z0-9.-]*\.[a-z]+/[^\s]+)\s+v[0-9]`)
	goImportBlankRe = regexp.MustCompile(`_\s+"([^"]+)"`)
)

// ---- Python ---------------------------------------------------------------

func (p *Project) detectPython() {
	for _, f := range p.filesNamed(named(".python-version"), 2) {
		if c, ok := p.read(f); ok {
			if v := firstToken(c); v != "" && !strings.HasPrefix(v, "pypy") {
				p.stack("python")
				p.require("python", v, Pin, Source{File: f, Line: 1})
			}
		}
	}
	for _, f := range p.filesNamed(named("runtime.txt"), 1) {
		if c, ok := p.read(f); ok {
			if v := strings.TrimPrefix(firstToken(c), "python-"); v != firstToken(c) {
				p.stack("python")
				p.require("python", v, Pin, Source{File: f, Line: 1, Note: "runtime.txt"})
			}
		}
	}
	for _, f := range p.filesNamed(named("pyproject.toml"), 2) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.stack("python")
		p.evidence("python", Source{File: f})
		var doc map[string]any
		if _, err := toml.Decode(content, &doc); err != nil {
			p.note("could not parse %s: %v", f, err)
			continue
		}
		if rp, ok := dig(doc, "project", "requires-python").(string); ok {
			p.require("python", rp, Manifest, Source{File: f, Line: lineOf(content, "requires-python", 1), Note: "requires-python"})
		}
		for _, d := range strList(dig(doc, "project", "dependencies")) {
			p.addPyDep(d)
		}
		for _, v := range asMap(dig(doc, "project", "optional-dependencies")) {
			for _, d := range strList(v) {
				p.addPyDep(d)
			}
		}
		for _, v := range asMap(dig(doc, "dependency-groups")) {
			for _, d := range strList(v) {
				p.addPyDep(d)
			}
		}
		if poetry := asMap(dig(doc, "tool", "poetry")); poetry != nil {
			p.evidence("poetry", Source{File: f, Line: lineOf(content, "[tool.poetry", 1)})
			deps := asMap(poetry["dependencies"])
			if py, ok := deps["python"].(string); ok {
				p.require("python", py, Manifest, Source{File: f, Line: lineOf(content, "python =", lineOf(content, "[tool.poetry.dependencies]", 1)), Note: "tool.poetry"})
			}
			for name := range deps {
				p.Deps.Python[normPy(name)] = true
			}
			for name := range asMap(poetry["dev-dependencies"]) {
				p.Deps.Python[normPy(name)] = true
			}
			for _, g := range asMap(poetry["group"]) {
				for name := range asMap(dig(asMap(g), "dependencies")) {
					p.Deps.Python[normPy(name)] = true
				}
			}
		}
		if asMap(dig(doc, "tool", "uv")) != nil {
			p.evidence("uv", Source{File: f, Line: lineOf(content, "[tool.uv", 1)})
			for _, d := range strList(dig(doc, "tool", "uv", "dev-dependencies")) {
				p.addPyDep(d)
			}
		}
		if asMap(dig(doc, "tool", "pdm")) != nil {
			p.evidence("pdm", Source{File: f, Line: lineOf(content, "[tool.pdm", 1)})
		}
		if asMap(dig(doc, "tool", "hatch")) != nil {
			p.evidence("hatch", Source{File: f, Line: lineOf(content, "[tool.hatch", 1)})
		}
		for _, d := range strList(dig(doc, "build-system", "requires")) {
			p.addPyDep(d)
		}
		// tools configured in pyproject are, in practice, declared dev deps
		for tool := range asMap(dig(doc, "tool")) {
			switch tool {
			case "pytest", "black", "ruff", "mypy", "isort", "pylint", "coverage", "tox", "nox":
				p.Deps.Python[tool] = true
			}
		}
	}
	for _, f := range p.filesNamed(func(b string) bool {
		return (strings.HasPrefix(b, "requirements") && strings.HasSuffix(b, ".txt")) || b == "constraints.txt"
	}, 2) {
		p.stack("python")
		p.evidence("python", Source{File: f})
		if c, ok := p.read(f); ok {
			for _, line := range strings.Split(c, "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
					continue
				}
				p.addPyDep(line)
			}
		}
	}
	for _, f := range p.files {
		if strings.HasPrefix(f, "requirements/") && strings.HasSuffix(f, ".txt") {
			if c, ok := p.read(f); ok {
				for _, line := range strings.Split(c, "\n") {
					if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "-") {
						p.addPyDep(line)
					}
				}
			}
		}
	}
	for _, f := range p.filesNamed(named("Pipfile"), 1) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.stack("python")
		p.evidence("pipenv", Source{File: f})
		var doc map[string]any
		if _, err := toml.Decode(content, &doc); err == nil {
			if v, ok := dig(doc, "requires", "python_version").(string); ok {
				p.require("python", v, Manifest, Source{File: f, Line: lineOf(content, "python_version", 1)})
			}
			for _, sec := range []string{"packages", "dev-packages"} {
				for name := range asMap(doc[sec]) {
					p.Deps.Python[normPy(name)] = true
				}
			}
		}
	}
	for _, f := range p.filesNamed(named("setup.py", "setup.cfg"), 1) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.stack("python")
		p.evidence("python", Source{File: f})
		re := pyRequiresRe
		if strings.HasSuffix(f, ".cfg") {
			re = pyRequiresCfgRe
		}
		if m := re.FindStringSubmatch(content); m != nil {
			p.require("python", strings.TrimSpace(m[1]), Manifest, Source{File: f, Line: lineOf(content, "python_requires", 1)})
		}
	}
	for _, f := range p.filesNamed(named("uv.lock"), 1) {
		p.evidence("uv", Source{File: f})
	}
	for _, f := range p.filesNamed(named("poetry.lock"), 1) {
		p.evidence("poetry", Source{File: f})
	}
	for _, f := range p.filesNamed(named("pdm.lock"), 1) {
		p.evidence("pdm", Source{File: f})
	}
	for _, f := range p.filesNamed(named("tox.ini"), 1) {
		p.Deps.Python["tox"] = true
		p.evidence("python", Source{File: f})
	}
	for _, f := range p.filesNamed(named("environment.yml", "environment.yaml"), 1) {
		if c, ok := p.read(f); ok {
			p.stack("python")
			p.evidence("conda", Source{File: f})
			if m := regexp.MustCompile(`(?m)^\s*-\s*python\s*=+\s*([0-9.]+)`).FindStringSubmatch(c); m != nil {
				p.require("python", m[1], Manifest, Source{File: f, Line: lineOf(c, "python", 1), Note: "conda"})
			}
		}
	}
	if p.has(".pre-commit-config.yaml") {
		p.declare("pre-commit", Source{File: ".pre-commit-config.yaml", Note: "pre-commit config"})
	}
}

func (p *Project) addPyDep(spec string) {
	if m := pyReqNameRe.FindStringSubmatch(spec); m != nil {
		p.Deps.Python[normPy(m[1])] = true
	}
}

func normPy(n string) string {
	return strings.ToLower(strings.NewReplacer("_", "-", ".", "-").Replace(n))
}

// ---- Go -----------------------------------------------------------------------

func (p *Project) detectGo() {
	for _, f := range p.filesNamed(named("go.mod", "go.work"), 3) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.stack("go")
		p.evidence("go", Source{File: f})
		if m := goDirectiveRe.FindStringSubmatch(content); m != nil {
			p.require("go", ">="+m[1], Manifest, Source{File: f, Line: lineOf(content, "go "+m[1], 1), Note: "go directive"})
		}
		if m := goToolchainRe.FindStringSubmatch(content); m != nil {
			p.require("go", ">="+m[1], Hint, Source{File: f, Line: lineOf(content, "toolchain go", 1), Note: "toolchain directive (auto-downloaded with GOTOOLCHAIN=auto)"})
		}
		for _, m := range goRequireRe.FindAllStringSubmatch(content, -1) {
			p.Deps.Go[m[1]] = true
		}
		// Go 1.24 tool directives
		inTool := false
		for i, line := range strings.Split(content, "\n") {
			t := strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(t, "tool ("):
				inTool = true
				continue
			case inTool && t == ")":
				inTool = false
				continue
			}
			if inTool || strings.HasPrefix(t, "tool ") {
				pkg := strings.TrimSpace(strings.TrimPrefix(t, "tool "))
				if pkg != "" && pkg != "(" {
					p.declareGoTool(pkg, Source{File: f, Line: i + 1, Note: "go tool directive"})
				}
			}
		}
	}
	// tools.go pattern
	for _, f := range p.filesNamed(named("tools.go"), 3) {
		if c, ok := p.read(f); ok && strings.Contains(c, "tools") {
			for _, m := range goImportBlankRe.FindAllStringSubmatch(c, -1) {
				p.declareGoTool(m[1], Source{File: f, Line: lineOf(c, m[1], 1), Note: "tools.go"})
			}
		}
	}
}

func (p *Project) declareGoTool(pkg string, src Source) {
	base := path.Base(pkg)
	if regexp.MustCompile(`^v\d+$`).MatchString(base) {
		base = path.Base(path.Dir(pkg))
	}
	p.declare(base, src)
}

// ---- Ruby -------------------------------------------------------------------

func (p *Project) detectRuby() {
	for _, f := range p.filesNamed(named(".ruby-version"), 2) {
		if c, ok := p.read(f); ok {
			if v := strings.TrimPrefix(firstToken(c), "ruby-"); v != "" {
				p.stack("ruby")
				p.require("ruby", v, Pin, Source{File: f, Line: 1})
			}
		}
	}
	for _, f := range p.filesNamed(named("Gemfile", "gems.rb"), 2) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.stack("ruby")
		p.evidence("ruby", Source{File: f})
		p.evidence("bundler", Source{File: f})
		if m := gemfileRubyRe.FindStringSubmatch(content); m != nil {
			p.require("ruby", m[1], Manifest, Source{File: f, Line: lineOf(content, m[0], 1)})
		}
		for _, m := range gemRe.FindAllStringSubmatch(content, -1) {
			p.Deps.Ruby[m[1]] = true
		}
	}
	for _, f := range p.filesNamed(named("Gemfile.lock", "gems.locked"), 2) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		if m := lockRubyRe.FindStringSubmatch(content); m != nil {
			p.require("ruby", strings.SplitN(m[1], "p", 2)[0], Hint, Source{File: f, Line: lineOf(content, "RUBY VERSION", 1) + 1, Note: "lockfile"})
		}
		if m := lockBundlerRe.FindStringSubmatch(content); m != nil {
			p.require("bundler", majorOf(m[1]), Hint, Source{File: f, Line: lineOf(content, "BUNDLED WITH", 1) + 1, Note: "BUNDLED WITH " + m[1]})
		}
		for _, m := range lockSpecRe.FindAllStringSubmatch(content, -1) {
			p.Deps.Ruby[m[1]] = true
		}
	}
}

func majorOf(v string) string {
	return strings.SplitN(v, ".", 2)[0]
}

// ---- Rust -------------------------------------------------------------------

func (p *Project) detectRust() {
	for _, f := range p.filesNamed(named("rust-toolchain.toml", "rust-toolchain"), 2) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.stack("rust")
		channel := ""
		if strings.HasSuffix(f, ".toml") {
			var doc map[string]any
			if _, err := toml.Decode(content, &doc); err == nil {
				channel, _ = dig(doc, "toolchain", "channel").(string)
			}
		} else {
			channel = firstToken(content)
		}
		if channel != "" {
			p.require("rust", channel, Pin, Source{File: f, Line: lineOf(content, channel, 1), Note: "toolchain channel"})
			p.need("rust").Provided = "rustup (rust-toolchain file)"
		}
	}
	for _, f := range p.filesNamed(named("Cargo.toml"), 3) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.stack("rust")
		p.evidence("rust", Source{File: f})
		var doc map[string]any
		if _, err := toml.Decode(content, &doc); err != nil {
			continue
		}
		for _, key := range [][]string{{"package", "rust-version"}, {"workspace", "package", "rust-version"}} {
			if v, ok := dig(doc, key...).(string); ok {
				ln := lineOf(content, `rust-version = "`+v+`"`, 1)
				if ln == 0 {
					ln = lineOf(content, "rust-version", 1)
				}
				p.require("rust", ">="+v, Manifest, Source{File: f, Line: ln, Note: "rust-version (MSRV)"})
			}
		}
		for _, sec := range []string{"dependencies", "dev-dependencies", "build-dependencies"} {
			for name := range asMap(doc[sec]) {
				p.Deps.Rust[name] = true
			}
			for name := range asMap(dig(doc, "workspace", sec)) {
				p.Deps.Rust[name] = true
			}
		}
	}
}

// ---- Java -------------------------------------------------------------------

var (
	pomJavaRe     = regexp.MustCompile(`<(maven\.compiler\.release|maven\.compiler\.source|maven\.compiler\.target|java\.version|release|jdk\.version|java\.release)>\s*([0-9.]+)\s*<`)
	mavenWrapRe   = regexp.MustCompile(`apache-maven-([0-9.]+)-bin`)
	gradleWrapRe  = regexp.MustCompile(`gradle-([0-9.]+)-(?:bin|all)\.zip`)
	gradleJavaRes = []*regexp.Regexp{
		regexp.MustCompile(`JavaLanguageVersion\.of\(\s*([0-9]+)\s*\)`),
		regexp.MustCompile(`jvmToolchain\(\s*([0-9]+)\s*\)`),
		regexp.MustCompile(`(?:source|target)Compatibility\s*=?\s*JavaVersion\.VERSION_([0-9_]+)`),
		regexp.MustCompile(`(?:source|target)Compatibility\s*=?\s*['"]?([0-9.]+)['"]?`),
		regexp.MustCompile(`jvmTarget\s*=?\s*(?:JvmTarget\.JVM_)?['"]?([0-9_.]+)['"]?`),
	}
	sdkmanRe = regexp.MustCompile(`(?m)^\s*(java|maven|gradle|kotlin|sbt)\s*=\s*([0-9][^\s-]*)`)
)

func javaMajor(v string) string {
	v = strings.ReplaceAll(v, "_", ".")
	v = strings.TrimPrefix(v, "1.")
	return strings.SplitN(v, ".", 2)[0]
}

func (p *Project) detectJava() {
	for _, f := range p.filesNamed(named(".java-version"), 1) {
		if c, ok := p.read(f); ok {
			if v := firstToken(c); v != "" {
				p.stack("java")
				p.require("java", javaMajor(v), Pin, Source{File: f, Line: 1})
			}
		}
	}
	for _, f := range p.filesNamed(named(".sdkmanrc"), 1) {
		if c, ok := p.read(f); ok {
			for _, m := range sdkmanRe.FindAllStringSubmatch(c, -1) {
				tool, v := m[1], m[2]
				if tool == "java" {
					v = javaMajor(v)
				}
				p.require(tool, v, Pin, Source{File: f, Line: lineOf(c, m[0], 1), Note: "sdkman"})
			}
		}
	}
	for _, f := range p.filesNamed(named("pom.xml"), 2) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.stack("java")
		p.evidence("java", Source{File: f})
		p.evidence("maven", Source{File: f})
		if m := pomJavaRe.FindStringSubmatch(content); m != nil {
			p.require("java", ">="+javaMajor(m[2]), Manifest, Source{File: f, Line: lineOf(content, m[0], 1), Note: m[1]})
		}
	}
	if p.has("mvnw") || p.has(".mvn/wrapper/maven-wrapper.properties") {
		p.need("maven").Provided = "./mvnw (Maven wrapper)"
		if c, ok := p.read(".mvn/wrapper/maven-wrapper.properties"); ok {
			if m := mavenWrapRe.FindStringSubmatch(c); m != nil {
				p.require("maven", m[1], Pin, Source{File: ".mvn/wrapper/maven-wrapper.properties", Line: lineOf(c, "distributionUrl", 1), Note: "wrapper"})
			}
		}
	}
	for _, f := range p.filesNamed(func(b string) bool {
		return b == "build.gradle" || b == "build.gradle.kts" || b == "settings.gradle" || b == "settings.gradle.kts"
	}, 2) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.stack("java")
		p.evidence("java", Source{File: f})
		p.evidence("gradle", Source{File: f})
		for _, re := range gradleJavaRes {
			if m := re.FindStringSubmatch(content); m != nil {
				p.require("java", ">="+javaMajor(m[1]), Manifest, Source{File: f, Line: lineOf(content, m[0], 1)})
				break
			}
		}
		if strings.Contains(content, "kotlin(") || strings.Contains(content, "org.jetbrains.kotlin") {
			p.stack("kotlin")
		}
	}
	if p.has("gradlew") || p.has("gradle/wrapper/gradle-wrapper.properties") {
		p.need("gradle").Provided = "./gradlew (Gradle wrapper)"
		if c, ok := p.read("gradle/wrapper/gradle-wrapper.properties"); ok {
			if m := gradleWrapRe.FindStringSubmatch(c); m != nil {
				p.require("gradle", m[1], Pin, Source{File: "gradle/wrapper/gradle-wrapper.properties", Line: lineOf(c, "distributionUrl", 1), Note: "wrapper"})
			}
		}
	}
}

// ---- PHP ----------------------------------------------------------------------

func (p *Project) detectPHP() {
	for _, f := range p.filesNamed(named("composer.json"), 2) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		var cj struct {
			Require    map[string]string `json:"require"`
			RequireDev map[string]string `json:"require-dev"`
			Scripts    map[string]any    `json:"scripts"`
		}
		if json.Unmarshal([]byte(content), &cj) != nil {
			continue
		}
		p.stack("php")
		p.evidence("php", Source{File: f})
		p.evidence("composer", Source{File: f})
		if v, ok := cj.Require["php"]; ok {
			p.require("php", v, Manifest, Source{File: f, Line: lineOf(content, `"php"`, 1)})
		}
		for _, m := range []map[string]string{cj.Require, cj.RequireDev} {
			for name := range m {
				p.Deps.PHP[name] = true
				p.Deps.PHP[path.Base(name)] = true
			}
		}
		scriptsLine := lineOf(content, `"scripts"`, 1)
		for name, v := range cj.Scripts {
			p.scripts[name] = true
			ln := lineOf(content, `"`+name+`"`, scriptsLine)
			var cmds []string
			switch x := v.(type) {
			case string:
				cmds = []string{x}
			case []any:
				for _, c := range x {
					if s, ok := c.(string); ok {
						cmds = append(cmds, s)
					}
				}
			}
			for _, c := range cmds {
				if strings.HasPrefix(c, "@") || strings.Contains(c, "::") {
					continue // composer script references / PHP callbacks
				}
				p.addScript(c, f, ln, ctxNPM)
			}
		}
	}
}

// ---- .NET -----------------------------------------------------------------------

var targetFrameworkRe = regexp.MustCompile(`<TargetFrameworks?>\s*net(?:coreapp)?([0-9]+)\.`)

func (p *Project) detectDotnet() {
	if c, ok := p.read("global.json"); ok {
		var gj struct {
			SDK struct {
				Version string `json:"version"`
			} `json:"sdk"`
		}
		if json.Unmarshal([]byte(c), &gj) == nil && gj.SDK.Version != "" {
			p.stack("dotnet")
			p.require("dotnet", gj.SDK.Version, Pin, Source{File: "global.json", Line: lineOf(c, `"version"`, 1)})
		}
	}
	for _, f := range p.filesNamed(func(b string) bool {
		return strings.HasSuffix(b, ".csproj") || strings.HasSuffix(b, ".fsproj") || strings.HasSuffix(b, ".sln")
	}, 3) {
		p.stack("dotnet")
		p.evidence("dotnet", Source{File: f})
		if c, ok := p.read(f); ok {
			if m := targetFrameworkRe.FindStringSubmatch(c); m != nil {
				p.require("dotnet", ">="+m[1], Manifest, Source{File: f, Line: lineOf(c, "TargetFramework", 1)})
			}
		}
	}
}

// ---- Elixir -----------------------------------------------------------------

func (p *Project) detectElixir() {
	if c, ok := p.read("mix.exs"); ok {
		p.stack("elixir")
		p.evidence("elixir", Source{File: "mix.exs"})
		if m := regexp.MustCompile(`elixir:\s*"([^"]+)"`).FindStringSubmatch(c); m != nil {
			p.require("elixir", m[1], Manifest, Source{File: "mix.exs", Line: lineOf(c, "elixir:", 1)})
		}
		for _, m := range regexp.MustCompile(`\{:([a-z0-9_]+),`).FindAllStringSubmatch(c, -1) {
			p.Deps.Elixir[m[1]] = true
		}
	}
}

// ---- generic TOML helpers -------------------------------------------------

func dig(m map[string]any, keys ...string) any {
	var cur any = m
	for _, k := range keys {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[k]
	}
	return cur
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func strList(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, it := range x {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = x
	}
	return out
}
