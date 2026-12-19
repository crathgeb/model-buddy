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
	"sync"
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

	info := currentVersionInfo()
	exe := ""
	if deps.executable != nil {
		exe, _ = deps.executable()
	} else {
		exe, _ = os.Executable()
	}

	// Restart plumbing: the UI's POST /api/update hands us the new executable
	// and the still-held install lock; we stop serving, then exec in place.
	var (
		restartMu  sync.Mutex
		restartReq *restartRequest
	)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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
		Version:          info.Version,
		Commit:           info.Commit,
		BuildDate:        info.BuildDate,
		Executable:       exe,
		ReleaseSource:    deps.releaseSource,
		Restart: func(nextExe string, unlock func() error) {
			restartMu.Lock()
			restartReq = &restartRequest{exe: nextExe, unlock: unlock}
			restartMu.Unlock()
			stop()
		},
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

	if !noOpen && os.Getenv(restartedEnv) == "" {
		go func() {
			_ = openBrowser(baseURL)
		}()
	}

	serveErr := srv.Serve(ctx, ln)

	restartMu.Lock()
	req := restartReq
	restartMu.Unlock()
	if req != nil {
		return performRestart(req, serveErr, stderr, deps)
	}
	if serveErr != nil {
		fmt.Fprintf(stderr, "error: ui server: %v\n", serveErr)
		return exitRuntime
	}
	return exitOK
}

const restartedEnv = "MODEL_BUDDY_RESTARTED"

type restartRequest struct {
	exe    string
	unlock func() error
}

// performRestart re-executes the (already replaced) binary in place with the
// original arguments. The install lock is released only if shutdown or exec
// fails; on success exec closes the close-on-exec lock descriptor itself.
func performRestart(req *restartRequest, serveErr error, stderr io.Writer, deps cliDeps) int {
	release := func() {
		if req.unlock != nil {
			_ = req.unlock()
		}
	}
	if serveErr != nil {
		fmt.Fprintf(stderr, "error: ui server shutdown before restart: %v\n", serveErr)
		release()
		return exitRuntime
	}
	execFn := deps.execFn
	if execFn == nil {
		execFn = execReplace
	}
	env := append(os.Environ(), restartedEnv+"=1")
	if err := execFn(req.exe, append([]string{req.exe}, os.Args[1:]...), env); err != nil {
		fmt.Fprintf(stderr, "error: restart %s: %v\n", req.exe, err)
		release()
		return exitRuntime
	}
	// Only reachable when execFn is a test double.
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
