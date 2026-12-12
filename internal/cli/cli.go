// Package cli wires womm's commands together. Run is the whole program, so
// end-to-end tests can drive it in-process with fake probes and runners.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/RehmanaliMomin/womm/internal/analyze"
	"github.com/RehmanaliMomin/womm/internal/badge"
	"github.com/RehmanaliMomin/womm/internal/config"
	"github.com/RehmanaliMomin/womm/internal/detect"
	"github.com/RehmanaliMomin/womm/internal/generate"
	"github.com/RehmanaliMomin/womm/internal/probe"
	"github.com/RehmanaliMomin/womm/internal/quip"
	"github.com/RehmanaliMomin/womm/internal/spec"
	"github.com/RehmanaliMomin/womm/internal/ui"
	"github.com/RehmanaliMomin/womm/internal/verify"
)

// Version is set at build time.
var Version = "dev"

// Env carries the process environment so tests can substitute fakes.
type Env struct {
	Stdout, Stderr io.Writer
	// Prober builds the machine prober for a project dir (default: real machine).
	Prober func(dir string) probe.Prober
	// Runner runs docker/devcontainer for verify (default: real processes).
	Runner verify.Runner
	GOOS   string
}

// Exit codes.
const (
	ExitOK       = 0
	ExitProblems = 1 // doctor found problems / verify failed / scan --strict found risks
	ExitUsage    = 2
)

type common struct {
	json, noColor, noAI, quiet, verbose bool
}

func (c *common) register(fs *flag.FlagSet) {
	fs.BoolVar(&c.json, "json", false, "machine-readable JSON output")
	fs.BoolVar(&c.noColor, "no-color", false, "disable colors")
	fs.BoolVar(&c.noAI, "no-ai", false, "never call a model for the witty line (built-in lines only)")
	fs.BoolVar(&c.quiet, "q", false, "no witty commentary")
	fs.BoolVar(&c.verbose, "v", false, "show everything, including declared tools and low-confidence findings")
}

const usage = `womm - Works On My Machine

Turn "it works on my machine" into "it works on every machine".

Usage:
  womm [scan] [dir]      what this project needs, what's undocumented, what your machine has
  womm init [dir]        generate .devcontainer/, compose services, .env.example names, womm.json
  womm doctor [dir]      check this machine against the project (run it on a teammate's laptop)
  womm verify [dir]      build the devcontainer and run the tests inside (needs Docker)
  womm badge             print the "Certified Works On My Machine" README badge
  womm version

Common flags: --json  --no-color  --no-ai  -q (quiet)  -v (verbose)
Run "womm <command> -h" for command flags.

womm never reads .env files or environment values, and runs 100% locally
unless you explicitly configure a cloud model for the jokes.
`

// Run executes womm with args (without the program name) and returns the exit code.
func Run(ctx context.Context, args []string, env Env) int {
	if env.Stdout == nil {
		env.Stdout = os.Stdout
	}
	if env.Stderr == nil {
		env.Stderr = os.Stderr
	}
	if env.Prober == nil {
		env.Prober = func(dir string) probe.Prober { return probe.NewMachine(dir) }
	}
	if env.GOOS == "" {
		env.GOOS = runtime.GOOS
	}
	cmd := "scan"
	if len(args) > 0 {
		switch args[0] {
		case "scan", "init", "generate", "doctor", "verify", "badge", "version", "help":
			cmd, args = args[0], args[1:]
		case "-h", "--help", "-help":
			fmt.Fprint(env.Stdout, usage)
			return ExitOK
		case "--version", "-version":
			cmd, args = "version", args[1:]
		}
	}
	var err error
	code := ExitOK
	switch cmd {
	case "scan":
		code, err = runScan(ctx, args, env)
	case "init", "generate":
		code, err = runInit(ctx, args, env)
	case "doctor":
		code, err = runDoctor(ctx, args, env)
	case "verify":
		code, err = runVerify(ctx, args, env)
	case "badge":
		code, err = runBadge(args, env)
	case "version":
		fmt.Fprintf(env.Stdout, "womm %s\n", Version)
	case "help":
		fmt.Fprint(env.Stdout, usage)
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		fmt.Fprintln(env.Stderr, "womm:", err)
		if code == ExitOK {
			code = ExitUsage
		}
	}
	return code
}

// parse parses flags interspersed with one optional positional directory.
func parse(fs *flag.FlagSet, args []string) (string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return "", err
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(pos) > 1 {
		return "", fmt.Errorf("expected at most one directory, got %s", strings.Join(pos, " "))
	}
	if len(pos) == 0 {
		return ".", nil
	}
	return pos[0], nil
}

func newFlags(name string, env Env) *flag.FlagSet {
	fs := flag.NewFlagSet("womm "+name, flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	return fs
}

func analyzeDir(ctx context.Context, dir string, env Env, checkServices bool) (*analyze.Report, *spec.Spec, error) {
	p, err := detect.Detect(dir)
	if err != nil {
		return nil, nil, err
	}
	sp, err := spec.Load(p.Root)
	if err != nil {
		return nil, nil, fmt.Errorf("reading %s: %w", spec.File, err)
	}
	r := analyze.Analyze(ctx, p, env.Prober(p.Root), sp, analyze.Options{GOOS: env.GOOS, CheckServices: checkServices})
	return r, sp, nil
}

func quipFor(ctx context.Context, c common, s quip.Situation, f quip.Facts) (string, string) {
	if c.quiet {
		return "", ""
	}
	cfg, err := config.Load()
	if err != nil || c.noAI {
		cfg.AI.Provider = config.ProviderOff
	}
	return quip.Line(ctx, cfg.AI, s, f)
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// ---- scan -------------------------------------------------------------------

func runScan(ctx context.Context, args []string, env Env) (int, error) {
	fs := newFlags("scan", env)
	var c common
	c.register(fs)
	strict := fs.Bool("strict", false, "exit 1 if any works-on-my-machine risk is found (for CI)")
	dir, err := parse(fs, args)
	if err != nil {
		return ExitUsage, err
	}
	r, _, err := analyzeDir(ctx, dir, env, false)
	if err != nil {
		return ExitUsage, err
	}
	sit := quip.ScanClean
	if r.Summary.Risks() > 0 {
		sit = quip.ScanRisks
	}
	line, src := quipFor(ctx, c, sit, quip.Facts{Count: r.Summary.Risks(), Tools: r.ToolNames(), Seed: r.Name})
	if c.json {
		if err := writeJSON(env.Stdout, struct {
			*analyze.Report
			Quip string `json:"quip,omitempty"`
		}{r, line}); err != nil {
			return ExitUsage, err
		}
	} else {
		renderScan(ui.New(env.Stdout, c.noColor), r, c.verbose, line, src)
	}
	if *strict && r.Summary.Risks() > 0 {
		return ExitProblems, nil
	}
	return ExitOK, nil
}

// ---- init -------------------------------------------------------------------

func runInit(ctx context.Context, args []string, env Env) (int, error) {
	fs := newFlags("init", env)
	var c common
	c.register(fs)
	force := fs.Bool("force", false, "overwrite existing files (a diff is shown first)")
	dry := fs.Bool("dry-run", false, "show what would be written without writing")
	withMise := fs.Bool("mise", false, "also write mise.toml")
	withNix := fs.Bool("nix", false, "also write flake.nix (experimental)")
	noCompose := fs.Bool("no-compose", false, "do not generate a compose file for services")
	dir, err := parse(fs, args)
	if err != nil {
		return ExitUsage, err
	}
	r, _, err := analyzeDir(ctx, dir, env, false)
	if err != nil {
		return ExitUsage, err
	}
	files := generate.Plan(r, generate.Options{Mise: *withMise, Nix: *withNix, NoCompose: *noCompose, Version: Version})
	outcomes, err := generate.Apply(r.Root, files, *force, *dry)
	if err != nil {
		return ExitUsage, err
	}
	line, src := quipFor(ctx, c, quip.InitDone, quip.Facts{Tools: r.ToolNames(), Seed: r.Name})
	if c.json {
		return ExitOK, writeJSON(env.Stdout, struct {
			Files  []generate.Outcome `json:"files"`
			DryRun bool               `json:"dryRun"`
			Badge  string             `json:"badge"`
			Quip   string             `json:"quip,omitempty"`
		}{outcomes, *dry, badge.Markdown(badge.For(badge.Certified), ""), line})
	}
	renderInit(ui.New(env.Stdout, c.noColor), r, outcomes, *dry, *force, line, src)
	return ExitOK, nil
}

// ---- doctor -----------------------------------------------------------------

func runDoctor(ctx context.Context, args []string, env Env) (int, error) {
	fs := newFlags("doctor", env)
	var c common
	c.register(fs)
	noServices := fs.Bool("no-services", false, "do not check whether service ports are reachable")
	dir, err := parse(fs, args)
	if err != nil {
		return ExitUsage, err
	}
	r, sp, err := analyzeDir(ctx, dir, env, !*noServices)
	if err != nil {
		return ExitUsage, err
	}
	problems := r.Summary.MachineProblems()
	sit := quip.DoctorPass
	if problems > 0 {
		sit = quip.DoctorFail
	}
	line, src := quipFor(ctx, c, sit, quip.Facts{Count: problems, Tools: r.ToolNames(), Seed: r.Name})
	if c.json {
		if err := writeJSON(env.Stdout, struct {
			*analyze.Report
			Problems int    `json:"problems"`
			Quip     string `json:"quip,omitempty"`
		}{r, problems, line}); err != nil {
			return ExitUsage, err
		}
	} else {
		renderDoctor(ui.New(env.Stdout, c.noColor), r, sp, c.verbose, line, src)
	}
	if problems > 0 {
		return ExitProblems, nil
	}
	return ExitOK, nil
}

// ---- verify -----------------------------------------------------------------

func runVerify(ctx context.Context, args []string, env Env) (int, error) {
	fs := newFlags("verify", env)
	var c common
	c.register(fs)
	cmdOverride := fs.String("cmd", "", "command to run inside the container (default: detected setup + test)")
	keep := fs.Bool("keep", false, "keep the container after verifying")
	strictSkip := fs.Bool("require-docker", false, "treat a missing Docker as failure instead of a skip")
	dir, err := parse(fs, args)
	if err != nil {
		return ExitUsage, err
	}
	r, _, err := analyzeDir(ctx, dir, env, false)
	if err != nil {
		return ExitUsage, err
	}
	p := ui.New(env.Stdout, c.noColor)
	live := io.Discard
	if !c.json {
		live = &prefixWriter{w: env.Stdout, prefix: p.Dim("  │ ")}
		p.Printf("%s %s\n", p.Bold("womm verify"), p.Dim(r.Root))
		if cmd := verify.Command(r, *cmdOverride); cmd != "" {
			p.Printf("  running: %s\n", p.Cyan(cmd))
		}
	}
	res := verify.Run(ctx, r, verify.Options{Cmd: *cmdOverride, Keep: *keep, Runner: env.Runner, Out: live})
	sit := map[verify.Status]quip.Situation{verify.Passed: quip.VerifyPass, verify.Failed: quip.VerifyFail, verify.Skipped: quip.VerifySkipped}[res.Status]
	line, src := quipFor(ctx, c, sit, quip.Facts{Tools: r.ToolNames(), Seed: r.Name})
	if c.json {
		if err := writeJSON(env.Stdout, struct {
			verify.Result
			Quip string `json:"quip,omitempty"`
		}{res, line}); err != nil {
			return ExitUsage, err
		}
	} else {
		renderVerify(p, res, line, src)
	}
	switch {
	case res.Status == verify.Failed:
		return ExitProblems, nil
	case res.Status == verify.Skipped && *strictSkip:
		return ExitProblems, nil
	}
	return ExitOK, nil
}

// ---- badge ------------------------------------------------------------------

func runBadge(args []string, env Env) (int, error) {
	fs := newFlags("badge", env)
	style := fs.String("style", "certified", "certified | classic")
	svgOut := fs.String("svg", "", "write a self-contained SVG to this path instead of using shields.io")
	if _, err := parse(fs, args); err != nil {
		return ExitUsage, err
	}
	b := badge.For(badge.Style(*style))
	if *svgOut != "" {
		if err := os.MkdirAll(filepath.Dir(*svgOut), 0o755); err != nil {
			return ExitUsage, err
		}
		if err := os.WriteFile(*svgOut, []byte(badge.SVG(b)), 0o644); err != nil {
			return ExitUsage, err
		}
		fmt.Fprintf(env.Stderr, "wrote %s\n", *svgOut)
		fmt.Fprintln(env.Stdout, badge.Markdown(b, filepath.ToSlash(*svgOut)))
		return ExitOK, nil
	}
	fmt.Fprintln(env.Stdout, badge.Markdown(b, ""))
	return ExitOK, nil
}

// prefixWriter prefixes each line of live command output.
type prefixWriter struct {
	w       io.Writer
	prefix  string
	midLine bool
}

func (p *prefixWriter) Write(b []byte) (int, error) {
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if line == "" {
			continue
		}
		if !p.midLine {
			if _, err := io.WriteString(p.w, p.prefix); err != nil {
				return 0, err
			}
		}
		if _, err := io.WriteString(p.w, line); err != nil {
			return 0, err
		}
		p.midLine = !strings.HasSuffix(line, "\n")
	}
	return len(b), nil
}
