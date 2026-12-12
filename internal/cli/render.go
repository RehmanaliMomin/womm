package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/RehmanaliMomin/womm/internal/analyze"
	"github.com/RehmanaliMomin/womm/internal/badge"
	"github.com/RehmanaliMomin/womm/internal/catalog"
	"github.com/RehmanaliMomin/womm/internal/generate"
	"github.com/RehmanaliMomin/womm/internal/spec"
	"github.com/RehmanaliMomin/womm/internal/ui"
	"github.com/RehmanaliMomin/womm/internal/verify"
)

func displayPath(root string) string {
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(wd, root); err == nil && !strings.HasPrefix(rel, "..") {
			if rel == "." {
				return "."
			}
			return "./" + rel
		}
	}
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(root, home) {
		return "~" + strings.TrimPrefix(root, home)
	}
	return root
}

func header(p *ui.Printer, cmd string, r *analyze.Report) {
	stacks := "no recognised stack"
	if len(r.Stacks) > 0 {
		stacks = strings.Join(r.Stacks, ", ")
	}
	p.Printf("%s %s %s\n", p.Bold("womm "+cmd), displayPath(r.Root), p.Dim("("+stacks+")"))
}

func symbol(p *ui.Printer, s analyze.Status) string {
	switch s {
	case analyze.OK, analyze.Provided:
		return p.Green("✓")
	case analyze.Drift, analyze.Unpinned, analyze.Unchecked:
		return p.Yellow("!")
	}
	return p.Red("✗")
}

func toolRows(p *ui.Printer, r *analyze.Report) [][]string {
	var rows [][]string
	for _, t := range r.Tools {
		req := t.Required
		if req == "" {
			req = p.Dim("(no version declared)")
		}
		src := ""
		if t.Source != "" {
			src = p.Dim(t.Source)
		}
		have := t.Found
		switch {
		case t.Status == analyze.Missing:
			have = p.Red("not installed")
		case t.Status == analyze.Provided && t.Found == "":
			have = p.Dim("—")
		case have == "" && t.Path != "":
			have = p.Dim("installed")
		}
		detail := ""
		switch t.Status {
		case analyze.Mismatch:
			detail = p.Red("mismatch")
		case analyze.Drift:
			detail = p.Yellow("drift")
		case analyze.Unpinned:
			detail = p.Yellow("unpinned")
		case analyze.Provided:
			detail = p.Dim(t.Detail)
		case analyze.Unchecked:
			detail = p.Dim(t.Detail)
		}
		rows = append(rows, []string{symbol(p, t.Status), t.Tool, req, src, have, detail})
	}
	return rows
}

func renderScan(p *ui.Printer, r *analyze.Report, verbose bool, line, src string) {
	header(p, "scan", r)

	if len(r.Tools) > 0 {
		p.Section("Toolchain")
		p.Table("  ", append([][]string{{"", p.Dim("tool"), p.Dim("project wants"), p.Dim("declared in"), p.Dim("you have"), ""}}, toolRows(p, r)...))
		for _, t := range r.Tools {
			for _, c := range t.Conflicts {
				p.Printf("  %s %s: %s\n", p.Yellow("!"), t.Tool, c)
			}
			if t.Status == analyze.Mismatch || t.Status == analyze.Missing {
				if t.Fix != "" {
					p.Printf("    %s %s %s\n", p.Dim("fix"), t.Tool+":", p.Cyan(t.Fix))
				}
			}
		}
		for _, t := range r.Tools {
			if t.Status == analyze.Unpinned {
				p.Printf("  %s %s is needed (%s) but no version is declared anywhere; it works with your %s.\n", p.Yellow("!"), t.Tool, t.Source, orDash(t.Found))
			}
		}
	}

	cmds := r.VisibleCommands(verbose)
	var hereOnly, nowhere, prose, declared, ciOnly, optional []analyze.CommandCheck
	for _, c := range cmds {
		switch {
		case c.Optional && c.Status != analyze.Declared:
			optional = append(optional, c)
		case c.CIOnly && c.Status != analyze.Declared:
			ciOnly = append(ciOnly, c)
		case c.Status == analyze.Undocumented && c.Installed:
			hereOnly = append(hereOnly, c)
		case c.Status == analyze.Undocumented:
			nowhere = append(nowhere, c)
		case c.Status == analyze.Documented:
			prose = append(prose, c)
		default:
			declared = append(declared, c)
		}
	}
	if len(hereOnly) > 0 {
		p.Section("Works on your machine only (used, but declared nowhere)")
		var rows [][]string
		for _, c := range groupCommands(hereOnly) {
			note := ""
			if c.MacMissing && r.OS != "darwin" {
				note = p.Yellow("not on macOS by default")
			}
			if !c.Known {
				note = strings.TrimSpace(note + " " + p.Dim("(unrecognised tool)"))
			}
			rows = append(rows, []string{p.Yellow("!"), c.Bin, p.Dim(strings.Join(c.UsedAt, ", ")), "you have " + orWord(c.Found, "it"), note})
		}
		p.Table("  ", rows)
	}
	if len(nowhere) > 0 {
		p.Section("Undocumented and missing here too")
		var rows [][]string
		for _, c := range groupCommands(nowhere) {
			rows = append(rows, []string{p.Red("✗"), c.Bin, p.Dim(strings.Join(c.UsedAt, ", ")), p.Cyan(c.Fix)})
		}
		p.Table("  ", rows)
	}
	if len(prose) > 0 {
		p.Section("Mentioned in docs only (not machine-readable)")
		var rows [][]string
		for _, c := range groupCommands(prose) {
			have := p.Red("missing here")
			if c.Installed {
				have = "you have " + orWord(c.Found, "it")
			}
			rows = append(rows, []string{p.Yellow("~"), c.Bin, p.Dim(strings.Join(c.UsedAt, ", ")), p.Dim("in " + c.DocumentedAt[0]), have})
		}
		p.Table("  ", rows)
	}
	if verbose && len(declared) > 0 {
		p.Section("Declared")
		var rows [][]string
		for _, c := range declared {
			rows = append(rows, []string{p.Green("✓"), c.Bin, p.Dim(strings.Join(c.DeclaredAt, ", "))})
		}
		p.Table("  ", rows)
	} else if len(declared) > 0 {
		p.Printf("\n  %s %d more tool(s) are properly declared %s\n", p.Green("✓"), len(declared), p.Dim("(-v to list)"))
	}
	if len(optional) > 0 {
		var names []string
		for _, c := range groupCommands(optional) {
			names = append(names, c.Bin)
		}
		p.Printf("  %s optional tools (scripts check for them first): %s\n", p.Dim("·"), p.Dim(strings.Join(names, ", ")))
	}
	if len(ciOnly) > 0 {
		if verbose {
			p.Section("Used only in CI (runner-provided)")
			var rows [][]string
			for _, c := range ciOnly {
				rows = append(rows, []string{p.Dim("·"), c.Bin, p.Dim(strings.Join(c.UsedAt, ", "))})
			}
			p.Table("  ", rows)
		} else {
			var names []string
			for _, c := range ciOnly {
				names = append(names, c.Bin)
			}
			p.Printf("  %s CI-only tools, assumed preinstalled on runners: %s\n", p.Dim("·"), p.Dim(strings.Join(names, ", ")))
		}
	}

	if len(r.Services) > 0 {
		p.Section("Services")
		var rows [][]string
		for _, s := range r.Services {
			where := p.Yellow("not in any compose file")
			mark := p.Yellow("!")
			if s.InCompose {
				where, mark = p.Green("in compose"), p.Green("✓")
			}
			switch {
			case s.Kind == "sql":
				where, mark = p.Dim("engine unknown"), p.Dim("?")
			case s.InCompose:
			case s.Confidence == "alternative":
				where, mark = p.Dim("alternative SQL engine"), p.Dim("·")
			case s.Confidence == "low":
				where, mark = p.Dim("weak evidence, maybe optional"), p.Dim("?")
			}
			ev := s.Evidence
			if len(ev) > 2 {
				ev = append(ev[:2:2], fmt.Sprintf("+%d", len(s.Evidence)-2))
			}
			port := ""
			if s.Port > 0 {
				port = fmt.Sprintf(":%d", s.Port)
			}
			rows = append(rows, []string{mark, s.Name, port, where, p.Dim(strings.Join(ev, ", "))})
		}
		p.Table("  ", rows)
	}

	if r.Env.Used > 0 || r.Env.Documented > 0 {
		p.Section("Environment (names only, values never read)")
		ex := r.Env.ExampleFile
		where := " (no .env.example)"
		if ex != "" {
			where = " in " + ex
		} else if r.Env.Documented > 0 {
			where = " in the docs (no .env.example)"
		}
		p.Printf("  %d read by the code, %d documented%s\n", r.Env.Used, r.Env.Documented, where)
		if len(r.Env.Missing) > 0 {
			var rows [][]string
			for i, m := range r.Env.Missing {
				if i == 20 && !verbose {
					rows = append(rows, []string{"", p.Dim(fmt.Sprintf("+%d more (-v or --json for all)", len(r.Env.Missing)-20)), ""})
					break
				}
				rows = append(rows, []string{p.Yellow("!"), m.Name, p.Dim(m.At)})
			}
			if r.Env.ExampleFile == "" {
				p.Printf("  undocumented (womm init writes them to .env.example):\n")
			} else {
				p.Printf("  missing from %s:\n", ex)
			}
			p.Table("    ", rows)
		}
		if n := len(r.Env.Optional); n > 0 {
			if verbose {
				var names []string
				for _, o := range r.Env.Optional {
					names = append(names, o.Name)
				}
				p.Printf("  %s optional (the code has a default): %s\n", p.Dim("·"), p.Dim(strings.Join(names, ", ")))
			} else {
				p.Printf("  %s %d more undocumented name(s) have defaults in code %s\n", p.Dim("·"), n, p.Dim("(-v to list)"))
			}
		}
		if len(r.Env.DotEnv) > 0 {
			p.Printf("  %s local env file(s) present, not opened: %s\n", p.Dim("·"), strings.Join(r.Env.DotEnv, ", "))
		}
	}

	if len(r.Test) > 0 || len(r.Setup) > 0 {
		p.Section("How to run it")
		if len(r.Setup) > 0 {
			p.Printf("  setup  %s\n", p.Cyan(strings.Join(r.Setup, " && ")))
		}
		if len(r.Test) > 0 {
			p.Printf("  test   %s\n", p.Cyan(r.Test[0]))
		}
	}

	if verbose && len(r.Notes) > 0 {
		p.Section("Notes")
		for _, n := range r.Notes {
			p.Printf("  %s %s\n", p.Dim("·"), n)
		}
	}

	p.Println()
	s := r.Summary
	switch {
	case s.Risks() == 0 && s.MachineProblems() == 0:
		p.Printf("%s Nothing here depends on your machine in an undocumented way.\n", p.Green(p.Bold("Verdict:")))
	default:
		var parts []string
		if s.UndocumentedHere > 0 {
			parts = append(parts, plural(s.UndocumentedHere, "undocumented tool"))
		}
		if s.Unpinned > 0 {
			parts = append(parts, plural(s.Unpinned, "unpinned runtime"))
		}
		if s.Conflicts > 0 {
			parts = append(parts, plural(s.Conflicts, "version conflict"))
		}
		if s.EnvMissing > 0 {
			parts = append(parts, plural(s.EnvMissing, "undocumented env var"))
		}
		if s.ServicesUnmanaged > 0 {
			parts = append(parts, plural(s.ServicesUnmanaged, "unmanaged service"))
		}
		if len(parts) > 0 {
			p.Printf("%s works on your machine; everyone else trips over %s.\n", p.Yellow(p.Bold("Verdict:")), joinAnd(parts))
		}
		switch {
		case len(parts) == 0:
			p.Printf("%s nothing undocumented, but this machine misses %s the project asks for (see %s).\n", p.Yellow(p.Bold("Verdict:")), plural(s.MachineProblems(), "thing"), p.Cyan("womm doctor"))
		case s.MachineProblems() > 0:
			p.Printf("%s and your own machine misses %s the project asks for.\n", p.Dim("        "), plural(s.MachineProblems(), "thing"))
		}
	}
	printQuip(p, line, src)
	if s.Risks() > 0 {
		p.Printf("\n%s %s generates a devcontainer that makes it work everywhere.\n", p.Dim("next:"), p.Cyan("womm init"))
	}
}

func renderInit(p *ui.Printer, r *analyze.Report, outs []generate.Outcome, dry, force bool, line, src string) {
	header(p, "init", r)
	p.Println()
	conflicts := 0
	for _, o := range outs {
		var mark, verb string
		switch o.Action {
		case generate.Create:
			mark, verb = p.Green("+"), "create"
		case generate.Update:
			mark, verb = p.Yellow("~"), "update"
		case generate.Unchanged:
			mark, verb = p.Dim("="), "unchanged"
		case generate.Conflict:
			mark, verb = p.Yellow("!"), "exists, differs"
			conflicts++
		}
		if dry && (o.Action == generate.Create || o.Action == generate.Update) {
			verb = "would " + verb
		}
		p.Printf("  %s %-34s %s %s\n", mark, o.Path, ui.Pad(verb, 16), p.Dim(o.Why))
		if o.Diff != "" {
			for _, l := range strings.Split(strings.TrimRight(o.Diff, "\n"), "\n") {
				switch {
				case strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++"):
					l = p.Green(l)
				case strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---"):
					l = p.Red(l)
				case strings.HasPrefix(l, "@@"):
					l = p.Cyan(l)
				default:
					l = p.Dim(l)
				}
				p.Printf("      %s\n", l)
			}
		}
	}
	if conflicts > 0 {
		p.Printf("\n  %s %d existing file(s) left untouched. Review the diff and re-run with %s to overwrite.\n", p.Yellow("!"), conflicts, p.Cyan("--force"))
	}
	if dry {
		p.Printf("\n  %s dry run: nothing was written.\n", p.Dim("·"))
	}
	var svcs []string
	for _, s := range r.Services {
		if s.Kind != "sql" && (s.InCompose || s.Confidence == "high") {
			svcs = append(svcs, fmt.Sprintf("%s:%d", s.Host, s.Port))
		}
	}
	if len(svcs) > 0 {
		p.Printf("\n  Inside the devcontainer, services are at %s (by service name, not localhost).\n", strings.Join(svcs, ", "))
	}
	p.Printf("\n  Open it with VS Code (\"Reopen in Container\"), %s, or %s.\n", p.Cyan("devcontainer up --workspace-folder ."), p.Cyan("womm verify"))
	p.Printf("  Teammates run %s to see what their machine is missing.\n", p.Cyan("womm doctor"))
	p.Printf("\n  Earned it. Add this to your README:\n    %s\n", badge.Markdown(badge.For(badge.Certified), ""))
	printQuip(p, line, src)
}

func renderDoctor(p *ui.Printer, r *analyze.Report, sp *spec.Spec, verbose bool, line, src string) {
	header(p, "doctor", r)
	basis := "requirements detected from project files"
	if sp != nil {
		basis = spec.File + " + project files"
	}
	p.Printf("%s\n", p.Dim("checking this machine against "+basis))

	if len(r.Tools) > 0 {
		p.Section("Toolchain")
		p.Table("  ", toolRows(p, r))
		for _, t := range r.Tools {
			if (t.Status == analyze.Mismatch || t.Status == analyze.Missing || t.Status == analyze.Drift) && t.Fix != "" {
				p.Printf("    %s %-8s %s\n", p.Dim("fix"), t.Tool, p.Cyan(t.Fix))
			}
		}
	}
	var rows, fixes [][]string
	seenFix := map[string]bool{}
	for _, c := range groupCommands(r.VisibleCommands(verbose)) {
		if c.CIOnly && !verbose {
			continue
		}
		if c.Installed && !verbose {
			continue
		}
		mark, have := p.Green("✓"), orWord(c.Found, "installed")
		switch {
		case c.Broken:
			mark, have = p.Red("✗"), p.Red("installed but fails to run")
		case !c.Installed:
			mark, have = p.Red("✗"), p.Red("not installed")
		}
		if !c.Installed && c.Fix != "" && !seenFix[c.Fix] {
			seenFix[c.Fix] = true
			fixes = append(fixes, []string{p.Dim("fix"), c.Key(), p.Cyan(c.Fix)})
		}
		rows = append(rows, []string{mark, c.Bin, have, p.Dim(strings.Join(c.UsedAt, ", "))})
	}
	installed := 0
	for _, c := range r.Commands {
		if c.Installed {
			installed++
		}
	}
	if len(rows) > 0 || installed > 0 {
		p.Section("Tools the project's scripts call")
		p.Table("  ", rows)
		p.Table("    ", fixes)
		if !verbose && installed > 0 {
			p.Printf("  %s %d other tool(s) present %s\n", p.Green("✓"), installed, p.Dim("(-v to list)"))
		}
	}
	if len(r.Services) > 0 {
		p.Section("Services")
		var srows [][]string
		for _, s := range r.Services {
			if s.Kind == "sql" || !(s.InCompose || s.Confidence == "high") {
				continue
			}
			state := p.Dim("not checked")
			if s.Reachable != nil {
				if *s.Reachable {
					state = p.Green(fmt.Sprintf("listening on localhost:%d", s.Port))
				} else {
					state = p.Yellow(fmt.Sprintf("nothing on localhost:%d", s.Port))
				}
			}
			srows = append(srows, []string{s.Name, state})
		}
		p.Table("  ", srows)
		p.Printf("  %s start them with %s (or use the devcontainer)\n", p.Dim("·"), p.Cyan(composeHint(r)))
	}
	var names []string
	if sp != nil {
		names = sp.Env
	}
	if len(names) == 0 && r.Project != nil {
		for n := range r.Project.Env.Documented {
			names = append(names, n)
		}
	}
	if len(names) > 0 {
		p.Section("Environment")
		p.Printf("  make sure your .env defines: %s\n", strings.Join(sortStrings(names), ", "))
		if len(r.Env.DotEnv) == 0 {
			p.Printf("  %s no .env file found in the project root\n", p.Yellow("!"))
		}
		p.Printf("  %s womm checks names only; it never opens .env or reads values\n", p.Dim("·"))
	}
	p.Println()
	if n := r.Summary.MachineProblems(); n > 0 {
		p.Printf("%s %s to fix on this machine.\n", p.Red(p.Bold("Result:")), plural(n, "problem"))
	} else {
		p.Printf("%s this machine has everything the project declares.\n", p.Green(p.Bold("Result:")))
	}
	printQuip(p, line, src)
}

func composeHint(r *analyze.Report) string {
	if r.Project != nil && r.Project.ExistingCompose != "" {
		return "docker compose -f " + r.Project.ExistingCompose + " up -d"
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".devcontainer", "docker-compose.yml")); err == nil {
		return "docker compose -f .devcontainer/docker-compose.yml up -d"
	}
	return "womm init, then docker compose -f .devcontainer/docker-compose.yml up -d"
}

func renderVerify(p *ui.Printer, res verify.Result, line, src string) {
	p.Println()
	switch res.Status {
	case verify.Passed:
		p.Printf("%s %s\n", p.Green(p.Bold("PASS")), res.Describe())
		p.Printf("  %s\n", badge.Markdown(badge.For(badge.Certified), ""))
	case verify.Failed:
		p.Printf("%s %s\n", p.Red(p.Bold("FAIL")), res.Describe())
	default:
		p.Printf("%s %s\n", p.Yellow(p.Bold("SKIP")), res.Describe())
	}
	if res.Status != verify.Skipped && res.Reason != "" && res.Status == verify.Passed {
		p.Printf("  %s %s\n", p.Dim("note:"), p.Dim(res.Reason))
	}
	printQuip(p, line, src)
}

// groupCommands merges executables of one tool into a single row:
// "psql (+createdb, dropdb)", with the tool's main executable first.
func groupCommands(cs []analyze.CommandCheck) []analyze.CommandCheck {
	var order []string
	groups := map[string][]analyze.CommandCheck{}
	for _, c := range cs {
		if _, ok := groups[c.Key()]; !ok {
			order = append(order, c.Key())
		}
		groups[c.Key()] = append(groups[c.Key()], c)
	}
	var out []analyze.CommandCheck
	for _, k := range order {
		g := groups[k]
		if t := catalog.Get(k); t != nil {
			for i, c := range g {
				if c.Bin == t.Primary() && i > 0 {
					g[0], g[i] = g[i], g[0]
				}
			}
		}
		head := g[0]
		if len(g) > 1 {
			var rest []string
			for _, c := range g[1:] {
				rest = append(rest, c.Bin)
				if len(head.UsedAt) < 2 && len(c.UsedAt) > 0 {
					head.UsedAt = append(head.UsedAt, c.UsedAt[0])
				}
			}
			head.Bin += " (+" + strings.Join(rest, ", ") + ")"
		}
		out = append(out, head)
	}
	return out
}

func printQuip(p *ui.Printer, line, src string) {
	if line == "" {
		return
	}
	attrib := ""
	if src != "" && src != "built-in" {
		attrib = " " + p.Dim("("+src+")")
	}
	p.Printf("\n%s%s\n", p.Magenta(line), attrib)
}

func joinAnd(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

func plural(n int, s string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", s)
	}
	return fmt.Sprintf("%d %ss", n, s)
}

func orDash(s string) string { return orWord(s, "—") }

func orWord(s, w string) string {
	if s == "" {
		return w
	}
	return s
}

func sortStrings(xs []string) []string {
	out := append([]string{}, xs...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
