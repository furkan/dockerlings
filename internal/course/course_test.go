package course

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/furkan/dockerlings/internal/exercises"
	"github.com/furkan/dockerlings/internal/progress"
)

// fakeExercise lays out <tmp>/checker_lib.sh (the real one) and
// <tmp>/ex/check.sh with the given body, and returns the exercise directory.
func fakeExercise(t *testing.T, body string) string {
	t.Helper()
	lib, err := os.ReadFile("../../exercises/checker_lib.sh")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "ex")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "checker_lib.sh"), lib, 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/usr/bin/env bash\nset -euo pipefail\nsource ../checker_lib.sh\n" + body
	if err := os.WriteFile(filepath.Join(dir, "check.sh"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRunPassed(t *testing.T) {
	dir := fakeExercise(t, `log_info "Looking"; log_success "All good."`)
	res, err := Run(context.Background(), dir, io.Discard, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Passed || res.Failure != nil {
		t.Fatalf("want pass, got %+v", res)
	}
	want := []Event{{Type: EventInfo, Message: "Looking"}, {Type: EventPass, Message: "All good."}}
	if len(res.Events) != len(want) || res.Events[0] != want[0] || res.Events[1] != want[1] {
		t.Fatalf("events = %+v, want %+v (the cleanup message must not be an event)", res.Events, want)
	}
	if !strings.Contains(res.Output, "All good.") {
		t.Fatalf("output misses the success line: %q", res.Output)
	}
}

func TestRunLogFail(t *testing.T) {
	// Quotes, backslashes and & must survive the trip through bash and JSON.
	dir := fakeExercise(t, `log_info "Step one"; log_fail "Got 'a\\b' & \"c\"" "Expected: 'Hello'"`)
	res, err := Run(context.Background(), dir, io.Discard, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed {
		t.Fatal("want fail")
	}
	want := Failure{Message: `Got 'a\b' & "c"`, Hint: "Expected: 'Hello'"}
	if *res.Failure != want {
		t.Fatalf("failure = %+v, want %+v", *res.Failure, want)
	}
}

func TestRunStoppedBySetE(t *testing.T) {
	dir := fakeExercise(t, `log_info "Running the container..."; false; log_success "unreachable"`)
	res, err := Run(context.Background(), dir, io.Discard, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed {
		t.Fatal("want fail")
	}
	if !strings.Contains(res.Failure.Message, "stopped before it finished") ||
		!strings.Contains(res.Failure.Message, "Running the container...") {
		t.Fatalf("failure should name the step that broke: %q", res.Failure.Message)
	}
}

func TestStateAndCurrent(t *testing.T) {
	exs := []exercises.Exercise{{ID: "a"}, {ID: "b", DependsOn: "a"}, {ID: "c", DependsOn: "b"}}
	c := New(exs, &progress.Progress{CompletedIDs: []string{"a"}})
	got := []State{c.State(exs[0]), c.State(exs[1]), c.State(exs[2])}
	want := []State{StateDone, StateAvailable, StateLocked}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("states = %v, want %v", got, want)
		}
	}
	if i, ok := c.CurrentIndex(); !ok || i != 1 {
		t.Fatalf("CurrentIndex = %d, %v; want 1, true", i, ok)
	}
	c.Progress.CompletedIDs = []string{"a", "b", "c"}
	if _, ok := c.CurrentIndex(); ok {
		t.Fatal("CurrentIndex should report all done")
	}
}

func TestFindRootAndExerciseAt(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "exercises", "core-09", "app")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ConfigFile), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := FindRoot(deep)
	if err != nil || got != root {
		t.Fatalf("FindRoot = %q, %v; want %q", got, err, root)
	}
	for dir, want := range map[string]string{
		deep:                              "core-09",
		filepath.Join(root, "exercises"):  "",
		root:                              "",
		filepath.Join(root, "cmd", "foo"): "",
	} {
		if got := ExerciseAt(root, dir); got != want {
			t.Errorf("ExerciseAt(%q) = %q, want %q", dir, got, want)
		}
	}
}

func TestRunReportsEventsLive(t *testing.T) {
	dir := fakeExercise(t, `log_info "first"; sleep 1; log_info "second"`)
	start := time.Now()
	var firstAt time.Duration
	res, err := Run(context.Background(), dir, io.Discard, func(ev Event) {
		if ev.Message == "first" {
			firstAt = time.Since(start)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 2 {
		t.Fatalf("events = %+v", res.Events)
	}
	if firstAt == 0 || firstAt > time.Since(start)-500*time.Millisecond {
		t.Fatalf("first event arrived at %v, not while the check was running (it took %v)", firstAt, time.Since(start))
	}
}

func TestCancelRunsCleanup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows kills a cancelled check")
	}
	mark := filepath.Join(t.TempDir(), "cleaned")
	// Replace the docker cleanup with a marker; sleep stands in for a long
	// docker command that bash waits on.
	dir := fakeExercise(t, `trap 'echo yes > "`+mark+`"' EXIT; log_info "started"; sleep 30`)
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	_, err := Run(ctx, dir, io.Discard, func(ev Event) {
		if ev.Message == "started" {
			cancel()
		}
	})
	if err == nil {
		t.Fatal("want a cancelled error")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("cancel took %v: the interrupt did not stop the running command", took)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Fatal("the cleanup trap did not run")
	}
}

func TestEventTailSplitLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	tail := &eventTail{path: path}
	line := `{"type":"info","message":"Building"}` + "\n"
	half := len(line) / 2
	if err := os.WriteFile(path, []byte(line[:half]), 0o644); err != nil {
		t.Fatal(err)
	}
	if evs := tail.next(); len(evs) != 0 {
		t.Fatalf("half a line gave events: %+v", evs)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(line[half:])
	f.Close()
	if evs := tail.next(); len(evs) != 1 || evs[0].Message != "Building" {
		t.Fatalf("the finished line gave %+v, want one Building event", evs)
	}
}

func TestMarkDoneKeepsOtherProcessesProgress(t *testing.T) {
	t.Chdir(t.TempDir())
	// This process loaded progress before another one finished "b".
	c := New([]exercises.Exercise{{ID: "a"}, {ID: "b"}}, &progress.Progress{})
	other := &progress.Progress{CompletedIDs: []string{"b"}}
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	if err := c.MarkDone("a"); err != nil {
		t.Fatal(err)
	}
	saved, err := progress.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !saved.IsCompleted("a") || !saved.IsCompleted("b") {
		t.Fatalf("saved %v, want a and b", saved.CompletedIDs)
	}
}

func TestRunRefusesWhileAnotherCheckRuns(t *testing.T) {
	dir := fakeExercise(t, `log_success "ran"`)
	lock := filepath.Join(filepath.Dir(dir), lockFile)

	// Held by a live process (this one): refused.
	if err := os.WriteFile(lock, []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), dir, io.Discard, nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}

	// Left by a process that is gone: taken over, and released after.
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Skip("no true command:", err)
	}
	if err := os.WriteFile(lock, []byte(strconv.Itoa(gone.Process.Pid)), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(context.Background(), dir, io.Discard, nil)
	if err != nil || !res.Passed {
		t.Fatalf("stale lock: %v %+v", err, res)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatal("the lock was not released")
	}
}

// When nothing reads the check's output any more (the TUI quit, the terminal
// closed), its writes raise SIGPIPE. The cleanup must still reach docker.
func TestCleanupRunsWhenOutputIsClosed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGPIPE on Windows")
	}
	dir := fakeExercise(t, `CONTAINERS_TO_CLEAN+=("c1"); sleep 0.3; log_info "nobody reads this"; log_info "or this"`)
	bin := t.TempDir()
	mark := filepath.Join(bin, "calls")
	fake := "#!/bin/sh\necho \"$*\" >> " + mark + "\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	// `| true` closes the pipe at once, as a dead reader would.
	cmd := exec.Command("bash", "-c", "bash check.sh | true")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_ = cmd.Run()
	calls, _ := os.ReadFile(mark)
	if !strings.Contains(string(calls), "rm -fv c1") {
		t.Fatalf("cleanup never removed the container; docker calls: %q", calls)
	}
}
