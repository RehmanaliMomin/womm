// Package probe inspects the current machine: which tools are on PATH and
// what versions they report. It only ever executes tools from womm's
// catalog with their known version flag; anything else is looked up on
// PATH without being run.
package probe

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/RehmanaliMomin/womm/internal/catalog"
	"github.com/RehmanaliMomin/womm/internal/version"
)

// Result describes one tool on this machine.
type Result struct {
	Name      string `json:"name"`
	Bin       string `json:"bin,omitempty"`
	Path      string `json:"path,omitempty"`
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	// Broken is set when the executable exists but failed to report a
	// version (e.g. macOS's /usr/bin/java stub without a JDK).
	Broken bool `json:"broken,omitempty"`
}

// Parsed returns the parsed version, if any.
func (r Result) Parsed() (version.Version, bool) {
	if r.Version == "" {
		return version.Version{}, false
	}
	return version.Parse(r.Version)
}

// Prober answers questions about the machine. Tests substitute a fake.
type Prober interface {
	Tool(ctx context.Context, name string) Result
	Bin(ctx context.Context, bin string) Result
}

// Machine probes the real machine.
type Machine struct {
	// Dir is the project directory; version managers (mise/asdf shims)
	// resolve per-directory, so most probes run there.
	Dir     string
	Timeout time.Duration

	mu    sync.Mutex
	cache map[string]Result
}

// NewMachine returns a prober for the current machine.
func NewMachine(dir string) *Machine {
	return &Machine{Dir: dir, Timeout: 4 * time.Second, cache: map[string]Result{}}
}

// Tool probes a catalog tool (or an unknown name as a bare executable).
func (m *Machine) Tool(ctx context.Context, name string) Result {
	t := catalog.Get(name)
	if t == nil {
		return m.Bin(ctx, name)
	}
	return m.probeTool(ctx, t, "")
}

// Bin probes a single executable.
func (m *Machine) Bin(ctx context.Context, bin string) Result {
	if t := catalog.ByBin(bin); t != nil {
		r := m.probeTool(ctx, t, bin)
		r.Name = bin
		return r
	}
	r := Result{Name: bin, Bin: bin}
	if p, err := exec.LookPath(bin); err == nil {
		r.Path, r.Installed = p, true
	}
	return r
}

func (m *Machine) probeTool(ctx context.Context, t *catalog.Tool, only string) Result {
	key := t.Name + "|" + only
	m.mu.Lock()
	if r, ok := m.cache[key]; ok {
		m.mu.Unlock()
		return r
	}
	m.mu.Unlock()

	r := Result{Name: t.Name}
	bins := t.Bins
	if only != "" {
		bins = []string{only}
	}
	for _, b := range bins {
		if p, err := exec.LookPath(b); err == nil {
			r.Bin, r.Path, r.Installed = b, p, true
			break
		}
	}
	if r.Installed && t.VersionArgs != nil {
		args := t.VersionArgs
		bin := r.Bin
		// rust: the version that matters is rustc's even if cargo was found
		if t.Name == "rust" && bin != "rustc" {
			if _, err := exec.LookPath("rustc"); err == nil {
				bin = "rustc"
			}
		}
		if bin == "pip" || bin == "pip3" {
			bin = "python3"
		}
		out, err := m.run(ctx, t, bin, args)
		if err != nil {
			// a non-zero exit from a version flag means the tool is broken
			// (missing shared libraries, macOS stubs, bad shims)
			r.Broken = true
		} else {
			r.Version = extractVersion(t.Name, out)
		}
	}
	m.mu.Lock()
	m.cache[key] = r
	m.mu.Unlock()
	return r
}

func (m *Machine) run(ctx context.Context, t *catalog.Tool, bin string, args []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, m.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = m.Dir
	if t.NeutralDir || m.Dir == "" {
		cmd.Dir = os.TempDir()
	}
	cmd.Env = append(os.Environ(),
		"GOTOOLCHAIN=local",                 // never download a Go toolchain to answer `go version`
		"COREPACK_ENABLE_DOWNLOAD_PROMPT=0", // never prompt
		"COREPACK_ENABLE_AUTO_PIN=0",
		"NO_COLOR=1",
		"HOMEBREW_NO_AUTO_UPDATE=1",
	)
	cmd.Stdin = nil
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := buf.String()
	if len(out) > 8192 {
		out = out[:8192]
	}
	return out, err
}

var (
	javaVersionRe = regexp.MustCompile(`version "([0-9][^"]*)"`)
	javaAltRe     = regexp.MustCompile(`(?m)^(?:openjdk|java)\s+([0-9][0-9.]*)`)
	goVersionRe   = regexp.MustCompile(`go([0-9]+\.[0-9]+(?:\.[0-9]+)?)`)
	gradleRe      = regexp.MustCompile(`Gradle ([0-9][0-9.]*)`)
	mavenRe       = regexp.MustCompile(`Apache Maven ([0-9][0-9.]*)`)
	dotted        = regexp.MustCompile(`[0-9]+\.[0-9]+(?:\.[0-9]+)?(?:[-+][0-9A-Za-z.]+)?`)
)

// extractVersion pulls the tool's own version out of --version noise.
func extractVersion(tool, out string) string {
	switch tool {
	case "java", "kotlin":
		if m := javaVersionRe.FindStringSubmatch(out); m != nil {
			v := m[1]
			if strings.HasPrefix(v, "1.") { // 1.8.0_292 -> 8
				return strings.SplitN(strings.TrimPrefix(v, "1."), ".", 2)[0]
			}
			return strings.SplitN(v, "_", 2)[0]
		}
		if m := javaAltRe.FindStringSubmatch(out); m != nil {
			return m[1]
		}
	case "go":
		if m := goVersionRe.FindStringSubmatch(out); m != nil {
			return m[1]
		}
	case "gradle":
		if m := gradleRe.FindStringSubmatch(out); m != nil {
			return m[1]
		}
	case "maven":
		if m := mavenRe.FindStringSubmatch(out); m != nil {
			return m[1]
		}
	}
	// first dotted version on the first lines that mention one
	for _, line := range strings.Split(out, "\n") {
		if m := dotted.FindString(line); m != "" {
			return m
		}
	}
	return ""
}

// ProbeAll probes many tools concurrently.
func ProbeAll(ctx context.Context, p Prober, names []string, bins []string) (map[string]Result, map[string]Result) {
	tools := make(map[string]Result, len(names))
	binRes := make(map[string]Result, len(bins))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, n := range names {
		wg.Add(1)
		go func(n string) {
			defer wg.Done()
			sem <- struct{}{}
			r := p.Tool(ctx, n)
			<-sem
			mu.Lock()
			tools[n] = r
			mu.Unlock()
		}(n)
	}
	for _, b := range bins {
		wg.Add(1)
		go func(b string) {
			defer wg.Done()
			sem <- struct{}{}
			r := p.Bin(ctx, b)
			<-sem
			mu.Lock()
			binRes[b] = r
			mu.Unlock()
		}(b)
	}
	wg.Wait()
	return tools, binRes
}

// Fake is a Prober backed by a fixed table, for tests and --machine-file.
type Fake map[string]Result

// Tool implements Prober.
func (f Fake) Tool(_ context.Context, name string) Result {
	if r, ok := f[name]; ok {
		r.Name = name
		return r
	}
	if t := catalog.Get(name); t != nil {
		for _, b := range t.Bins {
			if r, ok := f[b]; ok {
				r.Name = name
				return r
			}
		}
	}
	return Result{Name: name}
}

// Bin implements Prober.
func (f Fake) Bin(_ context.Context, bin string) Result {
	if r, ok := f[bin]; ok {
		r.Name = bin
		return r
	}
	if t := catalog.ByBin(bin); t != nil {
		if r, ok := f[t.Name]; ok {
			r.Name = bin
			return r
		}
	}
	return Result{Name: bin}
}
