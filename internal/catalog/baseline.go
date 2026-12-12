package catalog

// shellWords are builtins and keywords: never external dependencies.
var shellWords = set(
	".", ":", "[", "[[", "]]", "alias", "bg", "bind", "break", "builtin", "case", "cd", "command",
	"compgen", "complete", "continue", "declare", "dirs", "disown", "do", "done", "echo", "elif",
	"else", "enable", "esac", "eval", "exec", "exit", "export", "false", "fc", "fg", "fi", "for",
	"function", "getopts", "hash", "help", "history", "if", "in", "jobs", "kill", "let", "local",
	"logout", "mapfile", "popd", "printf", "pushd", "pwd", "read", "readarray", "readonly",
	"return", "select", "set", "shift", "shopt", "source", "suspend", "test", "then", "time",
	"times", "trap", "true", "type", "typeset", "ulimit", "umask", "unalias", "unset", "until",
	"wait", "while", "{", "}", "!", "setopt", "noglob", "emulate",
)

// baseline are executables present on every developer machine and in
// every devcontainer base image (POSIX/coreutils plus a few universals).
// Depending on them is not a works-on-my-machine risk.
var baseline = set(
	"awk", "basename", "bash", "cat", "chmod", "chown", "cksum", "clear", "cmp", "comm", "cp",
	"curl", "cut", "date", "dd", "df", "diff", "dirname", "du", "env", "expand", "expr", "file",
	"find", "fold", "getconf", "git", "grep", "egrep", "fgrep", "gunzip", "gzip", "head", "hostname", "id",
	"install", "join", "less", "ln", "locale", "logger", "ls", "lsof", "man", "mkdir", "mkfifo", "mktemp",
	"more", "mv", "nice", "nl", "nohup", "od", "open", "openssl", "paste", "patch", "ping", "pkill",
	"pgrep", "printenv", "ps", "readlink", "realpath", "rm", "rmdir", "scp", "sed", "seq", "sh",
	"shasum", "sleep", "sort", "split", "ssh", "ssh-add", "ssh-keygen", "ssh-keyscan", "stat", "strings", "stty", "sudo", "sum", "sync",
	"tac", "tail", "tar", "tee", "touch", "tput", "tr", "trap", "tsort", "tty", "uname", "uniq",
	"unexpand", "uptime", "users", "vi", "vim", "wc", "which", "whoami", "xargs", "yes", "zsh",
	"dash", "ksh", "base64", "uuidgen", "cmp", "column", "iconv", "lsb_release",
	"systemctl", "service", "launchctl", "pbcopy", "pbpaste", "osascript", "defaults", "sw_vers",
	"apt", "apt-get", "apk", "yum", "dnf", "brew", "dpkg", "rpm", "update-alternatives", "useradd",
	"groupadd", "usermod", "chgrp", "adduser", "addgroup", "ln", "nproc", "sysctl", "ip", "ifconfig",
	"crontab", "gzcat", "zcat", "bzip2", "bunzip2", "true", "false", "printf", "echo", "test", "kill",
	"dirname", "ulimit", "umask", "logname", "groups", "mount", "umount", "tmux", "screen", "nano",
	"emacs", "code", "perl", "xdg-open", "start", "cmd", "powershell", "pwsh", "cygpath", "wslpath",
)

// IsShellWord reports builtins/keywords.
func IsShellWord(s string) bool { return shellWords[s] }

// IsBaseline reports executables that can be assumed everywhere.
func IsBaseline(s string) bool { return baseline[s] }

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// npmBins maps npm package names to the bin names they install when they
// differ from the package name. Used to recognise project-local binaries
// in package.json scripts without needing node_modules.
var npmBins = map[string][]string{
	"typescript":                          {"tsc", "tsserver"},
	"@angular/cli":                        {"ng"},
	"@vue/cli":                            {"vue"},
	"webpack-cli":                         {"webpack"},
	"@babel/cli":                          {"babel"},
	"npm-run-all":                         {"run-s", "run-p", "npm-run-all"},
	"npm-run-all2":                        {"run-s", "run-p", "npm-run-all"},
	"@nestjs/cli":                         {"nest"},
	"@playwright/test":                    {"playwright"},
	"@storybook/cli":                      {"sb", "storybook"},
	"postcss-cli":                         {"postcss"},
	"@biomejs/biome":                      {"biome"},
	"@sveltejs/kit":                       {"svelte-kit"},
	"@changesets/cli":                     {"changeset"},
	"@vercel/ncc":                         {"ncc"},
	"firebase-tools":                      {"firebase"},
	"serverless":                          {"serverless", "sls"},
	"aws-cdk":                             {"cdk"},
	"react-scripts":                       {"react-scripts"},
	"vue-tsc":                             {"vue-tsc"},
	"@vue/cli-service":                    {"vue-cli-service"},
	"jest-cli":                            {"jest"},
	"mocha":                               {"mocha", "_mocha"},
	"c8":                                  {"c8"},
	"nyc":                                 {"nyc"},
	"rimraf":                              {"rimraf"},
	"cross-env":                           {"cross-env", "cross-env-shell"},
	"dotenv-cli":                          {"dotenv"},
	"markdownlint-cli":                    {"markdownlint"},
	"markdownlint-cli2":                   {"markdownlint-cli2"},
	"@redocly/cli":                        {"redocly", "openapi"},
	"@openapitools/openapi-generator-cli": {"openapi-generator-cli"},
	"netlify-cli":                         {"netlify", "ntl"},
	"@expo/cli":                           {"expo"},
	"expo":                                {"expo"},
	"react-native":                        {"react-native"},
	"@react-native-community/cli":         {"react-native"},
	"electron-builder":                    {"electron-builder"},
	"@electron-forge/cli":                 {"electron-forge"},
	"esbuild":                             {"esbuild"},
	"@swc/cli":                            {"swc"},
	"vite-node":                           {"vite-node"},
	"concurrently":                        {"concurrently", "conc"},
	"http-server":                         {"http-server"},
	"serve":                               {"serve"},
	"wait-on":                             {"wait-on"},
	"start-server-and-test":               {"start-server-and-test", "server-test"},
	"husky":                               {"husky"},
	"@commitlint/cli":                     {"commitlint"},
	"ts-jest":                             nil,
	"@microsoft/api-extractor":            {"api-extractor"},
	"drizzle-kit":                         {"drizzle-kit"},
	"@graphql-codegen/cli":                {"graphql-codegen", "gql-gen"},
	"protoc-gen-ts":                       {"protoc-gen-ts"},
	"grpc-tools":                          {"grpc_tools_node_protoc", "grpc_tools_node_protoc_plugin"},
	"@bufbuild/buf":                       {"buf"},
	"@bufbuild/protoc-gen-es":             {"protoc-gen-es"},
	"sass":                                {"sass"},
	"node-sass":                           {"node-sass"},
	"less":                                {"lessc"},
	"stylelint":                           {"stylelint"},
	"semantic-release":                    {"semantic-release"},
	"standard-version":                    {"standard-version"},
	"release-it":                          {"release-it"},
	"patch-package":                       {"patch-package"},
	"ts-node-dev":                         {"ts-node-dev", "tsnd"},
	"@tailwindcss/cli":                    {"tailwindcss"},
	"tailwindcss":                         {"tailwindcss"},
	"wrangler":                            {"wrangler", "wrangler2"},
	"@cloudflare/wrangler":                {"wrangler"},
	"knip":                                {"knip"},
	"tsup":                                {"tsup"},
	"unbuild":                             {"unbuild"},
	"lerna":                               {"lerna"},
	"nx":                                  {"nx"},
	"turbo":                               {"turbo"},
	"prisma":                              {"prisma"},
	"@prisma/client":                      nil,
	"supabase":                            {"supabase"},
	"@supabase/cli":                       {"supabase"},
	"pm2":                                 {"pm2", "pm2-runtime"},
	"vercel":                              {"vercel", "vc"},
	"@ionic/cli":                          {"ionic"},
	"@capacitor/cli":                      {"cap"},
	"gatsby-cli":                          {"gatsby"},
	"@11ty/eleventy":                      {"eleventy"},
	"@docusaurus/core":                    {"docusaurus"},
	"@remix-run/dev":                      {"remix"},
	"@sentry/cli":                         {"sentry-cli"},
	"newman":                              {"newman"},
	"lint-staged":                         {"lint-staged"},
	"jsdoc":                               {"jsdoc"},
	"typedoc":                             {"typedoc"},
	"@mermaid-js/mermaid-cli":             {"mmdc"},
	"pkg":                                 {"pkg"},
	"@vscode/vsce":                        {"vsce"},
	"vsce":                                {"vsce"},
	"ovsx":                                {"ovsx"},
	"@stoplight/spectral-cli":             {"spectral"},
	"license-checker":                     {"license-checker"},
	"@lhci/cli":                           {"lhci"},
	"lighthouse":                          {"lighthouse"},
}

// NPMBins returns the executables an npm package is known to install.
// Unknown packages are assumed to install a bin named after the package
// (without scope).
func NPMBins(pkg string) []string {
	if b, ok := npmBins[pkg]; ok {
		return b
	}
	return []string{lastSegment(pkg)}
}

// cargoBuiltins are `cargo <sub>` subcommands that ship with cargo itself.
var cargoBuiltins = set(
	"add", "bench", "build", "b", "check", "c", "clean", "clippy", "config", "doc", "d", "fetch",
	"fix", "fmt", "generate-lockfile", "help", "init", "install", "locate-project", "login",
	"logout", "metadata", "miri", "new", "owner", "package", "pkgid", "publish", "remove", "report",
	"run", "r", "rustc", "rustdoc", "search", "test", "t", "tree", "uninstall", "update", "vendor",
	"verify-project", "version", "yank", "info",
)

// IsCargoBuiltin reports whether `cargo <sub>` is built in (otherwise it
// resolves to an external `cargo-<sub>` binary).
func IsCargoBuiltin(sub string) bool {
	return cargoBuiltins[sub] || sub == "" || sub[0] == '-' || sub[0] == '+'
}
