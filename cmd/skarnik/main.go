// Command skarnik is the Skarnik Belarusian dictionary in the terminal.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"

	"github.com/alehmazok/skarnik_cli/internal/cli"
	"github.com/alehmazok/skarnik_cli/internal/store"
)

// version is set by GoReleaser (-X main.version=…); `go install` builds fall back to the module version.
var version = ""

func main() {
	if version == "" {
		version = "dev"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
	}
	// A short-lived process that builds a 316k-word index: collect garbage less often.
	debug.SetGCPercent(400)
	enableVirtualTerminal()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	app := &cli.App{
		Version:   version,
		Stdin:     os.Stdin,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		StdinTTY:  isTerminal(os.Stdin),
		StdoutTTY: isTerminal(os.Stdout),
		StderrTTY: isTerminal(os.Stderr),
		NewStore: func() (*store.Store, error) {
			dir, err := store.DefaultDir()
			if err != nil {
				return nil, err
			}
			client := store.NewClient("skarnik-cli/" + version + " (+https://github.com/alehmazok/skarnik_cli)")
			if u := os.Getenv("SKARNIK_BASE_URL"); u != "" {
				client.BaseURL = u
			}
			return store.New(dir, client), nil
		},
	}
	os.Exit(app.Run(ctx, os.Args[1:]))
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
