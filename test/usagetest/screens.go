package usagetest

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// Record is a walk of the menu as data: every path with its steps and how it ends, so the screens beside it read as
// the tree they form.
type Record struct {
	Paths []RecordedPath `json:"paths"`
}

// RecordedPath is one way through the menu: the step for each answer, and where the path ends.
type RecordedPath struct {
	Steps []Step `json:"steps"`
	End   string `json:"end"`
}

// Step is one answer of a path: the question it answers, the answer as the trail shows it, and the screen the user
// saw before giving it, named relative to the setup's folder.
type Step struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Screen   string `json:"screen,omitempty"`
}

// Walk keeps a walk of the menu on one setup: each screen a user saw as a file, and the record of every path in
// walk.json beside them, so a run leaves the walk as evidence. An empty root keeps nothing.
type Walk struct {
	root   string
	setup  Setup
	record Record
}

// NewWalk starts a walk that keeps its screens and record in root, in the folder of the setup.
func NewWalk(root string, s Setup) *Walk {
	return &Walk{root: root, setup: s, record: Record{Paths: []RecordedPath{}}}
}

// Path adds a path to the record, with steps of its own, and returns its index.
func (w *Walk) Path(steps []Step, end string) int {
	w.record.Paths = append(w.record.Paths, RecordedPath{Steps: slices.Clone(steps), End: end})
	return len(w.record.Paths) - 1
}

// Keep writes the screen a user saw before a path's step, named by the path and the step, and notes it on the step.
// It is safe for concurrent use on distinct paths once every path is added.
func (w *Walk) Keep(index, step int, screen string) error {
	p := &w.record.Paths[index]
	// Turn away a step the path has no answer for
	if step >= len(p.Steps) {
		return fmt.Errorf("step %d is beyond the %d answers of path %d", step, len(p.Steps), index)
	}
	// Keep nothing where no folder is named
	if w.root == "" {
		return nil
	}
	name := path.Join(fmt.Sprintf("%04d", index), fmt.Sprintf("%02d.ansi", step))
	file := filepath.Join(w.root, w.setup.Name(), filepath.FromSlash(name))
	// Hand back a folder that stays uncreated
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		return err
	}
	// Hand back a screen that stays unwritten
	if err := os.WriteFile(file, []byte(screen), 0o600); err != nil {
		return err
	}
	p.Steps[step].Screen = name
	return nil
}

// Save writes the record of the walk as walk.json in the folder of the setup.
func (w *Walk) Save() error {
	// Write nothing where no folder is named
	if w.root == "" {
		return nil
	}
	dir := filepath.Join(w.root, w.setup.Name())
	// Hand back a folder that stays uncreated
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(w.record, "", "  ")
	// Hand back a record that fails to encode
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "walk.json"), append(data, '\n'), 0o600)
}
