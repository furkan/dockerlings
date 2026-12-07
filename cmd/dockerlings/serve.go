package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"time"

	"github.com/furkan/dockerlings/internal/exercises"
	"github.com/furkan/dockerlings/internal/web"
	"github.com/spf13/cobra"
)

const defaultPort = 4280

// shutdownGrace is how long Ctrl-C waits for a running check to clean up.
// docker stop alone can take 10s for a container that ignores SIGTERM.
const shutdownGrace = 30 * time.Second

func serveCmd() *cobra.Command {
	var port int
	var noOpen bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the web UI in your browser",
		Long: `Start the web UI: the exercises, checks and progress of the TUI, plus a
live view of your containers, networks and volumes.

It listens on localhost only. In GitHub Codespaces, open it at the address
it prints: the codespace forwards the port to you, behind your GitHub sign-in.
Your progress is shared with the TUI and the other commands.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := exercises.LoadConfig()
			if err != nil {
				return err
			}

			ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
			if err != nil && !cmd.Flags().Changed("port") {
				// The default port is taken: any free port will do.
				ln, err = net.Listen("tcp", "127.0.0.1:0")
			}
			if err != nil {
				return err
			}
			listenPort := ln.Addr().(*net.TCPAddr).Port
			url := fmt.Sprintf("http://localhost:%d", listenPort)
			if forwarded, ok := web.CodespacesURL(listenPort, os.Getenv); ok {
				url = forwarded
			}

			ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
			defer stop()
			srv := &http.Server{
				Handler:           web.New(cfg.Exercises).Handler(),
				ReadHeaderTimeout: 10 * time.Second,
				// No WriteTimeout: a check streams for as long as it runs.
				// Requests share ctx, so Ctrl-C interrupts a running check,
				// which then cleans up before the server exits.
				BaseContext: func(net.Listener) context.Context { return ctx },
			}
			stopped := make(chan struct{})
			go func() {
				defer close(stopped)
				<-ctx.Done()
				fmt.Println("\nStopping…")
				shutdown, cancel := context.WithTimeout(context.Background(), shutdownGrace)
				defer cancel()
				_ = srv.Shutdown(shutdown) // waits for a running check to clean up
			}()

			fmt.Printf("Dockerlings is running at %s\nPress Ctrl-C to stop.\n", url)
			if !noOpen {
				openBrowser(url)
			}
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			// Serve returns as soon as Shutdown starts; wait for it to finish.
			<-stopped
			return nil
		},
	}
	cmd.Flags().IntVar(&port, "port", defaultPort, "port to listen on (localhost only)")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "don't open a browser")
	return cmd
}

// openBrowser opens url in the default browser, if there is one. $BROWSER
// comes first: Codespaces and VS Code remote terminals set it to a helper
// that opens the learner's own browser, where xdg-open does not exist.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch {
	case os.Getenv("BROWSER") != "":
		cmd = exec.Command(os.Getenv("BROWSER"), url)
	case runtime.GOOS == "darwin":
		cmd = exec.Command("open", url)
	case runtime.GOOS == "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err == nil {
		go func() { _ = cmd.Wait() }()
	}
}
