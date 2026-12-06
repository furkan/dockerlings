package main

// Plain, scriptable commands. They print for a person by default and, with
// --json, print one JSON document for tools and AI coding assistants.
//
// Exit codes: 0 success, 1 the check did not pass, 2 any other error.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/furkan/dockerlings/internal/course"
	"github.com/furkan/dockerlings/internal/exercises"
	"github.com/spf13/cobra"
)

// errCheckFailed makes main exit with status 1 without printing anything more.
var errCheckFailed = errors.New("check did not pass")

// outputTailLines is how much check output --json includes on failure: enough
// for the error, without a whole docker build log.
const outputTailLines = 60

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false) // prompts and hints are full of <placeholders>
	return enc.Encode(v)
}

// pickExercise resolves the optional [exercise] argument: the given id, else
// the exercise directory the command started in, else the current exercise.
func pickExercise(c *course.Course, args []string) (exercises.Exercise, error) {
	switch {
	case len(args) > 0:
		return c.Find(args[0])
	case startExercise != "":
		return c.Find(startExercise)
	}
	i, ok := c.CurrentIndex()
	if !ok {
		return exercises.Exercise{}, errors.New("every exercise is done 🎉 Pass an exercise id to revisit one")
	}
	return c.Exercises[i], nil
}

// loadExercise loads the course and resolves the [exercise] argument.
func loadExercise(args []string) (*course.Course, exercises.Exercise, error) {
	c, err := course.Load()
	if err != nil {
		return nil, exercises.Exercise{}, err
	}
	ex, err := pickExercise(c, args)
	return c, ex, err
}

// ── list ─────────────────────────────────────────────────────

type exerciseJSON struct {
	ID        string       `json:"id"`
	Title     string       `json:"title"`
	Track     string       `json:"track"`
	DependsOn string       `json:"depends_on,omitempty"`
	State     course.State `json:"state"`
	Dir       string       `json:"dir"`
}

func toJSON(c *course.Course, ex exercises.Exercise) exerciseJSON {
	return exerciseJSON{ex.ID, ex.Title, ex.Track, ex.DependsOn, c.State(ex), course.Dir(ex)}
}

func listCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List exercises and your progress",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := course.Load()
			if err != nil {
				return err
			}
			cur, hasCur := c.CurrentIndex()
			done := 0
			for _, ex := range c.Exercises {
				if c.State(ex) == course.StateDone {
					done++
				}
			}

			if asJSON {
				out := struct {
					Current   *string        `json:"current"` // null when all are done
					Done      int            `json:"done"`
					Total     int            `json:"total"`
					Exercises []exerciseJSON `json:"exercises"`
				}{Done: done, Total: len(c.Exercises), Exercises: []exerciseJSON{}}
				if hasCur {
					out.Current = &c.Exercises[cur].ID
				}
				for _, ex := range c.Exercises {
					out.Exercises = append(out.Exercises, toJSON(c, ex))
				}
				return printJSON(out)
			}

			for i, ex := range c.Exercises {
				mark, note := " ", ""
				switch {
				case c.State(ex) == course.StateDone:
					mark = "✓"
				case hasCur && i == cur:
					mark, note = "▶", "  ← current"
				case c.State(ex) == course.StateLocked:
					mark = "·"
				}
				fmt.Printf("%s %s  %s%s\n", mark, ex.ID, ex.Title, note)
			}
			fmt.Printf("\n%d/%d done.", done, len(c.Exercises))
			if hasCur {
				fmt.Printf(" Next: dockerlings show %s", c.Exercises[cur].ID)
			}
			fmt.Println()
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

// ── show ─────────────────────────────────────────────────────

func showCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show [exercise]",
		Short: "Print an exercise's instructions",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, ex, err := loadExercise(args)
			if err != nil {
				return err
			}
			prompt, err := exercises.LoadFileContent(ex.ID, "prompt.md")
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(struct {
					exerciseJSON
					Prompt string `json:"prompt"`
				}{toJSON(c, ex), prompt})
			}
			fmt.Printf("%s · %s (%s)\n\n%s", ex.ID, ex.Title, c.State(ex), prompt)
			if !strings.HasSuffix(prompt, "\n") {
				fmt.Println()
			}
			fmt.Printf("\nCheck it: dockerlings check %s · Stuck? dockerlings hint %s\n", ex.ID, ex.ID)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

// ── hint ─────────────────────────────────────────────────────

func hintCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "hint [exercise]",
		Short: "Print an exercise's hint",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, ex, err := loadExercise(args)
			if err != nil {
				return err
			}
			hint, err := exercises.LoadFileContent(ex.ID, "hint.md")
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(map[string]string{"id": ex.ID, "hint": hint})
			}
			fmt.Print(hint)
			if !strings.HasSuffix(hint, "\n") {
				fmt.Println()
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

// ── check ────────────────────────────────────────────────────

func checkCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "check [exercise]",
		Short: "Check your solution (exit status 0 = passed, 1 = not yet)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, ex, err := loadExercise(args)
			if err != nil {
				return err
			}

			if c.State(ex) == course.StateLocked {
				return fmt.Errorf("%s is locked: finish %s first", ex.ID, ex.DependsOn)
			}

			var live io.Writer = os.Stdout
			if asJSON {
				live = io.Discard // stdout carries only the JSON document
			} else {
				fmt.Printf("Checking %s · %s\n\n", ex.ID, ex.Title)
			}
			// The check runs in its own process group, so Ctrl-C reaches it
			// through ctx: it stops and cleans up before we exit.
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			res, err := c.Check(ctx, ex, live, nil)
			if err != nil {
				return err
			}

			next := ""
			if i, ok := c.CurrentIndex(); ok && res.Passed {
				next = c.Exercises[i].ID
			}

			if asJSON {
				out := struct {
					*course.Result
					Title      string `json:"title"`
					Next       string `json:"next,omitempty"`
					OutputTail string `json:"output_tail,omitempty"`
				}{Result: res, Title: ex.Title, Next: next}
				if !res.Passed {
					out.OutputTail = tail(ansi.Strip(res.Output), outputTailLines)
				}
				if err := printJSON(out); err != nil {
					return err
				}
			} else {
				printSummary(c, ex, res, next)
			}

			if !res.Passed {
				return errCheckFailed
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print one JSON result instead of the live output")
	return cmd
}

func printSummary(c *course.Course, ex exercises.Exercise, res *course.Result, next string) {
	fmt.Println()
	if res.Passed {
		fmt.Printf("✔ %s passed!", ex.ID)
		if next != "" {
			n, _ := c.Find(next)
			fmt.Printf(" Next up: %s · %s (dockerlings show %s)", n.ID, n.Title, n.ID)
		} else {
			fmt.Print(" That was the last exercise. 🎉")
		}
		fmt.Println()
		return
	}
	fmt.Printf("✘ %s did not pass yet: %s\n", ex.ID, res.Failure.Message)
	if res.Failure.Hint != "" {
		fmt.Printf("  Hint: %s\n", res.Failure.Hint)
	}
	fmt.Printf("  Stuck? dockerlings hint %s\n", ex.ID)
}

// tail returns the last n lines of s.
func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = append([]string{fmt.Sprintf("… (%d earlier lines cut)", len(lines)-n)}, lines[len(lines)-n:]...)
	}
	return strings.Join(lines, "\n")
}
