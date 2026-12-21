package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/classifier"
	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/engine"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/quota"
	"github.com/crathgeb/model-buddy/internal/store"
	"github.com/crathgeb/model-buddy/internal/sysone"
	"github.com/crathgeb/model-buddy/internal/update"
)

const (
	exitOK       = 0
	exitRuntime  = 1
	exitUsage    = 2
	exitNoChoice = 3

	maxStdinPromptBytes = 64 * 1024 // 64 KiB cap per docs/spec.md §7.2
)

var (
	version   = "0.3.0"
	commit    = ""
	buildDate = ""

	readBuildInfo = debug.ReadBuildInfo
)

type cliDeps struct {
	paths           store.Paths
	registryFactory func(paths store.Paths, inflight *store.InflightStore, cfg *config.Config) *harness.Registry
	sysOneFactory   func(paths store.Paths) *sysone.Manager
	now             func() time.Time

	// Self-update dependencies (only used by `update` and `ui`; nil means
	// production defaults).
	releaseSource update.Source
	executable    func() (string, error)
	execFn        func(exe string, args, env []string) error
}

func defaultDeps() cliDeps {
	return cliDeps{
		paths: store.DefaultPaths(),
		registryFactory: func(paths store.Paths, inflight *store.InflightStore, cfg *config.Config) *harness.Registry {
			return harness.RegistryForConfig(paths, inflight, cfg)
		},
		sysOneFactory: func(paths store.Paths) *sysone.Manager {
			return sysone.NewManager(paths)
		},
		now: time.Now,
	}
}

func main() {
	code := runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, defaultDeps())
	os.Exit(code)
}

func runCLI(args []string, stdin io.Reader, stdout, stderr io.Writer, deps cliDeps) int {
	if len(args) == 0 {
		printUsage(stderr)
		return exitUsage
	}

	sub := args[0]
	subArgs := args[1:]

	switch sub {
	case "pick":
		return runPick(subArgs, stdin, stdout, stderr, deps)
	case "release":
		return runRelease(subArgs, stdout, stderr, deps)
	case "status":
		return runStatus(subArgs, stdout, stderr, deps)
	case "update":
		return runUpdate(subArgs, stdin, stdout, stderr, deps)
	case "ui":
		return runUI(subArgs, stdout, stderr, deps)
	case "setup":
		return runSetup(subArgs, stdout, stderr, deps)
	case "record":
		return runRecord(subArgs, stdout, stderr, deps)
	case "version":
		return runVersion(subArgs, stdout, stderr)
	case "-v", "--version":
		if len(subArgs) > 0 {
			fmt.Fprintf(stderr, "error: unexpected argument %q\n", subArgs[0])
			return exitUsage
		}
		return runVersion(nil, stdout, stderr)
	case "_refresh":
		return runInternalRefresh(subArgs, stderr, deps)
	case "_shim":
		return runInternalShim(subArgs, stdin, stderr, deps)
	case "-h", "--help", "help":
		printUsage(stdout)
		return exitOK
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", sub)
		printUsage(stderr)
		return exitUsage
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `model-buddy — smart sub-agent model & quota router

Usage:
  model-buddy pick [flags]
  model-buddy status [--refresh] [--json] [--config <path>]
  model-buddy ui [--port 4317] [--host 127.0.0.1] [--no-open] [--config <path>]
  model-buddy setup <claude-code [--uninstall] | antigravity | codex | system-one <id> [--remove] [--api-key-env <ENV>] [--endpoint <url>] [--config <path>]>
  model-buddy record --harness <id> --pool <id> [--ttl 10m] [--json]
  model-buddy release <reservation_id> [--json]
  model-buddy update [--check] [--yes|-y] [--version <X.Y.Z>] [--json]
  model-buddy version [--json]`)
}

type versionOutput struct {
	Version   string `json:"version"`
	Commit    string `json:"commit,omitempty"`
	BuildDate string `json:"build_date,omitempty"`
}

func currentVersionInfo() versionOutput {
	v := strings.TrimSpace(version)
	if v == "" {
		v = "dev"
	}
	c := strings.TrimSpace(commit)
	if c == "" && readBuildInfo != nil {
		if info, ok := readBuildInfo(); ok && info != nil {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" {
					rev := strings.TrimSpace(s.Value)
					if len(rev) > 7 {
						rev = rev[:7]
					}
					c = rev
					break
				}
			}
		}
	}
	return versionOutput{
		Version:   v,
		Commit:    c,
		BuildDate: strings.TrimSpace(buildDate),
	}
}

func runVersion(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var jsonOut bool
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 {
		emitError(stdout, stderr, jsonOut, fmt.Errorf("unexpected argument %q", fs.Arg(0)))
		return exitUsage
	}

	info := currentVersionInfo()
	if jsonOut {
		if err := writeJSON(stdout, info); err != nil {
			emitError(stdout, stderr, true, err)
			return exitRuntime
		}
		return exitOK
	}

	if info.Commit != "" {
		fmt.Fprintf(stdout, "model-buddy %s (%s)\n", info.Version, info.Commit)
	} else {
		fmt.Fprintf(stdout, "model-buddy %s\n", info.Version)
	}
	return exitOK
}

type stringListFlag []string

func (s *stringListFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringListFlag) Set(val string) error {
	*s = append(*s, val)
	return nil
}

func emitError(stdout, stderr io.Writer, jsonOut bool, err error) {
	fmt.Fprintf(stderr, "error: %v\n", err)
	if jsonOut {
		_ = writeJSON(stdout, map[string]string{"error": err.Error()})
	}
}

func configLoadExitCode(err error) int {
	if config.IsReadError(err) {
		return exitRuntime
	}
	return exitUsage
}

func runPick(args []string, stdin io.Reader, stdout, stderr io.Writer, deps cliDeps) int {
	fs := flag.NewFlagSet("pick", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		laneFlag    string
		promptFlag  string
		tagsFlag    stringListFlag
		harnessFlag stringListFlag
		excludeFlag stringListFlag
		critical    bool
		reserve     bool
		ttlFlag     string
		fresh       bool
		formatFlag  string
		jsonFlag    bool
		configPath  string
	)

	fs.StringVar(&laneFlag, "lane", "", "explicit routing lane ID")
	fs.StringVar(&promptFlag, "prompt", "", "task description (or '-' to read from stdin, capped at 64 KiB)")
	fs.Var(&tagsFlag, "tags", "comma-separated explicit task tags (repeatable)")
	fs.Var(&harnessFlag, "harness", "allowlist harness ID (repeatable)")
	fs.Var(&excludeFlag, "exclude", "exclude harness or harness:model (repeatable)")
	fs.BoolVar(&critical, "critical", false, "allow consuming reserved quota headroom")
	fs.BoolVar(&reserve, "reserve", false, "record a short-TTL in-flight reservation")
	fs.StringVar(&ttlFlag, "ttl", "", "override reservation TTL duration (e.g. 5m)")
	fs.BoolVar(&fresh, "fresh", false, "bypass SWR cache and perform synchronous quota refresh")
	fs.StringVar(&formatFlag, "format", "", "output format: json | text | env | flags")
	fs.BoolVar(&jsonFlag, "json", false, "shorthand for --format json")
	fs.StringVar(&configPath, "config", "", "path to config.yaml")

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	// Resolve --format vs --json conflict.
	formatExplicit := formatFlag != ""
	if jsonFlag && formatExplicit && formatFlag != "json" {
		fmt.Fprintf(stderr, "error: conflicting flags --json and --format %s\n", formatFlag)
		return exitUsage
	}
	outputFormat := "text"
	if formatExplicit {
		outputFormat = formatFlag
	} else if jsonFlag {
		outputFormat = "json"
	}
	switch outputFormat {
	case "json", "text", "env", "flags":
	default:
		fmt.Fprintf(stderr, "error: invalid --format %q (must be json, text, env, or flags)\n", outputFormat)
		return exitUsage
	}
	isJSON := outputFormat == "json"

	var ttl time.Duration
	if ttlFlag != "" {
		d, err := time.ParseDuration(ttlFlag)
		if err != nil || d <= 0 {
			emitError(stdout, stderr, isJSON, fmt.Errorf("invalid --ttl %q (must be a positive duration)", ttlFlag))
			return exitUsage
		}
		ttl = d
	}

	if configPath == "" {
		configPath = deps.paths.ConfigFile()
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		emitError(stdout, stderr, isJSON, err)
		return configLoadExitCode(err)
	}

	// Handle stdin prompt when --prompt -.
	var extraWarnings []string
	prompt := promptFlag
	if promptFlag == "-" {
		limited := io.LimitReader(stdin, maxStdinPromptBytes+1)
		raw, rErr := io.ReadAll(limited)
		if rErr != nil {
			emitError(stdout, stderr, isJSON, fmt.Errorf("read stdin prompt: %w", rErr))
			return exitRuntime
		}
		if len(raw) > maxStdinPromptBytes {
			raw = raw[:maxStdinPromptBytes]
			extraWarnings = append(extraWarnings, fmt.Sprintf("stdin prompt exceeded 64 KiB cap; truncated to %d bytes", maxStdinPromptBytes))
		}
		prompt = string(raw)
	}

	// Split comma-separated --tags values.
	var explicitTags []string
	for _, raw := range tagsFlag {
		for _, part := range strings.Split(raw, ",") {
			if t := strings.TrimSpace(part); t != "" {
				explicitTags = append(explicitTags, t)
			}
		}
	}

	inflight := store.NewInflightStore(deps.paths)
	inflight.Now = deps.now
	reg := deps.registryFactory(deps.paths, inflight, cfg)

	eng := engine.New(cfg, deps.paths, reg, inflight)
	eng.Now = deps.now

	res, err := eng.Pick(context.Background(), engine.PickRequest{
		Prompt:        prompt,
		ExplicitLane:  laneFlag,
		ExplicitTags:  explicitTags,
		HarnessFilter: harnessFlag,
		ExcludeFilter: excludeFlag,
		Critical:      critical,
		Reserve:       reserve,
		TTL:           ttl,
		Fresh:         fresh,
		ExtraWarnings: extraWarnings,
	})
	if err != nil {
		emitError(stdout, stderr, isJSON, err)
		switch {
		case errors.Is(err, classifier.ErrUnknownLane), errors.Is(err, engine.ErrUnknownHarness):
			return exitUsage
		case errors.Is(err, engine.ErrNoEligibleFallback):
			return exitNoChoice
		default:
			return exitRuntime
		}
	}

	if err := formatPickOutput(stdout, res, outputFormat); err != nil {
		emitError(stdout, stderr, isJSON, err)
		return exitRuntime
	}
	return exitOK
}

func runRelease(args []string, stdout, stderr io.Writer, deps cliDeps) int {
	// Support both `release <id> --json` and `release --json <id>`.
	var jsonOut bool
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--json" || a == "-json":
			jsonOut = true
		case a == "--json=true":
			jsonOut = true
		case a == "--json=false":
			jsonOut = false
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", a)
			return exitUsage
		default:
			positional = append(positional, a)
		}
	}

	if len(positional) != 1 || strings.TrimSpace(positional[0]) == "" {
		err := errors.New("usage: model-buddy release <reservation_id> [--json]")
		emitError(stdout, stderr, jsonOut, err)
		return exitUsage
	}

	resID := strings.TrimSpace(positional[0])
	inflight := store.NewInflightStore(deps.paths)
	inflight.Now = deps.now

	removed, err := inflight.Release(resID)
	if err != nil {
		emitError(stdout, stderr, jsonOut, err)
		return exitRuntime
	}

	if jsonOut {
		_ = writeJSON(stdout, map[string]any{
			"reservation_id": resID,
			"released":       removed,
		})
	} else if removed {
		fmt.Fprintf(stdout, "Released reservation %s\n", resID)
	} else {
		fmt.Fprintf(stdout, "Reservation %s not active (already released or expired)\n", resID)
	}
	return exitOK
}

type statusOutput struct {
	ConfigPath     string              `json:"config_path"`
	QuotaPolicy    string              `json:"quota_policy"`
	ClassifierMode string              `json:"classifier_mode"`
	InflightCount  int                 `json:"inflight_count"`
	Lanes          []statusLaneView    `json:"lanes"`
	Harnesses      []statusHarnessView `json:"harnesses"`
	Warnings       []string            `json:"warnings"`
}

type statusLaneView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type statusHarnessView struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Enabled      bool              `json:"enabled"`
	SourceLabel  string            `json:"source_label"`
	DiscoveryCmd string            `json:"discovery_cmd"`
	ModelCount   int               `json:"model_count"`
	ModelsStale  bool              `json:"models_stale"`
	Pools        []quota.PoolState `json:"pools"`
	Warnings     []string          `json:"warnings"`
}

func runStatus(args []string, stdout, stderr io.Writer, deps cliDeps) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		refresh    bool
		jsonOut    bool
		configPath string
	)
	fs.BoolVar(&refresh, "refresh", false, "bypass caches and synchronously refresh models and quota")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.StringVar(&configPath, "config", "", "path to config.yaml")

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	if configPath == "" {
		configPath = deps.paths.ConfigFile()
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		emitError(stdout, stderr, jsonOut, err)
		return configLoadExitCode(err)
	}

	now := deps.now().UTC()
	inflight := store.NewInflightStore(deps.paths)
	inflight.Now = deps.now
	activeRes, err := inflight.Active()
	if err != nil {
		emitError(stdout, stderr, jsonOut, err)
		return exitRuntime
	}

	reg := deps.registryFactory(deps.paths, inflight, cfg)
	ctx := context.Background()

	fetchMode := harness.QuotaModeSWR
	if refresh {
		fetchMode = harness.QuotaModeFresh
	}

	out := statusOutput{
		ConfigPath:     configPath,
		QuotaPolicy:    cfg.QuotaPolicy,
		ClassifierMode: cfg.Classifier.Mode,
		InflightCount:  len(activeRes),
		Lanes:          make([]statusLaneView, 0, len(cfg.Lanes)),
		Harnesses:      make([]statusHarnessView, 0),
		Warnings:       make([]string, 0),
	}
	for _, l := range cfg.Lanes {
		out.Lanes = append(out.Lanes, statusLaneView{ID: l.ID, Name: l.Name})
	}

	catalogs := make(map[string][]harness.ModelSpec)
	starterCatalogs := make(map[string]harness.Catalog)

	for _, adapter := range reg.All() {
		hID := adapter.ID()
		enabled := cfg.HarnessEnabled(hID)

		hv := statusHarnessView{
			ID:           hID,
			Name:         adapter.DisplayName(),
			Enabled:      enabled,
			SourceLabel:  adapter.SourceLabel(),
			DiscoveryCmd: adapter.DiscoveryCmd(),
			Pools:        make([]quota.PoolState, 0),
			Warnings:     make([]string, 0),
		}

		// Load or refresh model catalog.
		mode := harness.CatalogCached
		if enabled {
			mode = harness.CatalogAuto
			if refresh {
				mode = harness.CatalogRefresh
			}
		}
		cat := harness.ResolveCatalog(ctx, deps.paths, adapter, mode, now)
		hv.ModelCount = len(cat.Models)
		hv.ModelsStale = cat.Stale
		hv.Warnings = append(hv.Warnings, cat.Warnings...)
		if enabled {
			starterCatalogs[hID] = cat
		}
		if cat.Complete {
			catalogs[hID] = cat.Models
		}

		// Fetch quota snapshots.
		if enabled {
			var snaps []harness.PoolSnapshot
			if swrAdapter, ok := adapter.(harness.SWRQuotaAdapter); ok {
				qRes, qErr := swrAdapter.FetchQuotaWithMode(ctx, fetchMode)
				if qErr != nil {
					hv.Warnings = append(hv.Warnings, fmt.Sprintf("%s quota fetch error: %v", hID, qErr))
				} else {
					snaps = qRes.Snapshots
					hv.Warnings = append(hv.Warnings, qRes.Warnings...)
				}
			} else {
				var qErr error
				snaps, qErr = adapter.FetchQuota(ctx)
				if qErr != nil {
					hv.Warnings = append(hv.Warnings, fmt.Sprintf("%s quota fetch error: %v", hID, qErr))
				}
			}

			for _, s := range snaps {
				hv.Pools = append(hv.Pools, quota.Evaluate(s, now, activeRes))
			}
		}

		out.Warnings = append(out.Warnings, hv.Warnings...)
		out.Harnesses = append(out.Harnesses, hv)
	}

	// Run live-catalog model drift check across all configured lane fallbacks.
	driftWarnings := engine.CheckCatalogDrift(cfg, catalogs)
	out.Warnings = append(out.Warnings, driftWarnings...)

	// Lanes without saved models run on starter fallbacks, or not at all.
	filled, _ := engine.FillStarterLanes(cfg, engine.EnabledHarnesses(cfg, reg), starterCatalogs)
	for i, lane := range cfg.Lanes {
		if len(lane.Fallbacks) > 0 {
			continue
		}
		if len(filled.Lanes[i].Fallbacks) > 0 {
			out.Warnings = append(out.Warnings, engine.StarterWarning(lane.ID))
		} else {
			out.Warnings = append(out.Warnings, fmt.Sprintf("lane %q has no models: none are saved and none could be discovered", lane.ID))
		}
	}

	if jsonOut {
		if err := writeJSON(stdout, out); err != nil {
			emitError(stdout, stderr, true, err)
			return exitRuntime
		}
		return exitOK
	}

	// Human-readable output.
	fmt.Fprintf(stdout, "Policy: %s | Classifier: %s | Active in-flight: %d\n", out.QuotaPolicy, out.ClassifierMode, out.InflightCount)
	if len(out.Lanes) > 0 {
		parts := make([]string, 0, len(out.Lanes))
		for _, l := range out.Lanes {
			parts = append(parts, fmt.Sprintf("%s (%s)", l.ID, l.Name))
		}
		fmt.Fprintf(stdout, "Lanes: %s\n", strings.Join(parts, ", "))
	}
	for _, hv := range out.Harnesses {
		state := "enabled"
		if !hv.Enabled {
			state = "disabled"
		}
		staleModels := ""
		if hv.ModelsStale {
			staleModels = " [stale]"
		}
		fmt.Fprintf(stdout, "\n%s (%s) [%s] — %d models%s\n", hv.Name, hv.ID, state, hv.ModelCount, staleModels)
		for _, p := range hv.Pools {
			staleMark := ""
			if p.Stale {
				staleMark = " [stale]"
			}
			fmt.Fprintf(stdout, "  - %s (%s): weekly %.1f%% (eff %.1f%%), 5h %.1f%%, %.1fd left, pace %.2fx → %s (%s), in-flight %d%s\n",
				p.PoolLabel, p.PoolID, p.WeeklyUsedPct, p.EffectiveWeekly, p.EffectiveBurst5h, p.DaysLeft, p.Pace, p.Level, p.Label, p.InFlightCount, staleMark)
		}
	}
	if len(out.Warnings) > 0 {
		fmt.Fprintln(stdout, "\nWarnings:")
		for _, w := range out.Warnings {
			fmt.Fprintf(stdout, "  ! %s\n", w)
		}
	}
	return exitOK
}

func runSetup(args []string, stdout, stderr io.Writer, deps cliDeps) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "error: usage: model-buddy setup <claude-code [--uninstall] | antigravity | codex | system-one <id> [--remove]>")
		return exitUsage
	}

	target := args[0]
	targetArgs := args[1:]

	switch target {
	case "claude-code":
		fs := flag.NewFlagSet("setup claude-code", flag.ContinueOnError)
		fs.SetOutput(stderr)
		var (
			uninstall    bool
			jsonOut      bool
			settingsPath string
		)
		fs.BoolVar(&uninstall, "uninstall", false, "restore original Claude Code statusLine and remove shim")
		fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
		fs.StringVar(&settingsPath, "settings", "", "override path to ~/.claude/settings.json")
		if err := fs.Parse(targetArgs); err != nil {
			return exitUsage
		}

		inflight := store.NewInflightStore(deps.paths)
		inflight.Now = deps.now
		cc := harness.NewClaudeCodeAdapter(deps.paths, inflight)
		cc.Now = deps.now
		if settingsPath != "" {
			cc.ClaudeSettingsPath = settingsPath
		}

		res, err := cc.SetupStatusline(uninstall)
		if err != nil {
			emitError(stdout, stderr, jsonOut, err)
			return exitRuntime
		}

		if jsonOut {
			_ = writeJSON(stdout, res)
		} else {
			switch res.Action {
			case "installed":
				fmt.Fprintf(stdout, "Installed Claude Code statusLine shim at %s\n", res.ShimPath)
				if res.ChainedUpstream != "" {
					fmt.Fprintf(stdout, "Chained existing statusLine command: %s\n", res.ChainedUpstream)
				}
				if res.BackupPath != "" {
					fmt.Fprintf(stdout, "Backed up original settings to %s\n", res.BackupPath)
				}
			case "already_installed":
				fmt.Fprintf(stdout, "Claude Code statusLine shim already installed (updated %s)\n", res.ShimPath)
			case "uninstalled":
				fmt.Fprintf(stdout, "Uninstalled Claude Code statusLine shim from %s\n", res.SettingsPath)
				if res.RestoredUpstream != "" {
					fmt.Fprintf(stdout, "Restored original statusLine command: %s\n", res.RestoredUpstream)
				}
			}
		}
		return exitOK

	case "antigravity":
		fs := flag.NewFlagSet("setup antigravity", flag.ContinueOnError)
		fs.SetOutput(stderr)
		var jsonOut bool
		fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
		if err := fs.Parse(targetArgs); err != nil {
			return exitUsage
		}

		inflight := store.NewInflightStore(deps.paths)
		inflight.Now = deps.now
		reg := deps.registryFactory(deps.paths, inflight, nil)
		adapter, ok := reg.Get(harness.AgyHarnessID)
		if !ok {
			emitError(stdout, stderr, jsonOut, errors.New("antigravity adapter not registered"))
			return exitRuntime
		}

		ctx := context.Background()
		snaps, qErr := adapter.FetchQuota(ctx)
		if qErr != nil {
			emitError(stdout, stderr, jsonOut, fmt.Errorf("verify antigravity usage: %w", qErr))
			return exitRuntime
		}
		models, pools, mErr := adapter.DiscoverModels(ctx)
		if mErr != nil {
			emitError(stdout, stderr, jsonOut, fmt.Errorf("verify antigravity models: %w", mErr))
			return exitRuntime
		}

		if jsonOut {
			_ = writeJSON(stdout, map[string]any{
				"harness":     harness.AgyHarnessID,
				"ok":          true,
				"model_count": len(models),
				"pools":       pools,
				"snapshots":   snaps,
			})
		} else {
			fmt.Fprintf(stdout, "Verified Antigravity CLI: discovered %d models across %d quota pools.\n", len(models), len(snaps))
		}
		return exitOK

	case "codex":
		fs := flag.NewFlagSet("setup codex", flag.ContinueOnError)
		fs.SetOutput(stderr)
		var jsonOut bool
		fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
		if err := fs.Parse(targetArgs); err != nil {
			return exitUsage
		}

		inflight := store.NewInflightStore(deps.paths)
		inflight.Now = deps.now
		reg := deps.registryFactory(deps.paths, inflight, nil)
		adapter, ok := reg.Get(harness.CodexHarnessID)
		if !ok {
			emitError(stdout, stderr, jsonOut, errors.New("codex adapter not registered"))
			return exitRuntime
		}

		ctx := context.Background()
		snaps, qErr := adapter.FetchQuota(ctx)
		if qErr != nil {
			emitError(stdout, stderr, jsonOut, fmt.Errorf("verify codex usage: %w", qErr))
			return exitRuntime
		}
		models, pools, mErr := adapter.DiscoverModels(ctx)
		if mErr != nil {
			emitError(stdout, stderr, jsonOut, fmt.Errorf("verify codex models: %w", mErr))
			return exitRuntime
		}

		if jsonOut {
			_ = writeJSON(stdout, map[string]any{
				"harness":     harness.CodexHarnessID,
				"ok":          true,
				"model_count": len(models),
				"pools":       pools,
				"snapshots":   snaps,
			})
		} else {
			fmt.Fprintf(stdout, "Verified Codex CLI: discovered %d models across %d quota pools.\n", len(models), len(snaps))
		}
		return exitOK

	case "system-one":
		return runSetupSystemOne(targetArgs, stdout, stderr, deps)

	default:
		fmt.Fprintf(stderr, "error: unknown setup target %q (expected claude-code, antigravity, codex, or system-one)\n", target)
		return exitUsage
	}
}

func runSetupSystemOne(args []string, stdout, stderr io.Writer, deps cliDeps) int {
	reordered := reorderFlagsBeforePositionals(args, map[string]bool{
		"--api-key-env": true,
		"-api-key-env":  true,
		"--endpoint":    true,
		"-endpoint":     true,
		"--config":      true,
		"-config":       true,
	})

	fs := flag.NewFlagSet("setup system-one", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		removeFlag bool
		startFlag  bool
		apiKeyEnv  string
		endpoint   string
		configPath string
		jsonOut    bool
	)
	fs.BoolVar(&removeFlag, "remove", false, "remove installed System One model files")
	fs.BoolVar(&startFlag, "start", false, "start an installed stopped System One daemon")
	fs.StringVar(&apiKeyEnv, "api-key-env", "", "environment variable name for API key (hosted jev-api)")
	fs.StringVar(&endpoint, "endpoint", "", "override System One /v1/systemone endpoint URL")
	fs.StringVar(&configPath, "config", "", "path to config.yaml")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")

	if err := fs.Parse(reordered); err != nil {
		return exitUsage
	}

	positional := fs.Args()
	if len(positional) != 1 || strings.TrimSpace(positional[0]) == "" {
		emitError(stdout, stderr, jsonOut, errors.New("usage: model-buddy setup system-one <id> [--remove | --start] [--api-key-env <ENV>] [--endpoint <url>] [--config <path>] [--json]"))
		return exitUsage
	}
	modelID := strings.TrimSpace(positional[0])

	if configPath == "" {
		configPath = deps.paths.ConfigFile()
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		emitError(stdout, stderr, jsonOut, err)
		return configLoadExitCode(err)
	}

	var mgr *sysone.Manager
	if deps.sysOneFactory != nil {
		mgr = deps.sysOneFactory(deps.paths)
	} else {
		mgr = sysone.NewManager(deps.paths)
	}
	mgr.Now = deps.now
	ctx, cancel := context.WithTimeout(context.Background(), sysone.DefaultInstallTimeout)
	defer cancel()

	if startFlag {
		if err := mgr.EnsureStarted(ctx, modelID); err != nil {
			emitError(stdout, stderr, jsonOut, err)
			if errors.Is(err, sysone.ErrUnknownModel) || errors.Is(err, sysone.ErrNotInstalled) {
				return exitUsage
			}
			return exitRuntime
		}
		status := mgr.Status(ctx, cfg.Classifier.SystemOne)
		if jsonOut {
			_ = writeJSON(stdout, map[string]any{
				"action":      "started",
				"model":       modelID,
				"config_path": configPath,
				"status":      status,
			})
		} else {
			fmt.Fprintf(stdout, "Started System One model %q\n", modelID)
		}
		return exitOK
	}

	if removeFlag {
		wasInstalled, err := mgr.Remove(modelID)
		if err != nil {
			emitError(stdout, stderr, jsonOut, err)
			if errors.Is(err, sysone.ErrUnknownModel) {
				return exitUsage
			}
			return exitRuntime
		}

		if cfg.Classifier.SystemOne.ActiveModel == modelID {
			cfg.Classifier.SystemOne.ActiveModel = ""
			cfg.Classifier.SystemOne.Endpoint = ""
			if err := config.Save(configPath, cfg); err != nil {
				emitError(stdout, stderr, jsonOut, err)
				return exitRuntime
			}
		}

		status := mgr.Status(ctx, cfg.Classifier.SystemOne)
		if jsonOut {
			_ = writeJSON(stdout, map[string]any{
				"action":      "removed",
				"model":       modelID,
				"removed":     wasInstalled,
				"config_path": configPath,
				"status":      status,
			})
		} else if wasInstalled {
			fmt.Fprintf(stdout, "Removed System One model %q\n", modelID)
		} else {
			fmt.Fprintf(stdout, "System One model %q was not installed\n", modelID)
		}
		return exitOK
	}

	manifest, err := mgr.Install(ctx, modelID, sysone.InstallOptions{
		APIKeyEnv: apiKeyEnv,
		Endpoint:  endpoint,
	})
	if err != nil {
		emitError(stdout, stderr, jsonOut, err)
		if errors.Is(err, sysone.ErrUnknownModel) || errors.Is(err, sysone.ErrInvalidInput) {
			return exitUsage
		}
		return exitRuntime
	}

	cfg.Classifier.SystemOne.ActiveModel = manifest.ID
	cfg.Classifier.SystemOne.Endpoint = manifest.Endpoint
	if manifest.APIKeyEnv != "" {
		cfg.Classifier.SystemOne.APIKeyEnv = manifest.APIKeyEnv
	}
	if !manifest.Hosted && cfg.Classifier.SystemOne.TimeoutMS < config.DefaultSystemOneTimeoutMS {
		cfg.Classifier.SystemOne.TimeoutMS = config.DefaultSystemOneTimeoutMS
	}
	if err := config.Save(configPath, cfg); err != nil {
		emitError(stdout, stderr, jsonOut, err)
		return exitRuntime
	}

	status := mgr.Status(ctx, cfg.Classifier.SystemOne)
	if jsonOut {
		_ = writeJSON(stdout, map[string]any{
			"action":      "installed",
			"model":       manifest.ID,
			"endpoint":    manifest.Endpoint,
			"api_key_env": manifest.APIKeyEnv,
			"config_path": configPath,
			"manifest":    manifest,
			"status":      status,
		})
	} else {
		fmt.Fprintf(stdout, "Installed System One model %s (%s)\n", manifest.Name, manifest.Endpoint)
		if manifest.APIKeyEnv != "" {
			fmt.Fprintf(stdout, "API key environment variable: %s\n", manifest.APIKeyEnv)
		}
	}
	return exitOK
}

// reorderFlagsBeforePositionals allows flags to appear after positional arguments
// (e.g. `setup system-one kev --remove --json`) while preserving Go flag parsing.
func reorderFlagsBeforePositionals(args []string, valueFlags map[string]bool) []string {
	flags := make([]string, 0, len(args))
	pos := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && valueFlags[a] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

func runRecord(args []string, stdout, stderr io.Writer, deps cliDeps) int {
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		harnessID string
		poolID    string
		ttlFlag   string
		jsonOut   bool
	)
	fs.StringVar(&harnessID, "harness", "", "harness ID (required)")
	fs.StringVar(&poolID, "pool", "", "quota pool ID (required)")
	fs.StringVar(&ttlFlag, "ttl", "10m", "reservation TTL duration (default 10m)")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	harnessID = strings.TrimSpace(harnessID)
	poolID = strings.TrimSpace(poolID)
	if harnessID == "" || poolID == "" {
		emitError(stdout, stderr, jsonOut, errors.New("both --harness and --pool are required"))
		return exitUsage
	}

	ttl, err := time.ParseDuration(ttlFlag)
	if err != nil || ttl <= 0 {
		emitError(stdout, stderr, jsonOut, fmt.Errorf("invalid --ttl %q (must be a positive duration)", ttlFlag))
		return exitUsage
	}

	inflight := store.NewInflightStore(deps.paths)
	inflight.Now = deps.now

	res, err := inflight.Add(harnessID, poolID, ttl)
	if err != nil {
		emitError(stdout, stderr, jsonOut, err)
		return exitRuntime
	}

	if jsonOut {
		_ = writeJSON(stdout, map[string]any{
			"reservation_id": res.ID,
			"id":             res.ID,
			"harness":        res.Harness,
			"pool":           res.Pool,
			"created_at":     res.CreatedAt,
			"expires_at":     res.ExpiresAt,
		})
	} else {
		fmt.Fprintln(stdout, res.ID)
	}
	return exitOK
}

func runInternalRefresh(args []string, stderr io.Writer, deps cliDeps) int {
	fs := flag.NewFlagSet("_refresh", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var harnessID string
	fs.StringVar(&harnessID, "harness", "", "harness ID to refresh")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	harnessID = strings.TrimSpace(harnessID)
	if harnessID == "" {
		fmt.Fprintln(stderr, "error: --harness is required")
		return exitUsage
	}

	release, acquired, err := store.TryFileLock(deps.paths.RefreshLockFile(harnessID))
	if err != nil {
		fmt.Fprintf(stderr, "error: acquire refresh lock: %v\n", err)
		return exitRuntime
	}
	if !acquired {
		// Another _refresh is already running for this harness; deduplicate cleanly.
		return exitOK
	}
	defer func() {
		_ = release()
	}()

	inflight := store.NewInflightStore(deps.paths)
	inflight.Now = deps.now
	reg := deps.registryFactory(deps.paths, inflight, nil)

	adapter, ok := reg.Get(harnessID)
	if !ok {
		fmt.Fprintf(stderr, "error: unknown harness %q\n", harnessID)
		return exitUsage
	}

	ctx := context.Background()
	_, err = adapter.FetchQuota(ctx)
	// Also renew the model catalog when it is old.
	for _, w := range harness.ResolveCatalog(ctx, deps.paths, adapter, harness.CatalogAuto, deps.now().UTC()).Warnings {
		fmt.Fprintf(stderr, "warning: %s\n", w)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: refresh %s quota: %v\n", harnessID, err)
		return exitRuntime
	}
	return exitOK
}

func runInternalShim(args []string, stdin io.Reader, stderr io.Writer, deps cliDeps) int {
	if len(args) != 1 || args[0] != "claude-statusline" {
		fmt.Fprintln(stderr, "error: usage: model-buddy _shim claude-statusline")
		return exitUsage
	}

	data, err := io.ReadAll(io.LimitReader(stdin, 1024*1024))
	if err != nil {
		fmt.Fprintf(stderr, "error: read stdin: %v\n", err)
		return exitRuntime
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return exitOK
	}

	inflight := store.NewInflightStore(deps.paths)
	inflight.Now = deps.now
	cc := harness.NewClaudeCodeAdapter(deps.paths, inflight)
	cc.Now = deps.now

	if err := cc.IngestStatusline(data); err != nil {
		fmt.Fprintf(stderr, "error: ingest claude statusline: %v\n", err)
		return exitRuntime
	}
	return exitOK
}
