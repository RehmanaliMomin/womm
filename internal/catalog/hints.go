package catalog

import (
	"fmt"
	"strings"
)

// versionedBrew lists formulae that have @major (or @major.minor) variants.
var versionedBrew = map[string]int{"node": 1, "python": 2, "openjdk": 1, "go": 2, "ruby": 2, "php": 2, "postgresql": 1, "mysql-client": 2, "dotnet": 0}

// kegOnly formulae are not linked onto PATH by default.
var kegOnly = map[string]bool{"libpq": true, "mysql-client": true, "openjdk": false}

// InstallHint suggests how to install a tool (optionally at a version) on
// the given OS ("darwin", "linux", ...). It prefers mise for runtimes when
// a version is requested, because that is the one-liner that works on
// both platforms.
func InstallHint(name, ver, goos string) string {
	t := Get(name)
	if t == nil {
		if bt := ByBin(name); bt != nil {
			t = bt
		}
	}
	if t == nil {
		return ""
	}
	var opts []string
	if ver != "" && t.Mise != "" && (t.Kind == Runtime || t.Kind == PackageManager) {
		opts = append(opts, fmt.Sprintf("mise use %s@%s", t.Mise, ver))
	}
	switch {
	case t.NPM != "" && t.Brew == "":
		opts = append(opts, "npm install -g "+t.NPM)
	case t.Pip != "" && t.Brew == "":
		opts = append(opts, "pipx install "+t.Pip)
	case t.Gem != "" && t.Brew == "":
		opts = append(opts, "gem install "+t.Gem)
	case t.Cargo != "":
		opts = append(opts, "cargo install --locked "+t.Cargo)
	case t.GoPkg != "" && t.Brew == "":
		opts = append(opts, "go install "+t.GoPkg+"@latest")
	}
	if goos == "darwin" && t.Brew != "" {
		formula := t.Brew
		if parts, ok := versionedBrew[formula]; ok && ver != "" && parts > 0 {
			v := strings.TrimLeft(ver, "^~>=v ")
			seg := strings.Split(v, ".")
			if len(seg) >= parts && seg[0] != "" {
				formula += "@" + strings.Join(seg[:parts], ".")
			}
		}
		hint := "brew install " + formula
		if kegOnly[formula] {
			hint += " && brew link --force " + formula
		}
		if formula == "coreutils" {
			hint += " (installs it as g" + t.Primary() + ")"
		}
		opts = append(opts, hint)
	} else if goos == "linux" && t.Apt != "" {
		opts = append(opts, "sudo apt-get install -y "+t.Apt)
	} else if t.Brew != "" && goos != "linux" {
		opts = append(opts, "brew install "+t.Brew)
	}
	if t.Script != "" && len(opts) == 0 {
		opts = append(opts, t.Script)
	}
	if t.ProvidedBy != "" && len(opts) == 0 {
		opts = append(opts, "comes with "+t.ProvidedBy)
	}
	if len(opts) > 2 {
		opts = opts[:2]
	}
	return strings.Join(opts, "  or  ")
}
