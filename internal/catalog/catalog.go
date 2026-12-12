// Package catalog is womm's knowledge base: which executables belong to
// which tool, how to ask a tool for its version, and how to install it with
// brew, apt, a devcontainer feature, mise, or a language package manager.
package catalog

import (
	"sort"
	"strings"
)

// Kind classifies tools for presentation and generation.
type Kind string

const (
	Runtime        Kind = "runtime"         // node, python, go, ...
	PackageManager Kind = "package-manager" // pnpm, poetry, bundler, ...
	CLI            Kind = "cli"             // everything else
)

// Tool describes one installable tool.
type Tool struct {
	Name string
	Desc string
	Kind Kind
	// Bins are the executables that belong to this tool. The first one is
	// used for version probing.
	Bins []string
	// VersionArgs prints the version. Nil means womm never executes the
	// tool, it only checks that it is on PATH.
	VersionArgs []string
	// NeutralDir runs the version probe outside the project directory. Used
	// for tools that would execute project-controlled code (yarn berry's
	// yarnPath, corepack downloads, gradle init scripts).
	NeutralDir bool
	// CompatParts is how many version components must agree for an exact
	// pin to count as mere drift rather than a mismatch (1 for node: majors
	// matter; 2 for python: 3.11 vs 3.12 matters).
	CompatParts int
	// ProvidedBy names a runtime that ships this tool (npm comes with node).
	ProvidedBy string

	Brew    string // formula, or "--cask name"
	Apt     string // Debian/Ubuntu package
	Feature string // devcontainer feature reference
	Mise    string // mise registry short name
	Nix     string // nixpkgs attribute
	GoPkg   string // `go install <GoPkg>@latest`
	NPM     string // npm package that provides the bins
	Pip     string // PyPI package that provides the bins
	Gem     string // RubyGem that provides the bins
	Cargo   string // crate for `cargo install`
	Script  string // last-resort install hint
	// MacMissing marks tools that Linux has by default but macOS does not
	// (timeout, sha256sum, envsubst...). Classic works-on-my-machine bugs.
	MacMissing bool
}

// Primary returns the executable used to probe the tool.
func (t *Tool) Primary() string { return t.Bins[0] }

type opt func(*Tool)

func bins(b ...string) opt    { return func(t *Tool) { t.Bins = b } }
func ver(a ...string) opt     { return func(t *Tool) { t.VersionArgs = a } }
func brew(s string) opt       { return func(t *Tool) { t.Brew = s } }
func apt(s string) opt        { return func(t *Tool) { t.Apt = s } }
func feature(s string) opt    { return func(t *Tool) { t.Feature = s } }
func mise(s string) opt       { return func(t *Tool) { t.Mise = s } }
func nix(s string) opt        { return func(t *Tool) { t.Nix = s } }
func gopkg(s string) opt      { return func(t *Tool) { t.GoPkg = s } }
func npm(s string) opt        { return func(t *Tool) { t.NPM = s } }
func pip(s string) opt        { return func(t *Tool) { t.Pip = s } }
func gem(s string) opt        { return func(t *Tool) { t.Gem = s } }
func cargo(s string) opt      { return func(t *Tool) { t.Cargo = s } }
func script(s string) opt     { return func(t *Tool) { t.Script = s } }
func kind(k Kind) opt         { return func(t *Tool) { t.Kind = k } }
func compat(n int) opt        { return func(t *Tool) { t.CompatParts = n } }
func providedBy(s string) opt { return func(t *Tool) { t.ProvidedBy = s } }
func desc(s string) opt       { return func(t *Tool) { t.Desc = s } }
func neutral() opt            { return func(t *Tool) { t.NeutralDir = true } }
func macMissing() opt         { return func(t *Tool) { t.MacMissing = true } }
func std(name string) []opt {
	return []opt{bins(name), ver("--version"), brew(name), apt(name), mise(name), nix(name)}
}
func with(base []opt, o ...opt) []opt { return append(append([]opt{}, base...), o...) }

func def(name string, opts ...opt) *Tool {
	t := &Tool{Name: name, Kind: CLI, CompatParts: 1}
	for _, o := range opts {
		o(t)
	}
	if len(t.Bins) == 0 {
		t.Bins = []string{name}
	}
	return t
}

const fx = "ghcr.io/devcontainers/features/"

var tools = []*Tool{
	// --- runtimes -----------------------------------------------------
	def("node", kind(Runtime), desc("Node.js"), bins("node"), ver("--version"), brew("node"), apt("nodejs"), feature(fx+"node:1"), mise("node"), nix("nodejs")),
	def("npm", kind(PackageManager), bins("npm", "npx"), ver("--version"), providedBy("node"), npm("npm"), neutral()),
	def("corepack", kind(PackageManager), bins("corepack"), ver("--version"), providedBy("node"), neutral()),
	def("pnpm", kind(PackageManager), bins("pnpm", "pnpx"), ver("--version"), brew("pnpm"), npm("pnpm"), mise("pnpm"), nix("pnpm"), neutral()),
	def("yarn", kind(PackageManager), bins("yarn"), ver("--version"), brew("yarn"), npm("yarn"), mise("yarn"), nix("yarn"), neutral()),
	def("bun", kind(Runtime), bins("bun", "bunx"), ver("--version"), brew("oven-sh/bun/bun"), mise("bun"), nix("bun"), script("curl -fsSL https://bun.sh/install | bash"), neutral()),
	def("deno", kind(Runtime), bins("deno"), ver("--version"), brew("deno"), mise("deno"), nix("deno"), script("curl -fsSL https://deno.land/install.sh | sh")),
	def("go", kind(Runtime), desc("Go"), bins("go", "gofmt"), ver("version"), compat(2), brew("go"), apt("golang-go"), feature(fx+"go:1"), mise("go"), nix("go")),
	def("python", kind(Runtime), desc("Python"), bins("python3", "python", "pip3", "pip"), ver("--version"), compat(2), brew("python"), apt("python3"), feature(fx+"python:1"), mise("python"), nix("python3")),
	def("pipx", kind(PackageManager), ver("--version"), brew("pipx"), apt("pipx"), pip("pipx"), mise("pipx")),
	def("poetry", kind(PackageManager), ver("--version"), brew("poetry"), pip("poetry"), mise("poetry"), nix("poetry"), neutral()),
	def("uv", kind(PackageManager), bins("uv", "uvx"), ver("--version"), brew("uv"), pip("uv"), mise("uv"), nix("uv")),
	def("pipenv", kind(PackageManager), ver("--version"), brew("pipenv"), pip("pipenv"), neutral()),
	def("pdm", kind(PackageManager), ver("--version"), brew("pdm"), pip("pdm")),
	def("hatch", kind(PackageManager), ver("--version"), brew("hatch"), pip("hatch")),
	def("conda", kind(PackageManager), bins("conda", "mamba", "micromamba"), ver("--version"), brew("--cask miniconda"), feature(fx+"conda:1")),
	def("ruby", kind(Runtime), desc("Ruby"), bins("ruby", "gem", "irb"), ver("--version"), compat(2), brew("ruby"), apt("ruby-full"), feature(fx+"ruby:1"), mise("ruby"), nix("ruby")),
	def("bundler", kind(PackageManager), bins("bundle", "bundler"), ver("--version"), providedBy("ruby"), gem("bundler"), neutral()),
	def("rust", kind(Runtime), desc("Rust"), bins("rustc", "cargo", "rustup", "rustfmt", "cargo-clippy", "clippy-driver"), ver("--version"), compat(2), brew("rustup"), feature(fx+"rust:1"), mise("rust"), nix("rustc"), script("curl --proto '=https' -sSf https://sh.rustup.rs | sh")),
	def("java", kind(Runtime), desc("Java (JDK)"), bins("java", "javac", "jar", "jshell"), ver("-version"), brew("openjdk"), apt("default-jdk"), feature(fx+"java:1"), mise("java"), nix("jdk")),
	def("maven", kind(PackageManager), bins("mvn"), ver("-v"), brew("maven"), apt("maven"), mise("maven"), nix("maven"), neutral()),
	def("gradle", kind(PackageManager), bins("gradle"), ver("--version"), brew("gradle"), apt("gradle"), mise("gradle"), nix("gradle"), neutral()),
	def("kotlin", kind(Runtime), bins("kotlin", "kotlinc"), ver("-version"), brew("kotlin"), mise("kotlin")),
	def("sbt", kind(PackageManager), brew("sbt"), mise("sbt")),
	def("php", kind(Runtime), desc("PHP"), bins("php"), ver("--version"), compat(2), brew("php"), apt("php-cli"), feature(fx+"php:1"), mise("php"), nix("php")),
	def("composer", kind(PackageManager), ver("--version"), brew("composer"), apt("composer"), nix("phpPackages.composer"), neutral()),
	def("dotnet", kind(Runtime), desc(".NET SDK"), ver("--version"), brew("--cask dotnet-sdk"), feature(fx+"dotnet:2"), mise("dotnet"), nix("dotnet-sdk")),
	def("elixir", kind(Runtime), bins("elixir", "mix", "iex"), ver("--version"), compat(2), brew("elixir"), apt("elixir"), mise("elixir"), nix("elixir")),
	def("erlang", kind(Runtime), bins("erl", "rebar3"), brew("erlang"), apt("erlang"), mise("erlang"), nix("erlang")),
	def("swift", kind(Runtime), ver("--version"), mise("swift")),
	def("flutter", kind(Runtime), bins("flutter", "dart"), brew("--cask flutter"), mise("flutter")),
	def("zig", kind(Runtime), ver("version"), brew("zig"), mise("zig"), nix("zig")),
	def("lua", kind(Runtime), bins("lua", "luarocks"), ver("-v"), brew("lua"), apt("lua5.4"), mise("lua")),

	// --- build tooling --------------------------------------------------
	def("make", kind(PackageManager), bins("make", "gmake"), ver("--version"), brew("make"), apt("make"), nix("gnumake")),
	def("cmake", std("cmake")...),
	def("ninja", with(std("ninja"), apt("ninja-build"))...),
	def("gcc", bins("gcc", "cc", "g++", "c++"), ver("--version"), brew("gcc"), apt("build-essential"), nix("gcc")),
	def("clang", bins("clang", "clang++", "clang-format", "clang-tidy"), ver("--version"), brew("llvm"), apt("clang"), nix("clang")),
	def("pkg-config", bins("pkg-config", "pkgconf"), ver("--version"), brew("pkg-config"), apt("pkg-config")),
	def("autoconf", bins("autoconf", "autoreconf", "automake", "libtool", "libtoolize"), brew("autoconf"), apt("autoconf")),
	def("bazel", bins("bazel", "bazelisk"), ver("--version"), brew("bazelisk"), mise("bazel")),
	def("task", desc("go-task"), ver("--version"), brew("go-task"), mise("task"), gopkg("github.com/go-task/task/v3/cmd/task")),
	def("just", ver("--version"), brew("just"), apt("just"), mise("just"), cargo("just")),
	def("earthly", ver("--version"), brew("earthly")),

	// --- data / codegen ---------------------------------------------------
	def("protoc", desc("Protocol Buffers compiler"), ver("--version"), brew("protobuf"), apt("protobuf-compiler"), mise("protoc"), nix("protobuf")),
	def("buf", ver("--version"), brew("bufbuild/buf/buf"), mise("buf"), gopkg("github.com/bufbuild/buf/cmd/buf")),
	def("protoc-gen-go", gopkg("google.golang.org/protobuf/cmd/protoc-gen-go")),
	def("protoc-gen-go-grpc", gopkg("google.golang.org/grpc/cmd/protoc-gen-go-grpc")),
	def("flatc", ver("--version"), brew("flatbuffers"), apt("flatbuffers-compiler")),
	def("thrift", ver("--version"), brew("thrift"), apt("thrift-compiler")),
	def("openapi-generator", bins("openapi-generator", "openapi-generator-cli"), brew("openapi-generator"), npm("@openapitools/openapi-generator-cli")),
	def("jq", desc("JSON processor"), ver("--version"), brew("jq"), apt("jq"), mise("jq"), nix("jq")),
	def("yq", ver("--version"), brew("yq"), mise("yq"), gopkg("github.com/mikefarah/yq/v4"), nix("yq-go")),
	def("sqlite3", ver("--version"), brew("sqlite"), apt("sqlite3"), nix("sqlite")),
	def("xmllint", ver("--version"), brew("libxml2"), apt("libxml2-utils")),
	def("xsltproc", ver("--version"), brew("libxslt"), apt("xsltproc")),

	// --- media / docs ------------------------------------------------------
	def("ffmpeg", desc("audio/video toolkit"), bins("ffmpeg", "ffprobe"), ver("-version"), brew("ffmpeg"), apt("ffmpeg"), nix("ffmpeg")),
	def("imagemagick", bins("magick", "convert", "identify", "mogrify", "montage"), ver("--version"), brew("imagemagick"), apt("imagemagick"), nix("imagemagick")),
	def("graphviz", bins("dot", "neato"), ver("-V"), brew("graphviz"), apt("graphviz"), nix("graphviz")),
	def("pandoc", ver("--version"), brew("pandoc"), apt("pandoc"), nix("pandoc")),
	def("texlive", bins("pdflatex", "xelatex", "latexmk", "lualatex"), brew("--cask mactex-no-gui"), apt("texlive-latex-extra")),
	def("wkhtmltopdf", brew("--cask wkhtmltopdf"), apt("wkhtmltopdf")),
	def("ghostscript", bins("gs"), ver("--version"), brew("ghostscript"), apt("ghostscript")),
	def("tesseract", ver("--version"), brew("tesseract"), apt("tesseract-ocr")),
	def("vips", ver("--version"), brew("vips"), apt("libvips-tools")),
	def("exiftool", ver("-ver"), brew("exiftool"), apt("libimage-exiftool-perl")),
	def("hugo", ver("version"), brew("hugo"), feature(fx+"hugo:1"), mise("hugo")),
	def("mkdocs", ver("--version"), pip("mkdocs")),
	def("sphinx", bins("sphinx-build"), ver("--version"), pip("sphinx")),
	def("jekyll", gem("jekyll")),

	// --- databases and their clients -------------------------------------
	def("psql", desc("PostgreSQL client"), bins("psql", "pg_dump", "pg_restore", "createdb", "dropdb", "pg_isready"), ver("--version"), brew("libpq"), apt("postgresql-client"), nix("postgresql")),
	def("postgres", desc("PostgreSQL server"), bins("postgres", "pg_ctl", "initdb"), ver("--version"), brew("postgresql@16"), apt("postgresql")),
	def("mysql", desc("MySQL client"), bins("mysql", "mysqldump", "mysqladmin"), ver("--version"), brew("mysql-client"), apt("default-mysql-client"), nix("mariadb")),
	def("redis-cli", desc("Redis"), bins("redis-cli", "redis-server"), ver("--version"), brew("redis"), apt("redis-tools"), nix("redis")),
	def("mongosh", desc("MongoDB shell"), bins("mongosh", "mongo", "mongodump", "mongorestore"), ver("--version"), brew("mongosh")),

	// --- containers / cloud ---------------------------------------------------
	def("docker", ver("--version"), brew("--cask docker"), apt("docker.io"), feature(fx+"docker-outside-of-docker:1")),
	def("docker-compose", ver("--version"), brew("docker-compose"), apt("docker-compose")),
	def("podman", ver("--version"), brew("podman"), apt("podman")),
	def("kubectl", ver("version", "--client"), brew("kubectl"), feature(fx+"kubectl-helm-minikube:1"), mise("kubectl"), nix("kubectl")),
	def("helm", ver("version", "--short"), brew("helm"), feature(fx+"kubectl-helm-minikube:1"), mise("helm"), nix("kubernetes-helm")),
	def("minikube", ver("version", "--short"), brew("minikube"), feature(fx+"kubectl-helm-minikube:1"), mise("minikube")),
	def("kind", ver("version"), brew("kind"), mise("kind"), gopkg("sigs.k8s.io/kind")),
	def("k3d", ver("version"), brew("k3d"), mise("k3d")),
	def("kustomize", ver("version"), brew("kustomize"), mise("kustomize")),
	def("skaffold", ver("version"), brew("skaffold"), mise("skaffold")),
	def("tilt", ver("version"), brew("tilt"), mise("tilt")),
	def("k9s", ver("version", "--short"), brew("k9s"), mise("k9s")),
	def("terraform", ver("-version"), brew("hashicorp/tap/terraform"), feature(fx+"terraform:1"), mise("terraform")),
	def("tofu", desc("OpenTofu"), ver("-version"), brew("opentofu"), mise("opentofu")),
	def("packer", ver("-version"), brew("hashicorp/tap/packer"), mise("packer")),
	def("vault", ver("-version"), brew("hashicorp/tap/vault"), mise("vault")),
	def("pulumi", ver("version"), brew("pulumi/tap/pulumi"), mise("pulumi")),
	def("ansible", bins("ansible", "ansible-playbook", "ansible-galaxy"), ver("--version"), brew("ansible"), pip("ansible")),
	def("aws", desc("AWS CLI"), ver("--version"), brew("awscli"), feature(fx+"aws-cli:1"), mise("awscli"), nix("awscli2")),
	def("gcloud", desc("Google Cloud SDK"), bins("gcloud", "gsutil", "bq"), brew("--cask google-cloud-sdk")),
	def("az", desc("Azure CLI"), ver("version"), brew("azure-cli"), feature(fx+"azure-cli:1")),
	def("gh", desc("GitHub CLI"), ver("--version"), brew("gh"), apt("gh"), feature(fx+"github-cli:1"), mise("gh"), nix("gh")),
	def("localstack", bins("localstack", "awslocal"), pip("localstack")),
	def("flyctl", bins("flyctl", "fly"), brew("flyctl")),
	def("heroku", brew("heroku/brew/heroku")),
	def("doctl", ver("version"), brew("doctl")),
	def("vercel", npm("vercel")),
	def("netlify", npm("netlify-cli")),
	def("wrangler", npm("wrangler")),
	def("firebase", npm("firebase-tools")),
	def("serverless", bins("serverless", "sls"), npm("serverless")),
	def("cdk", desc("AWS CDK"), npm("aws-cdk")),
	def("supabase", ver("--version"), brew("supabase/tap/supabase"), npm("supabase")),
	def("stripe", ver("--version"), brew("stripe/stripe-cli/stripe")),
	def("ngrok", brew("--cask ngrok")),
	def("mkcert", ver("--version"), brew("mkcert"), apt("mkcert")),
	def("sops", ver("--version"), brew("sops"), mise("sops")),
	def("age", ver("--version"), brew("age"), apt("age")),
	def("gpg", bins("gpg", "gpg2"), ver("--version"), brew("gnupg"), apt("gnupg")),
	def("caddy", ver("version"), brew("caddy"), apt("caddy")),
	def("nginx", ver("-v"), brew("nginx"), apt("nginx")),
	def("act", desc("run GitHub Actions locally"), ver("--version"), brew("act")),

	// --- linters / formatters / dev loops --------------------------------------
	def("shellcheck", ver("--version"), brew("shellcheck"), apt("shellcheck"), mise("shellcheck"), nix("shellcheck")),
	def("shfmt", ver("--version"), brew("shfmt"), mise("shfmt"), gopkg("mvdan.cc/sh/v3/cmd/shfmt")),
	def("hadolint", ver("--version"), brew("hadolint"), mise("hadolint")),
	def("actionlint", ver("--version"), brew("actionlint"), mise("actionlint"), gopkg("github.com/rhysd/actionlint/cmd/actionlint")),
	def("golangci-lint", ver("--version"), brew("golangci-lint"), mise("golangci-lint"), gopkg("github.com/golangci/golangci-lint/v2/cmd/golangci-lint")),
	def("goreleaser", ver("--version"), brew("goreleaser"), mise("goreleaser"), gopkg("github.com/goreleaser/goreleaser/v2")),
	def("mockgen", ver("--version"), gopkg("go.uber.org/mock/mockgen")),
	def("mockery", ver("--version"), brew("mockery"), gopkg("github.com/vektra/mockery/v2")),
	def("stringer", gopkg("golang.org/x/tools/cmd/stringer")),
	def("goimports", gopkg("golang.org/x/tools/cmd/goimports")),
	def("gofumpt", gopkg("mvdan.cc/gofumpt")),
	def("staticcheck", gopkg("honnef.co/go/tools/cmd/staticcheck")),
	def("govulncheck", gopkg("golang.org/x/vuln/cmd/govulncheck")),
	def("gotestsum", gopkg("gotest.tools/gotestsum")),
	def("air", desc("Go live reload"), gopkg("github.com/air-verse/air")),
	def("sqlc", ver("version"), brew("sqlc"), gopkg("github.com/sqlc-dev/sqlc/cmd/sqlc")),
	def("swag", gopkg("github.com/swaggo/swag/cmd/swag")),
	def("wire", gopkg("github.com/google/wire/cmd/wire")),
	def("templ", gopkg("github.com/a-h/templ/cmd/templ")),
	def("migrate", desc("golang-migrate"), ver("-version"), brew("golang-migrate"), gopkg("github.com/golang-migrate/migrate/v4/cmd/migrate")),
	def("goose", gopkg("github.com/pressly/goose/v3/cmd/goose")),
	def("dlv", gopkg("github.com/go-delve/delve/cmd/dlv")),
	def("ko", brew("ko"), gopkg("github.com/google/ko")),
	def("cargo-nextest", cargo("cargo-nextest")),
	def("cargo-watch", cargo("cargo-watch")),
	def("cargo-make", bins("cargo-make", "makers"), cargo("cargo-make")),
	def("cargo-deny", cargo("cargo-deny")),
	def("cargo-audit", cargo("cargo-audit")),
	def("cargo-llvm-cov", cargo("cargo-llvm-cov")),
	def("cargo-insta", cargo("cargo-insta")),
	def("wasm-pack", cargo("wasm-pack")),
	def("trunk", cargo("trunk")),
	def("sqlx", desc("sqlx-cli"), bins("sqlx", "cargo-sqlx"), cargo("sqlx-cli")),
	def("diesel", cargo("diesel_cli")),
	def("cross", cargo("cross")),
	def("pre-commit", ver("--version"), brew("pre-commit"), pip("pre-commit")),
	def("lefthook", ver("version"), brew("lefthook"), npm("lefthook")),
	def("direnv", ver("version"), brew("direnv"), apt("direnv")),
	def("watchman", ver("--version"), brew("watchman")),
	def("entr", brew("entr"), apt("entr")),
	def("overmind", brew("overmind")),
	def("foreman", gem("foreman")),
	def("ctags", bins("ctags"), brew("universal-ctags"), apt("universal-ctags")),

	// python tools that are usually pip-installed into the project env
	def("pytest", bins("pytest", "py.test"), pip("pytest")),
	def("black", pip("black")),
	def("ruff", ver("--version"), brew("ruff"), pip("ruff")),
	def("mypy", pip("mypy")),
	def("flake8", pip("flake8")),
	def("isort", pip("isort")),
	def("pylint", pip("pylint")),
	def("tox", pip("tox")),
	def("nox", pip("nox")),
	def("coverage", pip("coverage")),
	def("alembic", pip("alembic")),
	def("uvicorn", pip("uvicorn")),
	def("gunicorn", pip("gunicorn")),
	def("celery", pip("celery")),
	def("django-admin", pip("django")),
	def("jupyter", pip("jupyter")),
	def("twine", pip("twine")),
	def("invoke", bins("invoke", "inv"), pip("invoke")),
	def("httpie", bins("http", "https"), brew("httpie"), pip("httpie")),
	def("yamllint", pip("yamllint")),
	def("awscli-local", bins("cdklocal", "tflocal"), pip("terraform-local")),

	// ruby gems
	def("rake", gem("rake"), providedBy("ruby")),
	def("rspec", gem("rspec")),
	def("rubocop", gem("rubocop")),
	def("rails", gem("rails")),
	def("fastlane", brew("fastlane"), gem("fastlane")),
	def("cocoapods", bins("pod"), brew("cocoapods"), gem("cocoapods")),

	// node CLIs that people install globally and forget about
	def("typescript", bins("tsc", "tsserver"), npm("typescript")),
	def("ts-node", npm("ts-node")),
	def("tsx", npm("tsx")),
	def("nodemon", npm("nodemon")),
	def("pm2", npm("pm2")),
	def("prisma", npm("prisma")),
	def("eslint", npm("eslint")),
	def("prettier", npm("prettier")),
	def("jest", npm("jest")),
	def("vitest", npm("vitest")),
	def("playwright", npm("@playwright/test")),
	def("cypress", npm("cypress")),
	def("lerna", npm("lerna")),
	def("nx", npm("nx")),
	def("turbo", npm("turbo")),
	def("markdownlint", bins("markdownlint", "markdownlint-cli2"), npm("markdownlint-cli")),
	def("newman", npm("newman")),
	def("k6", ver("version"), brew("k6")),
	def("grpcurl", ver("--version"), brew("grpcurl"), gopkg("github.com/fullstorydev/grpcurl/cmd/grpcurl")),

	// mobile / platform specific
	def("xcodebuild", bins("xcodebuild", "xcrun", "xcode-select"), script("xcode-select --install (macOS only)")),
	def("adb", brew("--cask android-platform-tools"), apt("adb")),

	// --- unix tools that are NOT everywhere ------------------------------------
	def("wget", ver("--version"), brew("wget"), apt("wget"), nix("wget")),
	def("envsubst", ver("--version"), brew("gettext"), apt("gettext-base"), macMissing()),
	def("timeout", desc("coreutils timeout"), bins("timeout", "gtimeout"), brew("coreutils"), apt("coreutils"), macMissing()),
	def("sha256sum", desc("coreutils sha256sum"), bins("sha256sum", "sha1sum", "sha512sum", "md5sum"), brew("coreutils"), apt("coreutils"), macMissing()),
	def("ripgrep", bins("rg"), ver("--version"), brew("ripgrep"), apt("ripgrep"), mise("ripgrep"), nix("ripgrep")),
	def("fd", bins("fd", "fdfind"), ver("--version"), brew("fd"), apt("fd-find")),
	def("fzf", ver("--version"), brew("fzf"), apt("fzf")),
	def("tree", ver("--version"), brew("tree"), apt("tree")),
	def("watch", brew("watch"), apt("procps")),
	def("parallel", desc("GNU parallel"), ver("--version"), brew("parallel"), apt("parallel")),
	def("rsync", ver("--version"), brew("rsync"), apt("rsync")),
	def("zip", bins("zip", "unzip"), brew("zip"), apt("zip unzip")),
	def("xz", ver("--version"), brew("xz"), apt("xz-utils")),
	def("zstd", ver("--version"), brew("zstd"), apt("zstd")),
	def("inotifywait", apt("inotify-tools")),
	def("socat", ver("-V"), brew("socat"), apt("socat")),
	def("netcat", bins("nc", "ncat"), brew("netcat"), apt("netcat-openbsd")),
	def("telnet", brew("telnet"), apt("telnet")),
	def("dig", bins("dig", "nslookup"), brew("bind"), apt("dnsutils")),
	def("htop", brew("htop"), apt("htop")),
	def("gawk", ver("--version"), brew("gawk"), apt("gawk")),
	def("gnu-sed", bins("gsed"), brew("gnu-sed")),
	def("git-lfs", ver("--version"), brew("git-lfs"), apt("git-lfs")),
	def("mise", ver("--version"), brew("mise"), script("curl https://mise.run | sh")),
	def("asdf", ver("version"), brew("asdf")),
	def("nvm", script("curl -o- https://raw.githubusercontent.com/nvm-sh/nvm/HEAD/install.sh | bash")),
	def("devcontainer", desc("devcontainer CLI"), ver("--version"), npm("@devcontainers/cli")),
}

var (
	byName = map[string]*Tool{}
	byBin  = map[string]*Tool{}
)

func init() {
	for _, t := range tools {
		if _, dup := byName[t.Name]; dup {
			panic("catalog: duplicate tool " + t.Name)
		}
		byName[t.Name] = t
		for _, b := range t.Bins {
			if _, dup := byBin[b]; !dup {
				byBin[b] = t
			}
		}
	}
}

// Get returns a tool by canonical name.
func Get(name string) *Tool { return byName[name] }

// ByBin returns the tool that provides an executable.
func ByBin(bin string) *Tool { return byBin[bin] }

// All returns every tool, sorted by name.
func All() []*Tool {
	out := append([]*Tool(nil), tools...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// aliases maps names used by version managers, Docker images and CI
// actions to canonical names.
var aliases = map[string]string{
	"nodejs": "node", "golang": "go", "python3": "python", "py": "python",
	"jdk": "java", "openjdk": "java", "temurin": "java", "eclipse-temurin": "java",
	"amazoncorretto": "java", "corretto": "java", "zulu": "java",
	"rustc": "rust", "cargo": "rust", "rust-toolchain": "rust",
	"dotnet-core": "dotnet", "dotnet-sdk": "dotnet",
	"awscli": "aws", "aws-cli": "aws", "github-cli": "gh", "azure-cli": "az",
	"opentofu": "tofu", "protobuf": "protoc", "golang-migrate": "migrate",
	"go-task": "task", "ripgrep": "ripgrep", "bundle": "bundler",
	"postgresql": "postgres", "redis": "redis-cli", "mongodb": "mongosh",
	"imagemagick": "imagemagick", "gcloud": "gcloud", "google-cloud-sdk": "gcloud",
	"kubernetes-helm": "helm", "kubernetes-cli": "kubectl",
}

// Canonical maps an alias ("nodejs", "golang", "temurin") to the tool name
// womm uses. Unknown names are returned unchanged (lowercased).
func Canonical(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if a, ok := aliases[n]; ok {
		return a
	}
	if t := byBin[n]; t != nil && byName[n] == nil {
		return t.Name
	}
	return n
}

// PackageToBins maps a system package name (apt, apk, brew, dnf) to the
// executables it installs, using the catalog in reverse plus a few extras.
func PackageToBins(pkg string) []string {
	pkg = strings.ToLower(pkg)
	// strip version pins like "jq=1.6-2" or "jq@1.7"
	if i := strings.IndexAny(pkg, "=@"); i > 0 {
		pkg = pkg[:i]
	}
	if extra, ok := extraPackages[pkg]; ok {
		return extra
	}
	var out []string
	for _, t := range tools {
		for _, p := range []string{t.Apt, strings.TrimPrefix(t.Brew, "--cask "), t.Name, t.Pip, t.NPM, t.Gem, t.Cargo, t.Nix} {
			for _, f := range strings.Fields(p) {
				if f == pkg || lastSegment(f) == pkg {
					out = append(out, t.Bins...)
				}
			}
		}
	}
	if len(out) == 0 {
		out = []string{pkg}
	}
	return out
}

var extraPackages = map[string][]string{
	"build-essential":          {"gcc", "g++", "make", "cc", "c++"},
	"protobuf-compiler":        {"protoc"},
	"libprotobuf-dev":          nil,
	"postgresql-client":        {"psql", "pg_dump", "pg_restore", "createdb", "dropdb", "pg_isready"},
	"postgresql-client-common": {"psql"},
	"libpq":                    {"psql", "pg_dump", "pg_restore", "pg_isready"},
	"libpq-dev":                nil,
	"mysql-client":             {"mysql", "mysqldump"},
	"default-mysql-client":     {"mysql", "mysqldump"},
	"mariadb-client":           {"mysql", "mysqldump"},
	"redis-tools":              {"redis-cli"},
	"redis":                    {"redis-cli", "redis-server"},
	"libxml2-utils":            {"xmllint"},
	"gettext":                  {"envsubst"},
	"gettext-base":             {"envsubst"},
	"coreutils":                {"timeout", "gtimeout", "sha256sum", "sha1sum", "md5sum", "sha512sum"},
	"fd-find":                  {"fd", "fdfind"},
	"dnsutils":                 {"dig", "nslookup"},
	"bind-tools":               {"dig", "nslookup"},
	"netcat-openbsd":           {"nc"},
	"openjdk-17-jdk":           {"java", "javac"},
	"default-jdk":              {"java", "javac"},
	"python3-pip":              {"pip3", "pip"},
	"nodejs":                   {"node"},
	"npm":                      {"npm", "npx"},
	"golang-go":                {"go", "gofmt"},
	"ruby-full":                {"ruby", "gem"},
	"texlive-latex-extra":      {"pdflatex", "latexmk"},
	"zip":                      {"zip"},
	"unzip":                    {"unzip"},
	"libvips-tools":            {"vips"},
	"tesseract-ocr":            {"tesseract"},
	"docker.io":                {"docker"},
	"docker-ce-cli":            {"docker"},
	"awscli":                   {"aws"},
	"google-cloud-cli":         {"gcloud", "gsutil"},
	"google-cloud-sdk":         {"gcloud", "gsutil"},
	"sqlite":                   {"sqlite3"},
	"chromium":                 {"chromium"},
}

func lastSegment(s string) string {
	s = strings.TrimSuffix(s, "/")
	if i := strings.LastIndex(s, "/"); i >= 0 {
		return s[i+1:]
	}
	return s
}
