// cmd/dockerlings/main.go
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/furkan/dockerlings/internal/exercises"
	"github.com/furkan/dockerlings/internal/progress"
	"github.com/furkan/dockerlings/internal/tui"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
)

var watchCmd = &cobra.Command{
	Use:   "watch",
	Short: "Starts the interactive TUI to watch exercises",
	Run: func(cmd *cobra.Command, args []string) {
		// 1. Load the exercises and progress data first.
		cfg, err := exercises.LoadConfig()
		if err != nil {
			log.Fatalf("Failed to load exercises: %v", err)
		}

		prog, err := progress.Load()
		if err != nil {
			log.Fatalf("Failed to load progress: %v", err)
		}

		// 2. Create the initial TUI model with the loaded data.
		model := tui.NewModel(cfg.Exercises, prog)

		// 3. Create a new Bubble Tea program.
		// This takes our model and prepares it to run.
		p := tea.NewProgram(
			model,
			tea.WithAltScreen(),
			tea.WithMouseCellMotion(),
		)

		// 4. Run the program. This will take over the terminal window
		// until the user quits.
		if _, err := p.Run(); err != nil {
			fmt.Printf("There was an error: %v\n", err)
			os.Exit(1)
		}
	},
}

func main() {
	rootCmd := &cobra.Command{Use: "dockerlings"}
	rootCmd.AddCommand(watchCmd)

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
