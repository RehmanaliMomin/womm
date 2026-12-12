package generate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Action is what happened (or would happen) to a file.
type Action string

// File actions.
const (
	Create    Action = "create"
	Unchanged Action = "unchanged"
	Update    Action = "update"  // existing file overwritten (only with --force)
	Conflict  Action = "skipped" // existing file differs and --force was not given
)

// Outcome reports one file.
type Outcome struct {
	Path   string `json:"path"`
	Action Action `json:"action"`
	Diff   string `json:"diff,omitempty"`
	Why    string `json:"why,omitempty"`
}

// Apply writes files under root. Existing files are never overwritten
// unless force is set; a diff is always computed so the caller can show it.
func Apply(root string, files []File, force, dryRun bool) ([]Outcome, error) {
	var out []Outcome
	for _, f := range files {
		if strings.Contains(f.Path, "..") || filepath.IsAbs(f.Path) {
			return out, errors.New("refusing to write outside the project: " + f.Path)
		}
		abs := filepath.Join(root, filepath.FromSlash(f.Path))
		o := Outcome{Path: f.Path, Why: f.Why}
		old, err := os.ReadFile(abs)
		switch {
		case errors.Is(err, os.ErrNotExist):
			o.Action = Create
		case err != nil:
			return out, err
		case string(old) == f.Content:
			o.Action = Unchanged
		default:
			o.Diff = UnifiedDiff(f.Path, string(old), f.Content)
			o.Action = Conflict
			if force {
				o.Action = Update
			}
		}
		if !dryRun && (o.Action == Create || o.Action == Update) {
			if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
				return out, err
			}
			if err := os.WriteFile(abs, []byte(f.Content), 0o644); err != nil {
				return out, err
			}
		}
		out = append(out, o)
	}
	return out, nil
}
