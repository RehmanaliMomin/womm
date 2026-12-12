// Package shellcmd extracts the external commands a shell snippet invokes,
// and the packages it installs, using a real shell parser (mvdan.cc/sh) with
// a forgiving tokenizer fallback for snippets that are not valid shell
// (Makefile recipes with leftover make syntax, Windows-isms, templating).
package shellcmd

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Call is one invocation of an executable.
type Call struct {
	Name string
	Args []string // literal args only (non-literal words become "")
	Line int      // 1-based, relative to the snippet
	// Via is set when the command was reached through a runner such as
	// "npx", "bundle exec" or "poetry run": the binary is provided by the
	// project's own dependency set, not the machine.
	Via string
}

// Install is a package installed by the snippet (apt-get install jq, ...).
type Install struct {
	Manager string // apt, apk, yum, brew, pip, pipx, npm, go, cargo, gem, mise
	Package string
	Line    int
}

// Result is everything extracted from one snippet.
type Result struct {
	Calls    []Call
	Installs []Install
	Funcs    map[string]bool // functions defined in the snippet
	// Guarded are executables whose presence the snippet checks first
	// (command -v X, hash X, which X, type X): usually an optional tool
	// with a fallback.
	Guarded  map[string]bool
	Fallback bool // true if the tokenizer fallback was used
}

// Parse analyses a shell snippet. If the snippet is not valid shell, a
// forgiving tokenizer is used instead (good for one-line recipes).
func Parse(src string) Result { return parse(src, true) }

// ParseFile analyses a whole script. Files that do not parse as shell
// (zsh-only syntax, templates) yield nothing rather than tokenizer noise.
func ParseFile(src string) Result { return parse(src, false) }

func parse(src string, fallback bool) Result {
	res := Result{Funcs: map[string]bool{}, Guarded: map[string]bool{}}
	p := syntax.NewParser(syntax.Variant(syntax.LangBash))
	f, err := p.Parse(strings.NewReader(src), "")
	if err != nil && !fallback {
		res.Fallback = true
		return res
	}
	if err != nil {
		res.Fallback = true
		for i, line := range strings.Split(src, "\n") {
			for _, seg := range splitSegments(line) {
				words := fields(seg)
				if len(words) == 0 {
					continue
				}
				res.addCall(words, i+1, 0)
			}
		}
		return res
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.FuncDecl:
			res.Funcs[x.Name.Value] = true
		case *syntax.CallExpr:
			if len(x.Args) == 0 {
				return true
			}
			words := make([]string, len(x.Args))
			for i, w := range x.Args {
				words[i] = wordLit(w)
			}
			res.addCall(words, int(x.Args[0].Pos().Line()), 0)
		}
		return true
	})
	// drop calls to functions defined in the same snippet
	kept := res.Calls[:0]
	for _, c := range res.Calls {
		if !res.Funcs[c.Name] {
			kept = append(kept, c)
		}
	}
	res.Calls = kept
	return res
}

// wordLit renders a word if it is entirely literal (including quoted
// literals); otherwise it returns "".
func wordLit(w *syntax.Word) string {
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, dp := range p.Parts {
				lit, ok := dp.(*syntax.Lit)
				if !ok {
					return ""
				}
				b.WriteString(lit.Value)
			}
		default:
			return ""
		}
	}
	return b.String()
}

var cmdNameRe = regexp.MustCompile(`^[A-Za-z0-9_./~+]([A-Za-z0-9_./+@:-]*[A-Za-z0-9_+])?$`)

var hasLetterRe = regexp.MustCompile(`[A-Za-z]`)

var allCapsRe = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

var leadingKeywords = map[string]bool{"if": true, "then": true, "else": true, "elif": true, "do": true, "while": true, "until": true, "!": true, "{": true, "(": true}

var assignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// wrappers run the next word as a command.
var wrappers = map[string]bool{
	"sudo": true, "exec": true, "command": true, "time": true, "nohup": true, "nice": true,
	"env": true, "xargs": true, "watch": true, "timeout": true, "gtimeout": true, "doas": true,
	"stdbuf": true, "caffeinate": true, "chronic": true, "unbuffer": true, "builtin": true,
	"entr": true, "parallel": true,
}

// wrappersThatAreTools are wrappers that are also external tools worth
// recording themselves.
var wrappersThatAreTools = map[string]bool{"timeout": true, "gtimeout": true, "watch": true, "entr": true, "parallel": true, "xargs": false}

const maxDepth = 4

func (r *Result) addCall(words []string, line, depth int) {
	if depth > maxDepth || len(words) == 0 {
		return
	}
	// skip leading VAR=value assignments
	for len(words) > 0 && assignRe.MatchString(words[0]) {
		words = words[1:]
	}
	for len(words) > 0 && leadingKeywords[words[0]] {
		words = words[1:]
	}
	if len(words) == 0 || words[0] == "" || allCapsRe.MatchString(words[0]) || !cmdNameRe.MatchString(words[0]) || !hasLetterRe.MatchString(words[0]) {
		return
	}
	name := words[0]
	args := words[1:]
	switch {
	case name == "command" && len(args) >= 2 && (args[0] == "-v" || args[0] == "-V"),
		name == "hash" || name == "type" || name == "which":
		for _, a := range args {
			if a != "" && !strings.HasPrefix(a, "-") {
				r.Guarded[a] = true
			}
		}
		return
	}
	if wrappers[name] {
		if wrappersThatAreTools[name] {
			r.Calls = append(r.Calls, Call{Name: name, Args: args, Line: line})
		}
		rest := skipWrapperArgs(name, args)
		r.addCall(rest, line, depth+1)
		return
	}
	switch name {
	case "sh", "bash", "zsh", "dash":
		// sh -c "inner" / bash -ec '...'
		for i, a := range args {
			if strings.HasPrefix(a, "-") && strings.Contains(a, "c") && i+1 < len(args) && args[i+1] != "" {
				inner := Parse(args[i+1])
				for _, c := range inner.Calls {
					c.Line = line
					r.Calls = append(r.Calls, c)
				}
				for _, in := range inner.Installs {
					in.Line = line
					r.Installs = append(r.Installs, in)
				}
				return
			}
		}
	}
	r.Calls = append(r.Calls, Call{Name: name, Args: args, Line: line})
	r.detectRunner(name, args, line)
	r.detectInstall(name, args, line)
}

// detectRunner records commands executed through a project-local runner.
func (r *Result) detectRunner(name string, args []string, line int) {
	var inner []string
	via := ""
	switch name {
	case "npx", "bunx", "pnpx":
		inner, via = stripFlags(args), name
	case "pnpm", "yarn", "npm", "bun":
		if len(args) >= 2 && (args[0] == "exec" || args[0] == "dlx" || args[0] == "x") {
			inner, via = stripFlags(args[1:]), name+" "+args[0]
		}
	case "bundle":
		if len(args) >= 2 && args[0] == "exec" {
			inner, via = args[1:], "bundle exec"
		}
	case "poetry", "pipenv", "pdm", "hatch", "uv", "rye":
		if len(args) >= 2 && args[0] == "run" {
			inner, via = stripFlags(args[1:]), name+" run"
		}
	case "uvx", "pipx":
		if name == "uvx" {
			inner, via = stripFlags(args), "uvx"
		} else if len(args) >= 2 && args[0] == "run" {
			inner, via = stripFlags(args[1:]), "pipx run"
		}
	case "mise":
		if len(args) >= 2 && (args[0] == "exec" || args[0] == "x") {
			for i, a := range args {
				if a == "--" && i+1 < len(args) {
					inner, via = args[i+1:], "mise exec"
				}
			}
		}
	case "docker", "podman":
		// commands run inside containers are not host dependencies
		return
	}
	if len(inner) > 0 && inner[0] != "" {
		r.Calls = append(r.Calls, Call{Name: inner[0], Args: inner[1:], Line: line, Via: via})
	}
}

func stripFlags(args []string) []string {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			return args[i:]
		}
		if a == "--" {
			return args[i+1:]
		}
	}
	return nil
}

func skipWrapperArgs(name string, args []string) []string {
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--":
			return args[i+1:]
		case strings.HasPrefix(a, "-"):
			// flags that take a value
			if (name == "sudo" && (a == "-u" || a == "-g")) || (name == "xargs" && (a == "-I" || a == "-n" || a == "-P" || a == "-L" || a == "-d")) ||
				(name == "timeout" && (a == "-s" || a == "-k")) || (name == "nice" && a == "-n") || (name == "watch" && a == "-n") {
				i++
			}
			i++
		case name == "env" && assignRe.MatchString(a):
			i++
		case (name == "timeout" || name == "gtimeout") && isDuration(a):
			i++
		default:
			return args[i:]
		}
	}
	return nil
}

var durationRe = regexp.MustCompile(`^\d+(\.\d+)?[smhd]?$`)

func isDuration(s string) bool { return durationRe.MatchString(s) }

func (r *Result) detectInstall(name string, args []string, line int) {
	add := func(mgr string, pkgs []string) {
		for _, p := range pkgs {
			if p == "" || strings.HasPrefix(p, "-") || strings.ContainsAny(p, "$*") {
				continue
			}
			r.Installs = append(r.Installs, Install{Manager: mgr, Package: p, Line: line})
		}
	}
	nonFlags := func(xs []string) []string {
		var out []string
		skipNext := false
		for _, x := range xs {
			if skipNext {
				skipNext = false
				continue
			}
			if x == "-r" || x == "--requirement" || x == "-c" || x == "--constraint" || x == "-t" || x == "--target" || x == "--index-url" || x == "-i" || x == "--prefix" {
				skipNext = true
				continue
			}
			if strings.HasPrefix(x, "-") || x == "" {
				continue
			}
			out = append(out, x)
		}
		return out
	}
	sub := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch name {
	case "apt-get", "apt", "aptitude":
		if sub(0) == "install" || (len(nonFlags(args)) > 0 && nonFlags(args)[0] == "install") {
			ps := nonFlags(args)
			add("apt", ps[1:])
		}
	case "apk":
		if nf := nonFlags(args); len(nf) > 0 && nf[0] == "add" {
			add("apk", nf[1:])
		}
	case "yum", "dnf", "microdnf", "zypper":
		if nf := nonFlags(args); len(nf) > 0 && nf[0] == "install" {
			add("yum", nf[1:])
		}
	case "brew", "port":
		if nf := nonFlags(args); len(nf) > 0 && nf[0] == "install" {
			add("brew", nf[1:])
		}
	case "choco", "scoop", "winget":
		if nf := nonFlags(args); len(nf) > 0 && nf[0] == "install" {
			add("choco", nf[1:])
		}
	case "pip", "pip3", "pipx":
		if nf := nonFlags(args); len(nf) > 0 && nf[0] == "install" {
			add("pip", nf[1:])
		}
	case "python", "python3":
		// python -m pip install X
		if len(args) >= 3 && args[0] == "-m" && args[1] == "pip" {
			if nf := nonFlags(args[2:]); len(nf) > 0 && nf[0] == "install" {
				add("pip", nf[1:])
			}
		}
	case "uv":
		if len(args) >= 3 && args[0] == "tool" && args[1] == "install" {
			add("pip", nonFlags(args[2:]))
		}
		if len(args) >= 3 && args[0] == "pip" && args[1] == "install" {
			add("pip", nonFlags(args[2:]))
		}
	case "npm", "pnpm", "yarn", "bun":
		global := false
		for _, a := range args {
			if a == "-g" || a == "--global" || a == "global" {
				global = true
			}
		}
		if nf := nonFlags(args); global && len(nf) > 0 {
			start := 1
			if nf[0] == "global" && len(nf) > 1 {
				start = 2
			}
			add("npm", nf[start:])
		}
	case "corepack":
		if nf := nonFlags(args); len(nf) >= 2 && (nf[0] == "prepare" || nf[0] == "use" || nf[0] == "install") {
			add("npm", nf[1:])
		}
		if sub(0) == "enable" {
			add("npm", []string{"pnpm", "yarn"})
		}
	case "go":
		if sub(0) == "install" || (sub(0) == "get" && len(args) > 1) {
			add("go", nonFlags(args[1:]))
		}
	case "cargo":
		if sub(0) == "install" || sub(0) == "binstall" {
			add("cargo", nonFlags(args[1:]))
		}
	case "gem":
		if sub(0) == "install" {
			add("gem", nonFlags(args[1:]))
		}
	case "mise", "asdf", "rtx":
		if nf := nonFlags(args); len(nf) >= 2 && (nf[0] == "use" || nf[0] == "install" || nf[0] == "plugin") {
			rest := nf[1:]
			if nf[0] == "plugin" && len(nf) >= 3 {
				rest = nf[2 : 2+1]
			}
			add("mise", rest)
		}
	}
}

// ---- fallback tokenizer -------------------------------------------------

var segSplitRe = regexp.MustCompile(`&&|\|\||[;|&()` + "`" + `]|\$\(`)

func splitSegments(line string) []string {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return nil
	}
	return segSplitRe.Split(line, -1)
}

func fields(seg string) []string {
	var out []string
	for _, f := range strings.Fields(seg) {
		f = strings.Trim(f, `"'`)
		if strings.ContainsAny(f, "$%{}") {
			f = ""
		}
		out = append(out, f)
	}
	return out
}
