// cmd/dockerlings/main.go
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"

	"github.com/furkan/dockerlings/internal/course"
	"github.com/furkan/dockerlings/internal/tui"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
)

// stopSignals end a running check, which then cleans up before dockerlings
// exits: Ctrl-C, kill, and the terminal closing. The check runs in its own
// process group, so it gets none of them directly.
var stopSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

// startExercise is the exercise directory the command was started in, if
// any. Commands use it when no exercise id is given.
var startExercise string

// enterRoot moves to the repository root, so dockerlings works from any
// directory inside it: exercises, prompts and progress are all read from there.
func enterRoot() error {
	wd, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err := course.FindRoot(wd)
	if err != nil {
		return err
	}
	startExercise = course.ExerciseAt(root, wd)
	return os.Chdir(root)
}

var watchCmd = &cobra.Command{
	Use:   "watch",
	Short: "Start the interactive TUI",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := course.Load()
		if err != nil {
			return err
		}

		p := tea.NewProgram(
			tui.NewModel(c),
			tea.WithAltScreen(),
			tea.WithMouseCellMotion(),
		)

		// Run takes over the terminal until the user quits.
		_, err = p.Run()
		return err
	},
}

func main() {
	rootCmd := &cobra.Command{
		Use:   "dockerlings",
		Short: "Learn Docker by doing",
		Long: `Learn Docker by doing.

Use "dockerlings watch" for the interactive TUI, "dockerlings serve" for the
web UI, or the plain commands below
from a shell or an AI coding assistant. Commands that take an exercise id
default to the exercise directory you are in, or else your current exercise.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			// help and shell completion must work outside the repository too.
			// __complete is the hidden command the shell runs on Tab.
			switch cmd.Name() {
			case "help", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
				return nil
			}
			if strings.HasPrefix(cmd.CommandPath(), "dockerlings completion") {
				return nil
			}
			return enterRoot()
		},
	}
	rootCmd.AddCommand(watchCmd, serveCmd(), listCmd(), showCmd(), hintCmd(), checkCmd())

	if err := rootCmd.Execute(); err != nil {
		if errors.Is(err, errCheckFailed) {
			os.Exit(1) // the check already explained why
		}
		fmt.Fprintln(os.Stderr, "dockerlings:", err)
		os.Exit(2)
	}
}
