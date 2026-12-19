package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/update"
)

type updateCheckOutput struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	ReleaseURL      string `json:"release_url,omitempty"`
}

type updateResultOutput struct {
	Status          string `json:"status"` // "up_to_date" | "updated" | "aborted"
	PreviousVersion string `json:"previous_version"`
	Version         string `json:"version"`
	Path            string `json:"path,omitempty"`
	Method          string `json:"method,omitempty"`
}

const updateTimeout = 5 * time.Minute

func runUpdate(args []string, stdin io.Reader, stdout, stderr io.Writer, deps cliDeps) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		check    bool
		yes      bool
		yesShort bool
		wantVer  string
		jsonOut  bool
	)
	fs.BoolVar(&check, "check", false, "only report whether an update is available")
	fs.BoolVar(&yes, "yes", false, "skip the confirmation prompt")
	fs.BoolVar(&yesShort, "y", false, "alias for --yes")
	fs.StringVar(&wantVer, "version", "", "install a specific version (MAJOR.MINOR.PATCH) instead of the latest")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	yes = yes || yesShort
	if fs.NArg() > 0 {
		emitError(stdout, stderr, jsonOut, fmt.Errorf("unexpected argument %q", fs.Arg(0)))
		return exitUsage
	}
	if check && wantVer != "" {
		emitError(stdout, stderr, jsonOut, errors.New("--check and --version cannot be used together"))
		return exitUsage
	}
	if jsonOut && !check && !yes {
		emitError(stdout, stderr, jsonOut, errors.New("--json requires --check or --yes (JSON mode never prompts)"))
		return exitUsage
	}
	target := ""
	if wantVer != "" {
		target = update.NormalizeVersion(wantVer)
		if target == "" {
			emitError(stdout, stderr, jsonOut, fmt.Errorf("invalid --version %q (want MAJOR.MINOR.PATCH)", wantVer))
			return exitUsage
		}
	}

	src := deps.releaseSource
	if src == nil {
		src = update.NewReleaseSource()
	}
	current := currentVersionInfo().Version
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()

	if check {
		checker := &update.Checker{Source: src, CachePath: deps.paths.UpdateCheckFile(), Current: current, Now: deps.now}
		res, err := checker.Check(ctx, true)
		if err != nil {
			emitError(stdout, stderr, jsonOut, err)
			return exitRuntime
		}
		out := updateCheckOutput{CurrentVersion: current, LatestVersion: res.LatestVersion, UpdateAvailable: res.UpdateAvailable, ReleaseURL: res.ReleaseURL}
		if jsonOut {
			if err := writeJSON(stdout, out); err != nil {
				emitError(stdout, stderr, true, err)
				return exitRuntime
			}
			return exitOK
		}
		if out.UpdateAvailable {
			fmt.Fprintf(stdout, "Update available: v%s -> v%s\nRun `model-buddy update` to install it.\n", displayVersion(current), out.LatestVersion)
		} else {
			fmt.Fprintf(stdout, "model-buddy v%s is up to date (latest: v%s)\n", displayVersion(current), out.LatestVersion)
		}
		return exitOK
	}

	if target == "" {
		rel, err := src.Latest(ctx)
		if err != nil {
			emitError(stdout, stderr, jsonOut, err)
			return exitRuntime
		}
		target = rel.Version
		if !update.NewerVersion(target, current) {
			return reportUpToDate(stdout, jsonOut, current, current)
		}
	} else {
		if cur := update.NormalizeVersion(current); cur == target {
			return reportUpToDate(stdout, jsonOut, current, target)
		}
		if update.VersionBefore(target, current) {
			emitError(stdout, stderr, jsonOut, fmt.Errorf("refusing to downgrade from v%s to v%s", current, target))
			return exitUsage
		}
	}

	if !yes {
		fmt.Fprintf(stdout, "Update model-buddy v%s -> v%s? [y/N]: ", displayVersion(current), target)
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
		default:
			fmt.Fprintln(stdout, "Aborted.")
			return exitOK
		}
	}

	var (
		exe string
		err error
	)
	if deps.executable != nil {
		exe, err = deps.executable()
	} else {
		exe, err = os.Executable()
	}
	if err != nil {
		emitError(stdout, stderr, jsonOut, fmt.Errorf("locate running binary: %w", err))
		return exitRuntime
	}

	res, err := update.Install(ctx, update.InstallOptions{Executable: exe, Target: target, Source: src})
	if err != nil {
		emitError(stdout, stderr, jsonOut, err)
		if errors.Is(err, update.ErrWouldDowngrade) {
			return exitUsage
		}
		return exitRuntime
	}

	out := updateResultOutput{Status: "updated", PreviousVersion: current, Version: res.Version, Path: res.Path, Method: res.Method}
	if !res.Changed {
		out.Status = "up_to_date"
	}
	if jsonOut {
		if err := writeJSON(stdout, out); err != nil {
			emitError(stdout, stderr, true, err)
			return exitRuntime
		}
		return exitOK
	}
	if !res.Changed {
		fmt.Fprintf(stdout, "model-buddy v%s is already installed at %s\n", res.Version, res.Path)
		return exitOK
	}
	fmt.Fprintf(stdout, "Updated model-buddy v%s -> v%s (%s)\n", displayVersion(current), res.Version, res.Path)
	fmt.Fprintln(stdout, "If you use the model-buddy agent plugin, update it via `claude plugin` or `agy plugin` too.")
	return exitOK
}

func displayVersion(v string) string {
	return strings.TrimPrefix(v, "v")
}

func reportUpToDate(stdout io.Writer, jsonOut bool, current, version string) int {
	if jsonOut {
		_ = writeJSON(stdout, updateResultOutput{Status: "up_to_date", PreviousVersion: current, Version: version})
		return exitOK
	}
	fmt.Fprintf(stdout, "model-buddy v%s is already up to date\n", displayVersion(current))
	return exitOK
}
