// Package spec defines womm.json, the machine-readable environment spec
// that `womm init` writes and `womm doctor` checks teammates against.
// It deliberately contains no timestamps or machine paths so it diffs well.
package spec

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// File is the spec's file name at the project root.
const File = "womm.json"

// Spec is the environment contract for a project.
type Spec struct {
	Version   int       `json:"version"`
	Generator string    `json:"generator,omitempty"`
	Tools     []Tool    `json:"tools"`
	Services  []Service `json:"services,omitempty"`
	Env       []string  `json:"env,omitempty"`
	Setup     string    `json:"setup,omitempty"`
	Test      string    `json:"test,omitempty"`
}

// Tool is one required tool.
type Tool struct {
	Name string `json:"name"`
	// Version is a constraint ("18", ">=1.22", "^3.11"). Empty means any.
	Version string `json:"version,omitempty"`
	// Bins lists executables for tools womm does not know by name.
	Bins []string `json:"bins,omitempty"`
	// Source says where the requirement came from.
	Source string `json:"source,omitempty"`
	// Observed is the version found on the machine that generated the spec
	// for tools whose version nobody declared. Informational only.
	Observed string `json:"observed,omitempty"`
}

// Service is a backing service.
type Service struct {
	Kind  string `json:"kind"`
	Image string `json:"image,omitempty"`
	Port  int    `json:"port,omitempty"`
}

// Load reads womm.json from dir. It returns (nil, nil) when absent.
func Load(dir string) (*Spec, error) {
	b, err := os.ReadFile(filepath.Join(dir, File))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s Spec
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Marshal renders the spec as stable, indented JSON.
func (s *Spec) Marshal() []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(s)
	return buf.Bytes()
}
