package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/sysone"
	"github.com/crathgeb/model-buddy/internal/ui"
)

func runUI(args []string, stdout, stderr io.Writer, deps cliDeps) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		port       int
		host       string
		noOpen     bool
		configPath string
	)
	fs.IntVar(&port, "port", ui.DefaultPort, "port to listen on (0 for ephemeral)")
	fs.StringVar(&host, "host", ui.DefaultHost, "host interface to bind (loopback by default)")
	fs.BoolVar(&noOpen, "no-open", false, "do not automatically open the browser")
	fs.StringVar(&configPath, "config", "", "path to config.yaml")

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	hostExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "host" {
			hostExplicit = true
		}
	})

	if configPath == "" {
		configPath = deps.paths.ConfigFile()
	}
	if _, err := config.Load(configPath); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return configLoadExitCode(err)
	}

	var sysOneMgr *sysone.Manager
	if deps.sysOneFactory != nil {
		sysOneMgr = deps.sysOneFactory(deps.paths)
		sysOneMgr.Now = deps.now
	}

	srv, err := ui.NewServer(ui.Options{
		Host:             host,
		Port:             port,
		AllowNonLoopback: hostExplicit,
		ConfigPath:       configPath,
		Paths:            deps.paths,
		RegistryFactory:  deps.registryFactory,
		SysOne:           sysOneMgr,
		Now:              deps.now,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	ln, baseURL, err := srv.Listen()
	if err != nil {
		fmt.Fprintf(stderr, "error: listen on %s:%d: %v\n", host, port, err)
		return exitRuntime
	}

	fmt.Fprintf(stdout, "model-buddy UI listening at %s\n", baseURL)

	if !noOpen {
		go func() {
			_ = openBrowser(baseURL)
		}()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := srv.Serve(ctx, ln); err != nil {
		fmt.Fprintf(stderr, "error: ui server: %v\n", err)
		return exitRuntime
	}
	return exitOK
}

func openBrowser(rawURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		cmd = exec.Command("xdg-open", rawURL)
	}
	return cmd.Start()
}
