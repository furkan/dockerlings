package course

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	res, err := Run(context.Background(), dir, io.Discard)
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
	res, err := Run(context.Background(), dir, io.Discard)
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
	res, err := Run(context.Background(), dir, io.Discard)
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
