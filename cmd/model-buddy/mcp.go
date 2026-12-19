package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/crathgeb/model-buddy/internal/config"
	internalmcp "github.com/crathgeb/model-buddy/internal/mcp"
)

func runMCP(args []string, stdin io.Reader, stdout, stderr io.Writer, deps cliDeps) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var configPath string
	fs.StringVar(&configPath, "config", "", "path to config.yaml")

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	if configPath == "" {
		configPath = deps.paths.ConfigFile()
	}

	// Validate config up front so invalid config.yaml exits cleanly with code 2
	// and never emits non-JSON-RPC bytes to stdout.
	if _, err := config.Load(configPath); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	srv := internalmcp.NewServer(internalmcp.Options{
		ConfigPath:      configPath,
		Paths:           deps.paths,
		RegistryFactory: deps.registryFactory,
		Stderr:          stderr,
		Now:             deps.now,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := srv.Serve(ctx, stdin, stdout); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, io.EOF) {
			return exitOK
		}
		fmt.Fprintf(stderr, "error: mcp server: %v\n", err)
		return exitRuntime
	}
	return exitOK
}
