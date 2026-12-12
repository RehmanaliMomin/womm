package detect

import (
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/RehmanaliMomin/womm/internal/catalog"
	"github.com/RehmanaliMomin/womm/internal/shellcmd"
)

// Script contexts tell the classifier where a command came from.
const (
	ctxMake   = "make"
	ctxNPM    = "npm-script"
	ctxShell  = "shell-script"
	ctxCI     = "ci"
	ctxTask   = "task-runner"
	ctxDocker = "dockerfile"
)

// addScript records the commands and installs in a shell snippet.
// baseLine is the line of the snippet's first line in file.
func (p *Project) addScript(src, file string, baseLine int, ctx string) {
	res := shellcmd.Parse(src)
	if ctx == ctxShell {
		res = shellcmd.ParseFile(src)
	}
	for _, in := range res.Installs {
		p.recordInstall(in, Source{File: file, Line: baseLine + in.Line - 1})
	}
	if ctx == ctxDocker {
		// commands inside image builds run in the image, not on the dev machine
		return
	}
	for _, c := range res.Calls {
		p.recordCall(c, Source{File: file, Line: baseLine + c.Line - 1}, ctx)
		if res.Guarded[c.Name] {
			if u := p.Usages[c.Name]; u != nil {
				u.Optional = true
			}
		}
	}
}

func (p *Project) recordCall(c shellcmd.Call, src Source, ctx string) {
	name := c.Name
	if strings.Contains(name, "/") || strings.HasPrefix(name, "~") || strings.HasPrefix(name, ".") {
		return // ./scripts/foo.sh, bin/thing, ~/x: project-local or path-qualified
	}
	if catalog.IsShellWord(name) {
		return
	}
	// `cargo nextest` runs the external binary cargo-nextest
	if name == "cargo" && len(c.Args) > 0 && !catalog.IsCargoBuiltin(c.Args[0]) && c.Args[0] != "" {
		p.recordCall(shellcmd.Call{Name: "cargo-" + c.Args[0], Line: c.Line, Via: c.Via}, src, ctx)
	}
	// `go tool X`, `go run X`, `python -m X` run project-managed code
	u := p.Usages[name]
	if u == nil {
		u = &Usage{Bin: name, Local: true}
		p.Usages[name] = u
	}
	if c.Via == "" {
		u.Local = false
	}
	if src.Note == "" && c.Via != "" {
		src.Note = "via " + c.Via
	}
	if ctx == ctxNPM {
		src.Note = strings.TrimSpace(src.Note + " npm script")
	}
	for _, s := range u.Sources {
		if s.File == src.File && s.Line == src.Line {
			return
		}
	}
	if len(u.Sources) < 25 {
		u.Sources = append(u.Sources, src)
	}
	if u.ctx == nil {
		u.ctx = map[string]bool{}
	}
	u.ctx[ctx] = true
}

// recordInstall turns "apt-get install jq" into a declaration of jq.
func (p *Project) recordInstall(in shellcmd.Install, src Source) {
	pkg := in.Package
	switch in.Manager {
	case "go":
		// github.com/x/y/cmd/z@v1 -> z
		pkg = strings.SplitN(pkg, "@", 2)[0]
		base := path.Base(pkg)
		if regexp.MustCompile(`^v\d+$`).MatchString(base) {
			base = path.Base(path.Dir(pkg))
		}
		src.Note = "go install"
		p.declare(base, src)
		return
	case "npm":
		name := pkg
		if at := strings.LastIndex(name, "@"); at > 0 {
			name = name[:at]
		}
		src.Note = "npm -g"
		for _, b := range catalog.NPMBins(name) {
			p.declare(b, src)
		}
		p.declareTool(name, src)
		return
	case "pip", "gem", "cargo":
		name := regexp.MustCompile(`[=<>~!\[@].*$`).ReplaceAllString(pkg, "")
		src.Note = in.Manager + " install"
		p.declareTool(name, src)
		for _, t := range catalog.All() {
			if (in.Manager == "pip" && t.Pip == name) || (in.Manager == "gem" && t.Gem == name) || (in.Manager == "cargo" && t.Cargo == name) {
				for _, b := range t.Bins {
					p.declare(b, src)
				}
			}
		}
		return
	case "mise":
		name := strings.SplitN(pkg, "@", 2)[0]
		src.Note = "mise"
		p.declareTool(lastPathElem(name), src)
		return
	}
	src.Note = in.Manager + " install"
	for _, b := range catalog.PackageToBins(pkg) {
		p.declare(b, src)
	}
	p.declareTool(pkg, src)
}

func lastPathElem(s string) string {
	if i := strings.LastIndexAny(s, "/:"); i >= 0 {
		return s[i+1:]
	}
	return s
}

// ---- Makefiles ------------------------------------------------------------

var (
	makeAssignRe    = regexp.MustCompile(`^(?:export\s+|override\s+)?([A-Za-z_][A-Za-z0-9_.-]*)\s*(?:\?|:|::|\+|!)?=\s*(.*)$`)
	makeTargetRe    = regexp.MustCompile(`^([A-Za-z0-9_./%-][A-Za-z0-9_./% -]*?)\s*::?(?:[^=]|$)`)
	makeVarRe       = regexp.MustCompile(`\$[({]([^)}]+)[)}]`)
	makeDirectiveRe = regexp.MustCompile(`^-?(ifeq|ifneq|ifdef|ifndef|else|endif|include|sinclude|define|endef|export|unexport|override|vpath|undefine)\b`)
)

func (p *Project) detectMake() {
	for _, f := range p.filesNamed(func(b string) bool {
		return b == "Makefile" || b == "makefile" || b == "GNUmakefile" || strings.HasSuffix(b, ".mk")
	}, 2) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.evidence("make", Source{File: f})
		vars := map[string]string{"MAKE": "make", "CURDIR": ".", "SHELL": "sh"}
		lines := strings.Split(content, "\n")
		// first pass: simple variable assignments and target names
		for _, line := range lines {
			if strings.HasPrefix(line, "\t") {
				continue
			}
			if m := makeAssignRe.FindStringSubmatch(line); m != nil {
				if _, exists := vars[m[1]]; !exists || m[1] != "MAKE" {
					vars[m[1]] = strings.TrimSpace(m[2])
				}
				continue
			}
			if m := makeTargetRe.FindStringSubmatch(line); m != nil && !strings.HasPrefix(line, ".") {
				for _, t := range strings.Fields(m[1]) {
					p.scripts[t] = true
				}
			}
		}
		// second pass: recipes (joining backslash continuations). A
		// tab-indented line is only a recipe inside a rule; elsewhere it is
		// an indented conditional or variable.
		inRule := false
		for i := 0; i < len(lines); i++ {
			line := lines[i]
			if !strings.HasPrefix(line, "\t") {
				t := strings.TrimSpace(line)
				switch {
				case t == "" || strings.HasPrefix(t, "#"):
				case makeAssignRe.MatchString(line):
					inRule = false
				case makeTargetRe.MatchString(line) && !makeDirectiveRe.MatchString(t):
					inRule = true
				case makeDirectiveRe.MatchString(t):
					// conditionals do not end a rule
				default:
					inRule = false
				}
				continue
			}
			if !inRule || makeDirectiveRe.MatchString(strings.TrimSpace(line)) {
				continue
			}
			start := i + 1
			recipe := strings.TrimPrefix(line, "\t")
			for strings.HasSuffix(strings.TrimRight(recipe, " "), "\\") && i+1 < len(lines) {
				recipe = strings.TrimSuffix(strings.TrimRight(recipe, " "), "\\") + " " + strings.TrimSpace(lines[i+1])
				i++
			}
			recipe = strings.TrimLeft(recipe, "@-+ \t")
			p.addScript(expandMake(recipe, vars, 0), f, start, ctxMake)
		}
	}
}

// expandMake resolves $(VAR) references against simple assignments.
// Unresolvable references (functions, automatic variables) become a
// non-literal shell expansion so they are ignored as command names.
func expandMake(s string, vars map[string]string, depth int) string {
	s = strings.ReplaceAll(s, "$$", "\x00")
	s = makeVarRe.ReplaceAllStringFunc(s, func(m string) string {
		name := makeVarRe.FindStringSubmatch(m)[1]
		if v, ok := vars[name]; ok && depth < 5 && !strings.Contains(name, " ") {
			return expandMake(v, vars, depth+1)
		}
		return "${WOMM_UNRESOLVED}"
	})
	// automatic variables like $@ $< $^
	s = regexp.MustCompile(`\$[@<^?*%+|]`).ReplaceAllString(s, "x")
	return strings.ReplaceAll(s, "\x00", "$")
}

// ---- justfile, Taskfile, Procfile -----------------------------------------

func (p *Project) detectTaskRunners() {
	for _, f := range p.filesNamed(named("justfile", "Justfile", ".justfile"), 1) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.evidence("just", Source{File: f})
		recipeRe := regexp.MustCompile(`^@?([A-Za-z0-9_-]+)[^:=]*:(?:[^=]|$)`)
		for i, line := range strings.Split(content, "\n") {
			if m := recipeRe.FindStringSubmatch(line); m != nil {
				p.scripts[m[1]] = true
				continue
			}
			if (strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")) && strings.TrimSpace(line) != "" {
				cmd := strings.TrimLeft(strings.TrimSpace(line), "@-")
				cmd = regexp.MustCompile(`\{\{[^}]*\}\}`).ReplaceAllString(cmd, "x")
				p.addScript(cmd, f, i+1, ctxTask)
			}
		}
	}
	for _, f := range p.filesNamed(named("Taskfile.yml", "Taskfile.yaml", "taskfile.yml", "taskfile.yaml"), 1) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		p.evidence("task", Source{File: f})
		var doc yaml.Node
		if yaml.Unmarshal([]byte(content), &doc) != nil {
			continue
		}
		tasks := mapGet(docRoot(&doc), "tasks")
		forEachMap(tasks, func(name string, task *yaml.Node) {
			p.scripts[name] = true
			for _, c := range seqItems(mapGet(task, "cmds")) {
				if c.Kind == yaml.ScalarNode {
					p.addScript(templateStrip(c.Value), f, scalarLine(c), ctxTask)
				} else if cmd := mapGet(c, "cmd"); cmd != nil {
					p.addScript(templateStrip(cmd.Value), f, scalarLine(cmd), ctxTask)
				}
			}
		})
	}
	for _, f := range p.filesNamed(func(b string) bool { return b == "Procfile" || strings.HasPrefix(b, "Procfile.") }, 1) {
		content, ok := p.read(f)
		if !ok {
			continue
		}
		for i, line := range strings.Split(content, "\n") {
			if k, cmd, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(strings.TrimSpace(k), "#") {
				p.addScript(strings.TrimSpace(cmd), f, i+1, ctxTask)
			}
		}
	}
}

func templateStrip(s string) string {
	return regexp.MustCompile(`\{\{[^}]*\}\}`).ReplaceAllString(s, "x")
}

// ---- standalone shell scripts ---------------------------------------------

const maxShellScripts = 300

func (p *Project) detectShellScripts() {
	n := 0
	for _, f := range p.files {
		if n >= maxShellScripts {
			break
		}
		base := path.Base(f)
		ext := path.Ext(base)
		isShell := ext == ".sh" || ext == ".bash"
		if strings.Contains(f, "complet") {
			continue // shell completion definitions are data, not commands
		}
		if !isShell && ext == "" && (strings.HasPrefix(f, "bin/") || strings.HasPrefix(f, "scripts/") || strings.HasPrefix(f, "script/") || strings.HasPrefix(f, "hack/") || strings.HasPrefix(f, "tools/")) {
			if content, ok := p.read(f); ok && strings.HasPrefix(content, "#!") {
				first := strings.SplitN(content, "\n", 2)[0]
				isShell = strings.Contains(first, "sh")
			}
		}
		if !isShell || strings.HasPrefix(f, ".husky/_/") {
			continue
		}
		content, ok := p.read(f)
		if !ok || strings.HasPrefix(content, "#compdef") {
			continue
		}
		if first := strings.SplitN(content, "\n", 2)[0]; strings.HasPrefix(first, "#!") && (strings.Contains(first, "zsh") || strings.Contains(first, "fish")) {
			continue
		}
		n++
		p.addScript(content, f, 1, ctxShell)
	}
}

// ---- small YAML helpers ---------------------------------------------------

func docRoot(n *yaml.Node) *yaml.Node {
	if n != nil && n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		return n.Content[0]
	}
	return n
}

func mapGet(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func forEachMap(n *yaml.Node, fn func(key string, val *yaml.Node)) {
	if n == nil || n.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		fn(n.Content[i].Value, n.Content[i+1])
	}
}

func seqItems(n *yaml.Node) []*yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.SequenceNode {
		return n.Content
	}
	if n.Kind == yaml.ScalarNode {
		return []*yaml.Node{n}
	}
	return nil
}

// scalarLine returns the line where a scalar's text begins (block scalars
// start on the line after their indicator).
func scalarLine(n *yaml.Node) int {
	if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return n.Line + 1
	}
	return n.Line
}

func scalarStrings(n *yaml.Node) []string {
	var out []string
	for _, it := range seqItems(n) {
		if it.Kind == yaml.ScalarNode && it.Value != "" {
			out = append(out, it.Value)
		}
	}
	return out
}
