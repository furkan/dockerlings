package course

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// Event types written by exercises/checker_lib.sh.
const (
	EventInfo = "info" // a step the check is about to do
	EventPass = "pass" // a part of the check that passed
	EventFail = "fail" // the reason the check failed; the script exits after it
)

// Event is one log_info, log_success or log_fail call in a check script.
type Event struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// Failure says why a check did not pass.
type Failure struct {
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// Result is the outcome of one check run.
type Result struct {
	Exercise string   `json:"exercise"`
	Passed   bool     `json:"passed"`
	Failure  *Failure `json:"failure,omitempty"`
	Events   []Event  `json:"events"`
	// Output is everything the script printed (stdout and stderr, in order),
	// with the checker's terminal colors.
	Output string `json:"-"`
}

// Run executes check.sh in dir and collects its events. out receives the
// output live (use io.Discard to only collect it). An error means the check
// could not run at all; a check that runs and fails is a Result with Passed
// false.
func Run(ctx context.Context, dir string, out io.Writer) (*Result, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	events, err := os.CreateTemp("", "dockerlings-events-*.jsonl")
	if err != nil {
		return nil, fmt.Errorf("could not create events file: %w", err)
	}
	eventsPath := events.Name()
	events.Close()
	defer os.Remove(eventsPath)

	// "bash" is looked up on PATH: /bin/bash does not exist on Windows (Git
	// Bash) or NixOS.
	cmd := exec.CommandContext(ctx, "bash", filepath.Join(absDir, "check.sh"))
	cmd.Dir = absDir
	// Forward slashes: Git Bash on Windows accepts C:/..., and the path holds
	// no backslashes for bash to misread.
	cmd.Env = append(os.Environ(), "DOCKERLINGS_EVENTS="+filepath.ToSlash(eventsPath))
	var buf bytes.Buffer
	w := io.MultiWriter(&buf, out)
	cmd.Stdout, cmd.Stderr = w, w

	runErr := cmd.Run()
	var exitErr *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exitErr) {
		return nil, fmt.Errorf("could not run the check: %w", runErr)
	}

	res := &Result{Passed: runErr == nil, Output: buf.String(), Events: readEvents(eventsPath)}
	if !res.Passed {
		res.Failure = failureFrom(res.Events, exitErr)
	}
	return res, nil
}

// readEvents parses the events file, skipping lines that are not valid JSON.
func readEvents(path string) []Event {
	evs := []Event{}
	f, err := os.Open(path)
	if err != nil {
		return evs
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var ev Event
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.Type != "" {
			evs = append(evs, ev)
		}
	}
	return evs
}

// failureFrom picks the reason a check failed: the last log_fail, or, when a
// command stopped the script first (set -e), says so.
func failureFrom(evs []Event, exitErr *exec.ExitError) *Failure {
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == EventFail {
			return &Failure{Message: evs[i].Message, Hint: evs[i].Hint}
		}
	}
	msg := "The check stopped before it finished"
	if exitErr != nil {
		msg += fmt.Sprintf(" (exit status %d)", exitErr.ExitCode())
	}
	last := ""
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == EventInfo {
			last = evs[i].Message
			break
		}
	}
	if last != "" {
		msg += fmt.Sprintf(", during: %q", last)
	}
	return &Failure{
		Message: msg + ".",
		Hint:    "A command in the check failed. The end of the check output shows its error.",
	}
}
