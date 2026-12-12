package shellcmd

import (
	"reflect"
	"sort"
	"testing"
)

func names(r Result) []string {
	var out []string
	for _, c := range r.Calls {
		n := c.Name
		if c.Via != "" {
			n = c.Via + ":" + n
		}
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func TestParseCalls(t *testing.T) {
	cases := []struct {
		src  string
		want []string
	}{
		{"protoc --go_out=. api.proto && jq . out.json | tee x", []string{"jq", "protoc", "tee"}},
		{"FOO=1 BAR=2 ffmpeg -i in.mp4 out.gif", []string{"ffmpeg"}},
		{"sudo -u postgres psql -c 'select 1'", []string{"psql"}},
		{"timeout 10s curl localhost", []string{"curl", "timeout"}},
		{"npx prisma generate", []string{"npx", "npx:prisma"}},
		{"bundle exec rspec", []string{"bundle", "bundle exec:rspec"}},
		{"poetry run pytest -q", []string{"poetry", "poetry run:pytest"}},
		{`bash -c "shellcheck *.sh"`, []string{"shellcheck"}},
		{"echo $(git rev-parse HEAD)", []string{"echo", "git"}},
		{"f() { jq .; }\nf", []string{"jq"}},
		{"$(GO) build ./...", nil},
		{"env CGO_ENABLED=0 go build", []string{"go"}},
		{"docker run --rm alpine apk add jq", []string{"docker"}},
	}
	for _, tc := range cases {
		got := names(Parse(tc.src))
		if !reflect.DeepEqual(got, tc.want) && !(len(got) == 0 && len(tc.want) == 0) {
			t.Errorf("Parse(%q) = %v, want %v", tc.src, got, tc.want)
		}
	}
}

func TestParseInstalls(t *testing.T) {
	src := `apt-get update && apt-get install -y --no-install-recommends jq protobuf-compiler
brew install ffmpeg
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.1.0
pip install -r requirements.txt pre-commit
npm install -g pnpm@8
cargo install cargo-nextest --locked`
	r := Parse(src)
	got := map[string][]string{}
	for _, in := range r.Installs {
		got[in.Manager] = append(got[in.Manager], in.Package)
	}
	want := map[string][]string{
		"apt":   {"jq", "protobuf-compiler"},
		"brew":  {"ffmpeg"},
		"go":    {"github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.1.0"},
		"pip":   {"pre-commit"},
		"npm":   {"pnpm@8"},
		"cargo": {"cargo-nextest"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("installs = %v\nwant %v", got, want)
	}
}

func TestFallback(t *testing.T) {
	r := Parse("protoc $(PROTO_FLAGS) && if [ ; then jq")
	if !r.Fallback {
		t.Fatal("expected fallback parser")
	}
	got := names(r)
	if !reflect.DeepEqual(got, []string{"jq", "protoc"}) {
		t.Fatalf("fallback calls = %v", got)
	}
}

func TestLines(t *testing.T) {
	r := Parse("echo hi\n\njq .")
	for _, c := range r.Calls {
		if c.Name == "jq" && c.Line != 3 {
			t.Fatalf("jq line = %d", c.Line)
		}
	}
}

func TestGuarded(t *testing.T) {
	r := Parse("if command -v shellcheck >/dev/null; then shellcheck x.sh; else docker run koalaman/shellcheck; fi\nhash jq 2>/dev/null && jq .")
	if !r.Guarded["shellcheck"] || !r.Guarded["jq"] {
		t.Fatalf("guarded = %v", r.Guarded)
	}
	for _, c := range r.Calls {
		if c.Name == "command" || c.Name == "hash" {
			t.Fatalf("guard recorded as call: %v", c)
		}
	}
}
