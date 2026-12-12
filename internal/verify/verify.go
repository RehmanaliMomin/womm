// Package verify proves the generated environment works: it builds the
// devcontainer (or, without the devcontainer CLI, a single-runtime Docker
// image) and runs the project's detected setup and test commands inside.
// If Docker is unavailable, verification is skipped, not failed.
package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/RehmanaliMomin/womm/internal/analyze"
	"github.com/RehmanaliMomin/womm/internal/version"
)

// Status of a verification.
type Status string

// Verification outcomes.
const (
	Passed  Status = "passed"
	Failed  Status = "failed"
	Skipped Status = "skipped"
)

// Result describes what happened.
type Result struct {
	Status  Status   `json:"status"`
	Reason  string   `json:"reason,omitempty"`
	Method  string   `json:"method,omitempty"`
	Command string   `json:"command,omitempty"`
	Image   string   `json:"image,omitempty"`
	Tail    []string `json:"tail,omitempty"`
	Elapsed string   `json:"elapsed,omitempty"`
}

// Runner executes commands; tests substitute a fake.
type Runner interface {
	Run(ctx context.Context, dir string, out io.Writer, name string, args ...string) error
	LookPath(name string) bool
}

// ExecRunner runs real processes.
type ExecRunner struct{}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, dir string, out io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

// LookPath implements Runner.
func (ExecRunner) LookPath(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// Options configure a run.
type Options struct {
	Cmd     string // override the detected command
	Keep    bool   // keep the container afterwards
	Runner  Runner
	Out     io.Writer // live output (may be io.Discard)
	Timeout time.Duration
}

// Command returns the setup+test command womm would run.
func Command(r *analyze.Report, override string) string {
	if override != "" {
		return override
	}
	if len(r.Test) == 0 {
		return ""
	}
	parts := append([]string{}, r.Setup...)
	parts = append(parts, r.Test[0])
	return strings.Join(parts, " && ")
}

// Run verifies the project at r.Root.
func Run(ctx context.Context, r *analyze.Report, opt Options) Result {
	if opt.Runner == nil {
		opt.Runner = ExecRunner{}
	}
	if opt.Out == nil {
		opt.Out = io.Discard
	}
	if opt.Timeout == 0 {
		opt.Timeout = 30 * time.Minute
	}
	start := time.Now()
	res := run(ctx, r, opt)
	res.Elapsed = time.Since(start).Round(time.Second).String()
	return res
}

func run(ctx context.Context, r *analyze.Report, opt Options) Result {
	if !opt.Runner.LookPath("docker") {
		return Result{Status: Skipped, Reason: "docker is not installed"}
	}
	ictx, cancel := context.WithTimeout(ctx, 15*time.Second)
	err := opt.Runner.Run(ictx, r.Root, io.Discard, "docker", "info", "--format", "{{.ServerVersion}}")
	cancel()
	if err != nil {
		return Result{Status: Skipped, Reason: "docker daemon is not reachable (`docker info` failed)"}
	}
	cmd := Command(r, opt.Cmd)
	if cmd == "" {
		return Result{Status: Skipped, Reason: "no test command detected; pass --cmd \"...\""}
	}
	ctx, cancel = context.WithTimeout(ctx, opt.Timeout)
	defer cancel()

	tail := &tailWriter{max: 40}
	out := io.MultiWriter(opt.Out, tail)

	dcPath := filepath.Join(r.Root, ".devcontainer", "devcontainer.json")
	_, statErr := os.Stat(dcPath)
	if statErr == nil && opt.Runner.LookPath("devcontainer") {
		res := Result{Method: "devcontainer CLI", Command: cmd}
		var upOut bytes.Buffer
		if err := opt.Runner.Run(ctx, r.Root, io.MultiWriter(out, &upOut), "devcontainer", "up", "--workspace-folder", r.Root); err != nil {
			res.Status, res.Reason, res.Tail = Failed, "devcontainer build failed: "+err.Error(), tail.lines()
			return res
		}
		containerID := parseContainerID(upOut.String())
		err := opt.Runner.Run(ctx, r.Root, out, "devcontainer", "exec", "--workspace-folder", r.Root, "bash", "-lc", cmd)
		if !opt.Keep && containerID != "" {
			_ = opt.Runner.Run(context.Background(), r.Root, io.Discard, "docker", "rm", "-f", containerID)
		}
		res.Tail = tail.lines()
		if err != nil {
			res.Status, res.Reason = Failed, "command failed inside the devcontainer: "+err.Error()
			return res
		}
		res.Status = Passed
		return res
	}

	image := fallbackImage(r)
	res := Result{Method: "docker run (single-runtime image)", Command: cmd, Image: image}
	if statErr == nil {
		res.Reason = "devcontainer CLI not found (npm i -g @devcontainers/cli for a full check); used a plain runtime image"
	} else {
		res.Reason = "no .devcontainer yet (run `womm init`); used a plain runtime image"
	}
	// The project is mounted read-only and copied inside, so installs and
	// build output never touch your working tree.
	script := "set -e; mkdir -p /work && cp -a /src/. /work/ && cd /work && " + cmd
	args := []string{"run", "--rm", "-v", r.Root + ":/src:ro", "-w", "/work", image, "sh", "-c", script}
	err = opt.Runner.Run(ctx, r.Root, out, "docker", args...)
	res.Tail = tail.lines()
	if err != nil {
		res.Status = Failed
		res.Reason = strings.TrimSpace(res.Reason + "; command failed: " + err.Error())
		return res
	}
	res.Status = Passed
	return res
}

func parseContainerID(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var v struct {
			ContainerID string `json:"containerId"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(lines[i])), &v) == nil && v.ContainerID != "" {
			return v.ContainerID
		}
	}
	return ""
}

// fallbackImage picks an official image for the project's main runtime.
func fallbackImage(r *analyze.Report) string {
	pick := func(tool string) string {
		for _, t := range r.Tools {
			if t.Tool == tool {
				v := t.Suggested
				if pv, ok := version.Parse(v); ok {
					return pv.Short()
				}
				return v
			}
		}
		return ""
	}
	tag := func(v, def string) string {
		if v == "" {
			return def
		}
		return v
	}
	for _, s := range r.Stacks {
		switch s {
		case "node":
			return "node:" + tag(majorOf(pick("node")), "lts")
		case "go":
			return "golang:" + tag(pick("go"), "latest")
		case "python":
			return "python:" + tag(pick("python"), "3")
		case "ruby":
			return "ruby:" + tag(pick("ruby"), "latest")
		case "rust":
			return "rust:" + tag(pick("rust"), "latest")
		case "java":
			return "eclipse-temurin:" + tag(majorOf(pick("java")), "21") + "-jdk"
		case "php":
			return "php:" + tag(pick("php"), "8") + "-cli"
		case "deno":
			return "denoland/deno:latest"
		case "dotnet":
			return "mcr.microsoft.com/dotnet/sdk:" + tag(pick("dotnet"), "8.0")
		case "elixir":
			return "elixir:" + tag(pick("elixir"), "latest")
		}
	}
	return "mcr.microsoft.com/devcontainers/base:ubuntu"
}

func majorOf(v string) string {
	return strings.SplitN(v, ".", 2)[0]
}

// tailWriter keeps the last max lines written to it.
type tailWriter struct {
	max  int
	buf  []string
	part string
}

func (t *tailWriter) Write(p []byte) (int, error) {
	s := t.part + string(p)
	parts := strings.Split(s, "\n")
	t.part = parts[len(parts)-1]
	for _, l := range parts[:len(parts)-1] {
		t.buf = append(t.buf, l)
		if len(t.buf) > t.max {
			t.buf = t.buf[1:]
		}
	}
	return len(p), nil
}

func (t *tailWriter) lines() []string {
	out := append([]string{}, t.buf...)
	if t.part != "" {
		out = append(out, t.part)
	}
	return out
}

// Describe renders a one-line description of a result.
func (r Result) Describe() string {
	switch r.Status {
	case Passed:
		return fmt.Sprintf("passed via %s in %s", r.Method, r.Elapsed)
	case Failed:
		return "failed: " + r.Reason
	}
	return "skipped: " + r.Reason
}
