package detect

import (
	"path"
	"regexp"
	"strings"
)

var envPatterns = map[string][]*regexp.Regexp{
	"js": {
		regexp.MustCompile(`process\.env\.([A-Za-z_][A-Za-z0-9_]*)`),
		regexp.MustCompile(`process\.env\[\s*['"` + "`" + `]([A-Za-z_][A-Za-z0-9_]*)['"` + "`" + `]\s*\]`),
		regexp.MustCompile(`import\.meta\.env\.([A-Za-z_][A-Za-z0-9_]*)`),
		regexp.MustCompile(`Deno\.env\.get\(\s*['"]([A-Za-z_][A-Za-z0-9_]*)['"]`),
		regexp.MustCompile(`Bun\.env\.([A-Za-z_][A-Za-z0-9_]*)`),
	},
	"go": {
		regexp.MustCompile(`os\.(?:Getenv|LookupEnv)\(\s*"([A-Za-z_][A-Za-z0-9_]*)"`),
		regexp.MustCompile("`[^`]*\\benv(?:config)?:\"([A-Z_][A-Z0-9_]*)"),
	},
	"py": {
		regexp.MustCompile(`os\.environ\[\s*['"]([A-Za-z_][A-Za-z0-9_]*)['"]`),
		regexp.MustCompile(`(?:os\.)?environ\.get\(\s*['"]([A-Za-z_][A-Za-z0-9_]*)['"]`),
		regexp.MustCompile(`os\.getenv\(\s*['"]([A-Za-z_][A-Za-z0-9_]*)['"]`),
		regexp.MustCompile(`\benv(?:\.(?:str|int|bool|list|float|url|db_url|json))?\(\s*['"]([A-Z_][A-Z0-9_]*)['"]`),
	},
	"rb": {
		regexp.MustCompile(`ENV\[\s*['"]([A-Za-z_][A-Za-z0-9_]*)['"]\s*\]`),
		regexp.MustCompile(`ENV\.fetch\(\s*['"]([A-Za-z_][A-Za-z0-9_]*)['"]`),
	},
	"rs": {
		regexp.MustCompile(`env::var(?:_os)?\(\s*"([A-Za-z_][A-Za-z0-9_]*)"`),
		regexp.MustCompile(`(?:option_)?env!\(\s*"([A-Za-z_][A-Za-z0-9_]*)"`),
	},
	"jvm": {
		regexp.MustCompile(`System\.getenv\(\s*"([A-Za-z_][A-Za-z0-9_]*)"`),
	},
	"php": {
		regexp.MustCompile(`getenv\(\s*['"]([A-Za-z_][A-Za-z0-9_]*)['"]`),
		regexp.MustCompile(`\$_ENV\[\s*['"]([A-Za-z_][A-Za-z0-9_]*)['"]`),
		regexp.MustCompile(`\benv\(\s*['"]([A-Z_][A-Z0-9_]*)['"]`),
	},
	"cs": {
		regexp.MustCompile(`Environment\.GetEnvironmentVariable\(\s*"([A-Za-z_][A-Za-z0-9_]*)"`),
	},
	"ex": {
		regexp.MustCompile(`System\.(?:get_env|fetch_env!?)\(\s*"([A-Za-z_][A-Za-z0-9_]*)"`),
	},
	"config": {
		regexp.MustCompile(`\$\{([A-Z_][A-Z0-9_]*)(:[^}]*)?\}`),
	},
}

var (
	jsDestructureRe = regexp.MustCompile(`\{([^{}]+)\}\s*=\s*process\.env`)
	upperNameRe     = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	// defaultAfterRe recognises a fallback right after an env read:
	// getenv("X", "d"), ENV["X"] || "d", process.env.X ?? "d", .get("X") or "d",
	// ENV.fetch("X") { "d" }
	defaultAfterRe = regexp.MustCompile(`^\s*['"` + "`" + `]?\s*\]?\s*\)?\s*(,|\?\?|\|\||\bor\b|\{|\.presence|\.unwrap_or|\.or_else|\.getOrElse)`)
)

func langOf(f string) string {
	switch path.Ext(f) {
	case ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".mts", ".cts", ".vue", ".svelte", ".astro":
		return "js"
	case ".go":
		return "go"
	case ".py":
		return "py"
	case ".rb", ".rake":
		return "rb"
	case ".rs":
		return "rs"
	case ".java", ".kt", ".kts", ".scala", ".groovy":
		return "jvm"
	case ".php":
		return "php"
	case ".cs", ".fs":
		return "cs"
	case ".ex", ".exs":
		return "ex"
	case ".properties":
		return "config"
	case ".yml", ".yaml":
		if strings.Contains(f, "application") || strings.Contains(f, "config/") {
			return "config"
		}
		return "yaml"
	case ".json", ".toml", ".ini", ".conf", ".cfg", ".xml":
		return "data"
	}
	return ""
}

// ignoredEnv are names set by the OS, shells, CI platforms or language
// runtimes. They are not project configuration.
var ignoredEnv = map[string]bool{
	"PATH": true, "HOME": true, "USER": true, "USERNAME": true, "SHELL": true, "TERM": true, "PWD": true, "OLDPWD": true,
	"TMPDIR": true, "TMP": true, "TEMP": true, "LANG": true, "LANGUAGE": true, "CI": true, "NODE_ENV": true, "HOSTNAME": true,
	"GOPATH": true, "GOROOT": true, "GOOS": true, "GOARCH": true, "GOFLAGS": true, "CGO_ENABLED": true, "GOCACHE": true,
	"PYTHONPATH": true, "VIRTUAL_ENV": true, "JAVA_HOME": true, "EDITOR": true, "VISUAL": true, "PAGER": true, "NO_COLOR": true,
	"FORCE_COLOR": true, "TZ": true, "COLUMNS": true, "LINES": true, "SHLVL": true, "USERPROFILE": true, "APPDATA": true,
	"LOCALAPPDATA": true, "PROGRAMFILES": true, "SYSTEMROOT": true, "WINDIR": true, "COMSPEC": true, "HOMEDRIVE": true,
	"HOMEPATH": true, "DEBUG": true, "VERBOSE": true, "NODE_OPTIONS": true, "NODE_DEBUG": true, "TERM_PROGRAM": true,
	"COLORTERM": true, "DISPLAY": true, "SSH_AUTH_SOCK": true, "RUST_BACKTRACE": true, "RUST_LOG": false, "CARGO": true,
	"CARGO_MANIFEST_DIR": true, "CARGO_PKG_VERSION": true, "CARGO_PKG_NAME": true, "OUT_DIR": true, "TARGET": true, "PROFILE": true,
	"LOGNAME": true, "MAIL": true, "INIT_CWD": true, "BUILD_ID": false, "GITHUB_TOKEN": false, "PYTHONUNBUFFERED": true,
	"PYTHONDONTWRITEBYTECODE": true, "PORT": false, "NODE_VERSION": true, "LC_ALL": true, "XDG_CONFIG_HOME": true,
	"HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "ALL_PROXY": true, "SSL_CERT_FILE": true, "SSL_CERT_DIR": true,
	"GNUPGHOME": true, "LISTEN_FDS": true, "LISTEN_PID": true, "LISTEN_FDNAMES": true, "NOTIFY_SOCKET": true, "INVOCATION_ID": true,
	"GO": true, "GOEXPERIMENT": true, "GOTOOLCHAIN": true, "GODEBUG": true, "GOMAXPROCS": true, "GOMEMLIMIT": true, "GOPROXY": true,
	"GOPRIVATE": true, "GOBIN": true, "GOMODCACHE": true, "DYNO": true, "SHELLOPTS": true, "BASH_VERSION": true, "ZSH_VERSION": true,
	"WSL_DISTRO_NAME": true, "TERMINFO": true, "MANPATH": true, "SUDO_USER": true, "SUDO_UID": true, "SUDO_GID": true,
	"MIX_ENV": true, "RAILS_ENV": true, "RACK_ENV": true, "BUNDLE_GEMFILE": true, "COMPUTERNAME": true, "PROCESSOR_ARCHITECTURE": true, "NUMBER_OF_PROCESSORS": true, "PROGRAMDATA": true,
}

var ignoredEnvPrefixes = []string{"GIT_", "SSH_", "SNAP", "HEROKU_", "DD_", "OTEL_", "PYTEST_", "COV_CORE_", "GITHUB_", "RUNNER_", "npm_", "XDG_", "LC_", "VERCEL_", "NETLIFY", "CARGO_PKG_", "CARGO_CFG_", "CARGO_FEATURE_", "DEP_", "ACTIONS_", "BUILDKITE_", "CIRCLE_", "GITLAB_", "CI_", "TRAVIS_", "KUBERNETES_SERVICE_", "AWS_LAMBDA_", "RAILWAY_", "RENDER_", "FLY_", "JEST_", "VITEST", "__"}

func ignoreEnv(name string) bool {
	if ignoredEnv[name] {
		return true
	}
	for _, p := range ignoredEnvPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	// lowercase names (http_proxy, npm_config_x) are conventions, not app config
	return len(name) < 2 || strings.ToUpper(name) != name
}

// useEnv records a variable read. optional means the code supplies a
// default, so leaving it unset is fine.
func (p *Project) useEnv(name string, src Source, optional bool) {
	if ignoreEnv(name) {
		return
	}
	if !optional {
		p.Env.Required[name] = true
	}
	if len(p.Env.Used[name]) < 5 {
		p.Env.Used[name] = append(p.Env.Used[name], src)
	}
}

const (
	maxCodeFiles = 8000
	maxCodeSize  = 512 << 10
)

// scanCode makes one pass over code and config files collecting env var
// names and service references.
func (p *Project) scanCode() {
	n := 0
	for _, f := range p.files {
		lang := langOf(f)
		if lang == "" || IsSecretFile(f) || strings.HasSuffix(f, ".min.js") || strings.Contains(f, ".github/") || isLockfile(f) {
			continue
		}
		if n >= maxCodeFiles {
			p.note("stopped scanning code after %d files", maxCodeFiles)
			break
		}
		content, ok := p.read(f)
		if !ok || len(content) > maxCodeSize {
			continue
		}
		n++
		isTest := IsTestFile(f)
		pats := envPatterns[lang]
		if isTest {
			// tests read tokens for optional live integrations; not app config
			pats = nil
		}
		for i, line := range strings.Split(content, "\n") {
			if len(line) > 2000 {
				continue
			}
			if !isTest && !isCommentLine(line) {
				p.scanServiceRefs(line, f, i+1)
			}
			for _, re := range pats {
				for _, m := range re.FindAllStringSubmatchIndex(line, -1) {
					name := line[m[2]:m[3]]
					optional := defaultAfterRe.MatchString(line[m[1]:])
					if len(m) >= 6 && m[4] >= 0 && m[5] > m[4] {
						optional = true // ${NAME:default}
					}
					p.useEnv(name, Source{File: f, Line: i + 1}, optional)
				}
			}
		}
		if lang == "js" {
			for _, m := range jsDestructureRe.FindAllStringSubmatch(content, -1) {
				ln := strings.Count(content[:strings.Index(content, m[0])], "\n") + 1
				for _, part := range strings.Split(m[1], ",") {
					name := strings.TrimSpace(strings.SplitN(strings.SplitN(part, ":", 2)[0], "=", 2)[0])
					if upperNameRe.MatchString(name) {
						p.useEnv(name, Source{File: f, Line: ln}, strings.Contains(part, "="))
					}
				}
			}
		}
	}
}

func isCommentLine(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "#") || strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, ";")
}

// IsTestFile reports test sources and test directories.
func IsTestFile(f string) bool {
	b := path.Base(f)
	return strings.Contains(b, "_test.") || strings.Contains(b, ".test.") || strings.Contains(b, ".spec.") ||
		strings.HasPrefix(b, "test_") || strings.HasSuffix(strings.TrimSuffix(b, path.Ext(b)), "_spec") ||
		strings.Contains("/"+f, "/test/") || strings.Contains("/"+f, "/tests/") || strings.Contains("/"+f, "/spec/") ||
		strings.Contains("/"+f, "/__tests__/") || strings.Contains("/"+f, "/e2e/")
}

func isLockfile(f string) bool {
	b := path.Base(f)
	return strings.HasSuffix(b, ".lock") || strings.HasSuffix(b, "-lock.json") || strings.HasSuffix(b, "-lock.yaml") || b == "package-lock.json"
}

var envExampleLineRe = regexp.MustCompile(`^\s*#?\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=`)

// detectEnvExamples reads env templates (never real .env files) for names.
func (p *Project) detectEnvExamples() {
	for _, f := range p.files {
		base := strings.ToLower(path.Base(f))
		if strings.Count(f, "/") > 2 {
			continue
		}
		if base == ".env" || strings.HasPrefix(base, ".env.") && !isEnvTemplate(base) {
			if path.Dir(f) == "." {
				p.Env.DotEnvFiles = append(p.Env.DotEnvFiles, f)
			}
			continue
		}
		if !isEnvTemplate(base) || !(strings.HasPrefix(base, ".env") || strings.HasSuffix(base, ".env") || strings.HasPrefix(base, "env.")) {
			continue
		}
		content, ok := p.read(f)
		if !ok {
			continue
		}
		if p.Env.ExampleFile == "" || strings.Count(f, "/") < strings.Count(p.Env.ExampleFile, "/") {
			p.Env.ExampleFile = f
		}
		for i, line := range strings.Split(content, "\n") {
			if m := envExampleLineRe.FindStringSubmatch(line); m != nil {
				if _, seen := p.Env.Documented[m[1]]; !seen {
					p.Env.Documented[m[1]] = Source{File: f, Line: i + 1}
				}
			}
		}
	}
}
