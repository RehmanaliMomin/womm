package detect

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) *Project {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures", name)
	p, err := Detect(dir)
	if err != nil {
		t.Fatalf("Detect(%s): %v", name, err)
	}
	return p
}

func usages(p *Project) []string {
	var out []string
	for b := range p.Usages {
		out = append(out, b)
	}
	sort.Strings(out)
	return out
}

func primary(t *testing.T, p *Project, tool string) string {
	t.Helper()
	n := p.Tools[tool]
	if n == nil {
		t.Fatalf("tool %s not detected; have %v", tool, keys(p.Tools))
	}
	if r := n.Primary(); r != nil {
		return r.Constraint
	}
	return ""
}

func keys[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func hasService(p *Project, kind string) bool {
	for _, s := range p.Services {
		if s.Kind == kind {
			return true
		}
	}
	return false
}

func TestNodeApp(t *testing.T) {
	p := fixture(t, "node-app")
	if got := primary(t, p, "node"); got != "18.17.0" {
		t.Errorf("node primary = %q, want .nvmrc pin 18.17.0", got)
	}
	if got := primary(t, p, "pnpm"); got != "8.15.4" {
		t.Errorf("pnpm = %q", got)
	}
	if p.Tools["pnpm"].Provided == "" {
		t.Error("pnpm should be provided by corepack")
	}
	if c := p.Tools["node"].Conflicts(); len(c) != 1 || !strings.Contains(c[0], "ci.yml") {
		t.Errorf("expected .nvmrc vs CI conflict, got %v", c)
	}
	got := strings.Join(usages(p), ",")
	for _, want := range []string{"jq", "psql", "envsubst", "ffmpeg", "protoc", "timeout", "createdb"} {
		if !strings.Contains(","+got+",", ","+want+",") {
			t.Errorf("usage %s missing from %s", want, got)
		}
	}
	for _, local := range []string{"tsc", "vitest", "eslint", "prettier", "pnpm", "curl", "echo"} {
		if _, ok := p.Usages[local]; ok {
			t.Errorf("%s should not be an external usage", local)
		}
	}
	if len(p.Declared["protoc"]) == 0 {
		t.Error("protoc is installed by CI (apt-get install protobuf-compiler) and should count as declared")
	}
	if !hasService(p, "postgres") || !hasService(p, "redis") {
		t.Errorf("services = %+v", p.Services)
	}
	if p.ExistingCompose != "docker-compose.yml" {
		t.Errorf("existing compose = %q", p.ExistingCompose)
	}
	missing := p.Env.Missing()
	if strings.Join(missing, ",") != "LOG_LEVEL,SENTRY_DSN,STRIPE_SECRET_KEY" {
		t.Errorf("env missing = %v", missing)
	}
	if _, ok := p.Env.Used["NODE_ENV"]; ok {
		t.Error("NODE_ENV is standard and should be ignored")
	}
	if len(p.Env.DotEnvFiles) != 1 || p.Env.DotEnvFiles[0] != ".env" {
		t.Error("should notice .env exists")
	}
	if len(p.Test) == 0 || p.Test[0] != "make test" {
		t.Errorf("test = %v", p.Test)
	}
}

func TestNeverReadsDotEnv(t *testing.T) {
	p := fixture(t, "node-app")
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "WOMM_CANARY") {
		t.Fatal("value from .env leaked into detection output")
	}
	if _, ok := p.read(".env"); ok {
		t.Fatal("read() must refuse .env")
	}
}

func TestIsSecretFile(t *testing.T) {
	secret := []string{".env", ".env.local", ".env.production", "config/prod.env", ".envrc", "certs/server.key", "credentials.json", "id_rsa"}
	safe := []string{".env.example", ".env.sample", "env.example", ".env.template", "example.env", "package.json", "src/env.ts"}
	for _, f := range secret {
		if !IsSecretFile(f) {
			t.Errorf("%s should be secret", f)
		}
	}
	for _, f := range safe {
		if IsSecretFile(f) {
			t.Errorf("%s should be readable", f)
		}
	}
}

func TestGoSvc(t *testing.T) {
	p := fixture(t, "go-svc")
	if got := primary(t, p, "go"); got != "1.22.3" {
		t.Errorf("go primary = %q (pin from .tool-versions expected)", got)
	}
	if _, ok := p.Usages["golangci-lint"]; !ok {
		t.Errorf("$(GOLANGCI) should resolve to golangci-lint; usages=%v", usages(p))
	}
	if len(p.Declared["mockgen"]) == 0 {
		t.Error("mockgen declared via tools.go")
	}
	for _, own := range []string{"api", "go"} {
		if _, ok := p.Usages[own]; ok {
			t.Errorf("%s should not be an external usage", own)
		}
	}
	if !hasService(p, "postgres") || !hasService(p, "redis") {
		t.Errorf("services from go.mod deps: %+v", p.Services)
	}
	for _, n := range []string{"PORT", "DATABASE_URL", "FEATURE_FLAGS", "REDIS_ADDR"} {
		if _, ok := p.Env.Used[n]; !ok {
			t.Errorf("env %s not detected", n)
		}
	}
}

func TestPythonAPI(t *testing.T) {
	p := fixture(t, "python-api")
	if got := primary(t, p, "python"); got != "3.11" {
		t.Errorf("python = %q", got)
	}
	if p.Tools["poetry"] == nil {
		t.Error("poetry not detected")
	}
	if _, ok := p.Usages["uvicorn"]; ok {
		t.Error("uvicorn runs via poetry run and is a declared dependency")
	}
	for _, b := range []string{"pg_dump", "redis-cli", "wkhtmltopdf"} {
		if _, ok := p.Usages[b]; !ok {
			t.Errorf("usage %s missing: %v", b, usages(p))
		}
	}
	if !hasService(p, "postgres") || !hasService(p, "rabbitmq") {
		t.Errorf("services = %+v", p.Services)
	}
	if strings.Join(p.Env.Missing(), ",") != "SENTRY_DSN" {
		t.Errorf("missing env = %v", p.Env.Missing())
	}
	if strings.Join(p.Env.OptionalUndocumented(), ",") != "CELERY_BROKER_URL" {
		t.Errorf("os.environ.get with a default is optional: %v", p.Env.OptionalUndocumented())
	}
	if len(p.Test) == 0 || p.Test[0] != "poetry run pytest" {
		t.Errorf("test = %v", p.Test)
	}
}

func TestRubyApp(t *testing.T) {
	p := fixture(t, "ruby-app")
	if got := primary(t, p, "ruby"); got != "3.2.2" {
		t.Errorf("ruby = %q", got)
	}
	if p.Tools["yarn"] == nil {
		t.Error("bin/setup calls yarn: node tooling needed")
	}
	if _, ok := p.Usages["overmind"]; !ok {
		t.Errorf("overmind usage missing: %v", usages(p))
	}
	if _, ok := p.Usages["sidekiq"]; ok {
		t.Error("sidekiq runs via bundle exec")
	}
	if !hasService(p, "postgres") || !hasService(p, "redis") {
		t.Errorf("services = %+v", p.Services)
	}
	if len(p.Test) == 0 || p.Test[0] != "bundle exec rspec" {
		t.Errorf("test = %v", p.Test)
	}
}

func TestJavaGradle(t *testing.T) {
	p := fixture(t, "java-gradle")
	if got := primary(t, p, "java"); got != ">=17" {
		t.Errorf("java = %q", got)
	}
	if p.Tools["gradle"].Provided == "" {
		t.Error("gradle comes from the wrapper")
	}
	if !hasService(p, "kafka") {
		t.Errorf("kafka from spring-kafka: %+v", p.Services)
	}
	if len(p.Test) == 0 || p.Test[0] != "./gradlew test" {
		t.Errorf("test = %v", p.Test)
	}
}

func TestRustCLI(t *testing.T) {
	p := fixture(t, "rust-cli")
	if got := primary(t, p, "rust"); got != "1.75.0" {
		t.Errorf("rust = %q", got)
	}
	if len(p.Tools["rust"].Requirements) != 2 {
		t.Errorf("expected toolchain pin + MSRV, got %+v", p.Tools["rust"].Requirements)
	}
	for _, b := range []string{"cargo-nextest", "wasm-pack"} {
		if _, ok := p.Usages[b]; !ok {
			t.Errorf("usage %s missing: %v", b, usages(p))
		}
	}
	if _, ok := p.Env.Used["GITHUB_TOKEN"]; ok {
		t.Error("GITHUB_TOKEN is CI-provided and ignored")
	}
}

func TestEmpty(t *testing.T) {
	p := fixture(t, "empty")
	if len(p.Tools)+len(p.Usages)+len(p.Services) != 0 {
		t.Errorf("empty project produced findings: %+v %+v", p.Tools, p.Usages)
	}
}

func TestDetectErrors(t *testing.T) {
	if _, err := Detect("/definitely/not/here"); err == nil {
		t.Fatal("expected error for missing dir")
	}
}

func TestStripJSONC(t *testing.T) {
	in := `{
  // comment
  "a": "http://x//y", /* block */
  "b": [1, 2,],
}`
	var v map[string]any
	if err := json.Unmarshal([]byte(StripJSONC(in)), &v); err != nil {
		t.Fatalf("%v\n%s", err, StripJSONC(in))
	}
	if v["a"] != "http://x//y" {
		t.Fatalf("string with // mangled: %v", v["a"])
	}
}

func TestExpandMake(t *testing.T) {
	vars := map[string]string{"JQ": "jq", "TOOL": "$(JQ)"}
	if got := expandMake("$(TOOL) . | $(shell date) $$HOME $@", vars, 0); got != "jq . | ${WOMM_UNRESOLVED} $HOME x" {
		t.Fatalf("got %q", got)
	}
}
