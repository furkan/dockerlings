// Package course is the part of dockerlings that does not depend on a
// frontend: which exercises exist, what the learner has finished, and running
// checks. The TUI and the plain CLI commands (list, show, hint, check) both use
// it, so a web UI or an MCP server can too.
package course

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/furkan/dockerlings/internal/exercises"
	"github.com/furkan/dockerlings/internal/progress"
)

// ConfigFile marks the repository root.
const ConfigFile = "dockerlings.toml"

// State is where an exercise stands for this learner.
type State string

const (
	StateDone      State = "done"
	StateAvailable State = "available"
	StateLocked    State = "locked" // its depends_on exercise is not done yet
)

// Course is the exercise list together with the learner's progress.
type Course struct {
	Exercises []exercises.Exercise
	Progress  *progress.Progress
}

// New wraps already-loaded exercises and progress.
func New(exs []exercises.Exercise, prog *progress.Progress) *Course {
	return &Course{Exercises: exs, Progress: prog}
}

// Load reads dockerlings.toml and the progress file from the current directory.
func Load() (*Course, error) {
	cfg, err := exercises.LoadConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load exercises: %w", err)
	}
	prog, err := progress.Load()
	if err != nil {
		return nil, fmt.Errorf("failed to load progress: %w", err)
	}
	return New(cfg.Exercises, prog), nil
}

// Find returns the exercise with the given id.
func (c *Course) Find(id string) (exercises.Exercise, error) {
	for _, ex := range c.Exercises {
		if ex.ID == id {
			return ex, nil
		}
	}
	return exercises.Exercise{}, fmt.Errorf("unknown exercise %q (run `dockerlings list` to see them all)", id)
}

// State reports whether ex is done, available or locked.
func (c *Course) State(ex exercises.Exercise) State {
	switch {
	case c.Progress.IsCompleted(ex.ID):
		return StateDone
	case ex.DependsOn != "" && !c.Progress.IsCompleted(ex.DependsOn):
		return StateLocked
	default:
		return StateAvailable
	}
}

// CurrentIndex returns the index of the first exercise not done yet. ok is
// false when every exercise is done.
func (c *Course) CurrentIndex() (index int, ok bool) {
	for i, ex := range c.Exercises {
		if !c.Progress.IsCompleted(ex.ID) {
			return i, true
		}
	}
	return 0, false
}

// Dir returns the exercise's directory, where the learner works and the check
// runs. It is relative to the current directory, like prompts and progress.
func Dir(ex exercises.Exercise) string {
	return filepath.Join("exercises", ex.ID)
}

// ErrLocked is returned by Check for an exercise whose prerequisite is not done.
var ErrLocked = errors.New("exercise is locked")

// Check runs ex's check script (see Run for out and onEvent) and records the
// exercise as done if it passes. It refuses a locked exercise.
func (c *Course) Check(ctx context.Context, ex exercises.Exercise, out io.Writer, onEvent func(Event)) (*Result, error) {
	if c.State(ex) == StateLocked {
		return nil, fmt.Errorf("%w: finish %s before %s", ErrLocked, ex.DependsOn, ex.ID)
	}
	res, err := Run(ctx, Dir(ex), out, onEvent)
	if err != nil {
		return nil, err
	}
	res.Exercise = ex.ID
	if res.Passed {
		if err := c.MarkDone(ex.ID); err != nil {
			return res, fmt.Errorf("check passed, but saving progress failed: %w", err)
		}
	}
	return res, nil
}

// MarkDone records the exercise as done. It reads the progress file again
// first: another dockerlings process (the CLI, the TUI, the web UI) may have
// saved since this one loaded it, and saving the stale copy would undo that.
func (c *Course) MarkDone(id string) error {
	prog, err := progress.Load()
	if err != nil {
		return err
	}
	c.Progress = prog
	if prog.IsCompleted(id) {
		return nil
	}
	prog.Add(id)
	return prog.Save()
}

// FindRoot returns the nearest directory at or above dir that holds
// dockerlings.toml, so commands work from inside an exercise directory.
func FindRoot(dir string) (string, error) {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ConfigFile)); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("%s not found in %s or any parent directory: run dockerlings inside the dockerlings repository", ConfigFile, dir)
		}
	}
}

// ExerciseAt returns the id of the exercise directory that dir is in (for
// example "core-05" for <root>/exercises/core-05/app), or "" if none.
func ExerciseAt(root, dir string) string {
	rel, err := filepath.Rel(filepath.Join(root, "exercises"), dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return ""
	}
	return strings.Split(filepath.ToSlash(rel), "/")[0]
}
