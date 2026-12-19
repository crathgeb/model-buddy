package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var (
	// ErrWouldDowngrade is returned when the on-disk binary is newer than the
	// requested target.
	ErrWouldDowngrade = errors.New("refusing to downgrade: installed binary is newer than target")
	// ErrSelfCheck is returned when the staged candidate does not report the
	// target version.
	ErrSelfCheck = errors.New("candidate binary failed version self-check")
)

// Install methods reported in InstallResult.Method.
const (
	MethodDirect   = "direct"
	MethodHomebrew = "homebrew"
)

// CommandRunner runs an external command (used for brew); tests inject fakes.
type CommandRunner func(ctx context.Context, env []string, name string, args ...string) ([]byte, error)

// VersionFunc reports the version printed by the binary at path.
type VersionFunc func(ctx context.Context, path string) (string, error)

// InstallOptions configures Install.
type InstallOptions struct {
	Executable string // running binary (symlinks are resolved)
	Target     string // MAJOR.MINOR.PATCH to install
	Source     Source // downloads the binary (unused for Homebrew)

	// KeepLock leaves the parent-directory lock held on success; the caller
	// must invoke InstallResult.Unlock (typically just before/after exec).
	KeepLock bool

	LockPoll    time.Duration
	BinaryVer   VersionFunc   // default: run "<path> version --json"
	RunCommand  CommandRunner // default: exec.CommandContext
	VerifyLimit time.Duration // per-binary version probe timeout (default 15s)
}

// InstallResult describes a completed (or no-op) install.
type InstallResult struct {
	Path    string // path to exec for the new binary
	Version string
	Method  string
	Changed bool
	// Unlock releases a lock retained by KeepLock. Always non-nil.
	Unlock func() error
}

func noUnlock() error { return nil }

// IsHomebrewPath reports whether a resolved binary path lives in a Homebrew
// Cellar for model-buddy.
func IsHomebrewPath(resolved string) bool {
	return strings.Contains(filepath.ToSlash(resolved), "/Cellar/model-buddy/")
}

// RunBinaryVersion runs "<path> version --json" and returns its version.
func RunBinaryVersion(ctx context.Context, path string) (string, error) {
	out, err := exec.CommandContext(ctx, path, "version", "--json").Output()
	if err != nil {
		return "", fmt.Errorf("run %s version --json: %w", path, err)
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &v); err != nil {
		return "", fmt.Errorf("parse version output from %s: %w", path, err)
	}
	return v.Version, nil
}

func defaultRunCommand(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func (o *InstallOptions) binVersion(ctx context.Context, path string) (string, error) {
	limit := o.VerifyLimit
	if limit <= 0 {
		limit = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	fn := o.BinaryVer
	if fn == nil {
		fn = RunBinaryVersion
	}
	return fn(ctx, path)
}

// Install replaces the running binary with Target. See package docs: direct
// installs lock the parent directory, check the on-disk version, stage a temp
// file in the same directory, self-verify the candidate and atomically rename
// it into place. Homebrew installs delegate to brew.
func Install(ctx context.Context, opts InstallOptions) (InstallResult, error) {
	target := NormalizeVersion(opts.Target)
	if target == "" {
		return InstallResult{Unlock: noUnlock}, fmt.Errorf("invalid target version %q", opts.Target)
	}
	if opts.Executable == "" {
		return InstallResult{Unlock: noUnlock}, errors.New("executable path is required")
	}
	resolved, err := filepath.EvalSymlinks(opts.Executable)
	if err != nil {
		return InstallResult{Unlock: noUnlock}, fmt.Errorf("resolve executable %s: %w", opts.Executable, err)
	}
	if IsHomebrewPath(resolved) {
		return installHomebrew(ctx, opts, target)
	}
	return installDirect(ctx, opts, resolved, target)
}

func installHomebrew(ctx context.Context, opts InstallOptions, target string) (InstallResult, error) {
	res := InstallResult{Path: opts.Executable, Version: target, Method: MethodHomebrew, Unlock: noUnlock}
	run := opts.RunCommand
	if run == nil {
		run = defaultRunCommand
	}
	noAuto := []string{"HOMEBREW_NO_AUTO_UPDATE=1"}

	if cur, err := opts.binVersion(ctx, opts.Executable); err == nil {
		if cur == target {
			return res, nil
		}
		if VersionBefore(target, cur) {
			return res, ErrWouldDowngrade
		}
	}

	if _, err := run(ctx, nil, "brew", "update"); err != nil {
		return res, fmt.Errorf("brew update: %w", err)
	}
	out, err := run(ctx, noAuto, "brew", "info", "--json=v2", "model-buddy")
	if err != nil {
		return res, fmt.Errorf("brew info: %w", err)
	}
	var info struct {
		Formulae []struct {
			Versions struct {
				Stable string `json:"stable"`
			} `json:"versions"`
		} `json:"formulae"`
	}
	if err := json.Unmarshal(out, &info); err != nil || len(info.Formulae) == 0 {
		return res, fmt.Errorf("parse brew info output: %v", err)
	}
	if got := NormalizeVersion(info.Formulae[0].Versions.Stable); got != target {
		return res, fmt.Errorf("homebrew formula provides %q, not %s; run `brew update` later or pick that version",
			info.Formulae[0].Versions.Stable, target)
	}
	if _, err := run(ctx, noAuto, "brew", "upgrade", "model-buddy"); err != nil {
		return res, fmt.Errorf("brew upgrade: %w", err)
	}
	got, err := opts.binVersion(ctx, opts.Executable)
	if err != nil {
		return res, fmt.Errorf("verify upgraded binary: %w", err)
	}
	if got != target {
		return res, fmt.Errorf("%w: upgraded binary reports %q, want %s", ErrSelfCheck, got, target)
	}
	res.Changed = true
	return res, nil
}

func installDirect(ctx context.Context, opts InstallOptions, resolved, target string) (res InstallResult, err error) {
	res = InstallResult{Path: resolved, Version: target, Method: MethodDirect, Unlock: noUnlock}
	if opts.Source == nil {
		return res, errors.New("release source is required")
	}
	dir := filepath.Dir(resolved)
	unlock, err := LockDir(ctx, dir, opts.LockPoll)
	if err != nil {
		return res, err
	}
	locked := true
	defer func() {
		if locked {
			_ = unlock()
		}
	}()

	if cur, verr := opts.binVersion(ctx, resolved); verr == nil {
		if cur == target {
			return res, nil // already installed (e.g. by another process)
		}
		if VersionBefore(target, cur) {
			return res, ErrWouldDowngrade
		}
	}

	data, err := opts.Source.Download(ctx, target)
	if err != nil {
		return res, err
	}

	tmp, err := os.CreateTemp(dir, ".model-buddy-update-*")
	if err != nil {
		return res, fmt.Errorf("stage update in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return res, fmt.Errorf("write staged binary: %w", err)
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		cleanup()
		return res, fmt.Errorf("chmod staged binary: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return res, fmt.Errorf("fsync staged binary: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return res, fmt.Errorf("close staged binary: %w", err)
	}

	got, err := opts.binVersion(ctx, tmpPath)
	if err != nil {
		cleanup()
		return res, fmt.Errorf("%w: %v", ErrSelfCheck, err)
	}
	if got != target {
		cleanup()
		return res, fmt.Errorf("%w: reports %q, want %s", ErrSelfCheck, got, target)
	}
	if err := os.Rename(tmpPath, resolved); err != nil {
		cleanup()
		return res, fmt.Errorf("replace %s: %w", resolved, err)
	}

	res.Changed = true
	if opts.KeepLock {
		locked = false
		res.Unlock = unlock
	}
	return res, nil
}
