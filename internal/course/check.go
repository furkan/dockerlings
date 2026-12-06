package course

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// eventPollInterval is how often a running check's events file is read, so
// onEvent sees each step while the check is still running.
const eventPollInterval = 150 * time.Millisecond

// cancelGrace is how long a cancelled check gets to run its cleanup trap
// (stopping containers, removing images) before it is killed.
const cancelGrace = 15 * time.Second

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
// output live (use io.Discard to only collect it), and onEvent, if not nil,
// receives each event as the check reports it. Both may be called from
// different goroutines, but never at the same time.
//
// An error means the check could not run at all; a check that runs and fails
// is a Result with Passed false. Cancelling ctx interrupts the check, which
// then still cleans up after itself.
func Run(ctx context.Context, dir string, out io.Writer, onEvent func(Event)) (*Result, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	unlock, err := lockChecks(filepath.Dir(absDir))
	if err != nil {
		return nil, err
	}
	defer unlock()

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
	interruptible(cmd) // cancelling ctx lets the cleanup trap run
	cmd.WaitDelay = cancelGrace

	var mu sync.Mutex // out and onEvent are never called at the same time
	var buf bytes.Buffer
	cmd.Stdout = lockedWriter{&mu, io.MultiWriter(&buf, out)}
	cmd.Stderr = cmd.Stdout
	tail := &eventTail{path: eventsPath}
	emit := func() {
		for _, ev := range tail.next() {
			if onEvent != nil {
				mu.Lock()
				onEvent(ev)
				mu.Unlock()
			}
		}
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("could not run the check: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ticker := time.NewTicker(eventPollInterval)
	defer ticker.Stop()
	var runErr error
wait:
	for {
		select {
		case runErr = <-done:
			break wait
		case <-ticker.C:
			emit()
		}
	}
	emit() // whatever the script wrote last

	var exitErr *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exitErr) && ctx.Err() == nil {
		return nil, fmt.Errorf("could not run the check: %w", runErr)
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("check cancelled: %w", ctx.Err())
	}

	evs := tail.events
	if evs == nil {
		evs = []Event{} // JSON [] rather than null
	}
	res := &Result{Passed: runErr == nil, Output: buf.String(), Events: evs}
	if !res.Passed {
		res.Failure = failureFrom(res.Events, exitErr)
	}
	return res, nil
}

// lockedWriter serializes writes with the event callback.
type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// eventTail reads the events file as the check appends to it.
type eventTail struct {
	path    string
	offset  int64
	partial []byte  // a line the script has not finished writing
	events  []Event // every event read so far
}

// next returns the events written since the last call. Lines that are not
// valid JSON are skipped.
func (t *eventTail) next() []Event {
	f, err := os.Open(t.path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if _, err := f.Seek(t.offset, io.SeekStart); err != nil {
		return nil
	}
	data, err := io.ReadAll(f)
	if err != nil || len(data) == 0 {
		return nil
	}
	t.offset += int64(len(data))
	data = append(t.partial, data...)

	var evs []Event
	for {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		var ev Event
		if json.Unmarshal(data[:i], &ev) == nil && ev.Type != "" {
			evs = append(evs, ev)
		}
		data = data[i+1:]
	}
	t.partial = append([]byte(nil), data...)
	t.events = append(t.events, evs...)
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
