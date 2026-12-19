package sysone

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/store"
)

const (
	ModelLayaONNX = "laya-onnx"
	ModelKev      = "kev"
	ModelOpenJev  = "openjev"
	ModelJevAPI   = "jev-api"

	DefaultAPIKeyEnv          = "TYPESAFE_API_KEY"
	DefaultHealthTimeout      = 400 * time.Millisecond
	DefaultInstallTimeout     = 15 * time.Minute
	DefaultHealthPollInterval = 250 * time.Millisecond

	defaultLayaPort    = 8786
	defaultKevPort     = 8009
	defaultOpenJevPort = 8788

	maxArtifactBytes = 1 << 30 // 1 GiB safety cap
	maxLogTailBytes  = 4096
	maxLogTailLines  = 25
)

var (
	// ErrUnknownModel indicates a System One model ID is not in the catalog.
	ErrUnknownModel = errors.New("unknown system-one model")
	// ErrInvalidInput indicates invalid endpoint, env var name, or install option.
	ErrInvalidInput = errors.New("invalid system-one configuration")
	// ErrChecksumMismatch indicates a downloaded or local file failed SHA-256 verification.
	ErrChecksumMismatch = errors.New("sha256 checksum mismatch")
	// ErrNotInstalled indicates an operation requires an installed System One model.
	ErrNotInstalled = errors.New("system-one model not installed")

	envVarPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// CatalogEntry describes one of the 4 System One catalog models.
type CatalogEntry struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Badge            string `json:"badge"`
	Runtime          string `json:"runtime"`
	Size             string `json:"size"`
	Latency          string `json:"latency"`
	DefaultEndpoint  string `json:"default_endpoint"`
	DefaultAPIKeyEnv string `json:"default_api_key_env,omitempty"`
	Hosted           bool   `json:"hosted"`
}

var catalogEntries = []CatalogEntry{
	{
		ID:              ModelLayaONNX,
		Name:            "Laya (ONNX)",
		Badge:           "Recommended",
		Runtime:         "receptron/laya-onnx · Local ONNX (Node, no Python)",
		Size:            "~1.7 GB",
		Latency:         "~60ms · $0",
		DefaultEndpoint: "http://127.0.0.1:8786/v1/systemone",
		Hosted:          false,
	},
	{
		ID:              ModelKev,
		Name:            "Kev (Qwen3.5 System One)",
		Badge:           "High accuracy",
		Runtime:         "jaredpalmer/kev · Local Qwen3.5 (uv)",
		Size:            "~1.6 GB",
		Latency:         "~90ms · $0",
		DefaultEndpoint: "http://127.0.0.1:8009/v1/systemone",
		Hosted:          false,
	},
	{
		ID:              ModelOpenJev,
		Name:            "OpenJev",
		Badge:           "Open weights",
		Runtime:         "ejhshen/OpenJev · CUDA Python (Qwen3.5-4B)",
		Size:            "~8 GB",
		Latency:         "~110ms · $0",
		DefaultEndpoint: "http://127.0.0.1:8788/v1/systemone",
		Hosted:          false,
	},
	{
		ID:               ModelJevAPI,
		Name:             "Hosted Jev API (TypeSafe AI)",
		Badge:            "No download",
		Runtime:          "TypeSafe AI · Hosted /v1/systemone API",
		Size:             "0 MB",
		Latency:          "~150ms · API $",
		DefaultEndpoint:  "https://api.typesafe.ai/v1/systemone",
		DefaultAPIKeyEnv: DefaultAPIKeyEnv,
		Hosted:           true,
	},
}

// Catalog returns a copy of all 4 System One catalog entries in display order.
func Catalog() []CatalogEntry {
	out := make([]CatalogEntry, len(catalogEntries))
	copy(out, catalogEntries)
	return out
}

// CatalogByID looks up a catalog entry by ID.
func CatalogByID(id string) (CatalogEntry, bool) {
	id = strings.TrimSpace(id)
	for _, entry := range catalogEntries {
		if entry.ID == id {
			return entry, true
		}
	}
	return CatalogEntry{}, false
}

// ArtifactSpec describes a downloadable artifact with an expected SHA-256 digest.
type ArtifactSpec struct {
	Name   string
	URL    string
	SHA256 string
	Perm   os.FileMode
}

// ArtifactRecord records a verified installed file and its SHA-256 digest.
type ArtifactRecord struct {
	Name   string `json:"name"`
	URL    string `json:"url,omitempty"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// InstallManifest is persisted atomically at ~/.local/state/model-buddy/system-one/<id>/manifest.json.
type InstallManifest struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Runtime     string           `json:"runtime"`
	Endpoint    string           `json:"endpoint"`
	APIKeyEnv   string           `json:"api_key_env,omitempty"`
	Hosted      bool             `json:"hosted"`
	RunnerPath  string           `json:"runner_path,omitempty"`
	PIDFile     string           `json:"pid_file,omitempty"`
	LogFile     string           `json:"log_file,omitempty"`
	StartScript string           `json:"start_script,omitempty"`
	StopScript  string           `json:"stop_script,omitempty"`
	Artifacts   []ArtifactRecord `json:"artifacts,omitempty"`
	InstalledAt time.Time        `json:"installed_at"`
}

// InstallOptions customizes an Install() call.
type InstallOptions struct {
	APIKeyEnv  string
	Endpoint   string
	RunnerPath string
	Artifacts  []ArtifactSpec
}

// ModelStatus is the per-model status view returned by GET /api/system-one.
type ModelStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Badge     string `json:"badge"`
	Runtime   string `json:"runtime"`
	Size      string `json:"size"`
	Latency   string `json:"latency"`
	Installed bool   `json:"installed"`
	Active    bool   `json:"active"`
	Healthy   bool   `json:"healthy"`
	Endpoint  string `json:"endpoint,omitempty"`
	APIKeyEnv string `json:"api_key_env,omitempty"`
}

// StatusSnapshot is the aggregate status payload returned by GET /api/system-one.
type StatusSnapshot struct {
	Active string        `json:"active"`
	Models []ModelStatus `json:"models"`
}

// CommandRunner executes an external command in dir (if non-empty) with extra env vars.
type CommandRunner func(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error)

// LookPathFunc resolves an executable on PATH.
type LookPathFunc func(file string) (string, error)

// DaemonHandle represents a launched background daemon process.
type DaemonHandle struct {
	PID    int
	Exited <-chan error // optional; closed when process exits
}

// StartDaemonFunc starts a detached local server script writing logs to logPath.
type StartDaemonFunc func(dir, scriptPath, logPath string, env []string) (DaemonHandle, error)

// Manager manages System One installation, daemon lifecycle, checksum verification,
// removal, and honest health checks.
type Manager struct {
	Paths                store.Paths
	HTTPClient           *http.Client
	Now                  func() time.Time
	HealthTimeout        time.Duration
	InstallHealthTimeout time.Duration
	HealthPollInterval   time.Duration
	Getenv               func(string) string
	GOOS                 string
	ExecCmd              CommandRunner
	LookPath             LookPathFunc
	StartDaemon          StartDaemonFunc
	ProcessAlive         func(pid int) bool
	StopProcess          func(pid int) error
	ProbeEndpoint        func(ctx context.Context, endpoint string) bool
}

// NewManager creates a Manager backed by paths.
func NewManager(paths store.Paths) *Manager {
	if paths.ConfigDir == "" && paths.StateDir == "" {
		paths = store.DefaultPaths()
	}
	return &Manager{
		Paths:                paths,
		HTTPClient:           &http.Client{Timeout: 30 * time.Second},
		Now:                  time.Now,
		HealthTimeout:        DefaultHealthTimeout,
		InstallHealthTimeout: DefaultInstallTimeout,
		HealthPollInterval:   DefaultHealthPollInterval,
		Getenv:               os.Getenv,
	}
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now().UTC()
	}
	return time.Now().UTC()
}

func (m *Manager) getenv(key string) string {
	if m.Getenv != nil {
		return m.Getenv(key)
	}
	return os.Getenv(key)
}

func (m *Manager) goos() string {
	if strings.TrimSpace(m.GOOS) != "" {
		return strings.TrimSpace(m.GOOS)
	}
	return runtime.GOOS
}

func (m *Manager) httpClient() *http.Client {
	if m.HTTPClient != nil {
		return m.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (m *Manager) healthTimeout() time.Duration {
	if m.HealthTimeout > 0 {
		return m.HealthTimeout
	}
	return DefaultHealthTimeout
}

func (m *Manager) installHealthTimeout() time.Duration {
	if m.InstallHealthTimeout > 0 {
		return m.InstallHealthTimeout
	}
	return DefaultInstallTimeout
}

func (m *Manager) healthPollInterval() time.Duration {
	if m.HealthPollInterval > 0 {
		return m.HealthPollInterval
	}
	return DefaultHealthPollInterval
}

func (m *Manager) lookPath(file string) (string, error) {
	if m.LookPath != nil {
		return m.LookPath(file)
	}
	return exec.LookPath(file)
}

func (m *Manager) runCmd(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	if m.ExecCmd != nil {
		return m.ExecCmd(ctx, dir, env, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	return cmd.CombinedOutput()
}

func (m *Manager) startDaemon(dir, scriptPath, logPath string, env []string) (DaemonHandle, error) {
	if m.StartDaemon != nil {
		return m.StartDaemon(dir, scriptPath, logPath, env)
	}
	return defaultStartDaemon(dir, scriptPath, logPath, env)
}

func (m *Manager) isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if m.ProcessAlive != nil {
		return m.ProcessAlive(pid)
	}
	return defaultProcessAlive(pid)
}

func (m *Manager) stopProcess(pid int) error {
	if pid <= 0 {
		return nil
	}
	if m.StopProcess != nil {
		return m.StopProcess(pid)
	}
	return defaultStopProcess(pid)
}

// ManifestPath returns the path to manifest.json for a model ID.
func (m *Manager) ManifestPath(id string) string {
	return filepath.Join(m.Paths.SystemOneDir(id), "manifest.json")
}

// LoadManifest reads and parses manifest.json for id if present.
func (m *Manager) LoadManifest(id string) (*InstallManifest, error) {
	var manifest InstallManifest
	if err := store.ReadJSON(m.ManifestPath(id), &manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}

// IsInstalled reports whether id has a valid manifest on disk.
func (m *Manager) IsInstalled(id string) bool {
	_, err := m.LoadManifest(id)
	return err == nil
}

// FindLocalRunner locates an executable runner for a local System One model.
func (m *Manager) FindLocalRunner(id string) (string, bool) {
	dir := m.Paths.SystemOneDir(id)
	candidates := make([]string, 0, 4)

	if manifest, err := m.LoadManifest(id); err == nil && strings.TrimSpace(manifest.RunnerPath) != "" {
		rp := strings.TrimSpace(manifest.RunnerPath)
		if !filepath.IsAbs(rp) {
			rp = filepath.Join(dir, rp)
		}
		candidates = append(candidates, rp)
	}

	candidates = append(candidates,
		filepath.Join(dir, id),
		filepath.Join(dir, "runner"),
		filepath.Join(dir, "run.sh"),
	)

	for _, p := range candidates {
		if isExecutableFile(p) {
			return p, true
		}
	}
	return "", false
}

// Install installs and starts (where local) the specified System One model under
// ~/.local/state/model-buddy/system-one/<id>/.
func (m *Manager) Install(ctx context.Context, id string, opts InstallOptions) (*InstallManifest, error) {
	id = strings.TrimSpace(id)
	entry, ok := CatalogByID(id)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownModel, id)
	}

	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = entry.DefaultEndpoint
	}
	if err := validateEndpoint(entry, endpoint); err != nil {
		return nil, err
	}

	apiKeyEnv := strings.TrimSpace(opts.APIKeyEnv)
	if entry.Hosted && apiKeyEnv == "" {
		apiKeyEnv = entry.DefaultAPIKeyEnv
	}
	if apiKeyEnv != "" && !envVarPattern.MatchString(apiKeyEnv) {
		return nil, fmt.Errorf("%w: invalid api_key_env %q", ErrInvalidInput, apiKeyEnv)
	}

	// Explicit verified artifacts path (used for custom prebuilt runners/weights).
	if !entry.Hosted && len(opts.Artifacts) > 0 {
		return m.installArtifacts(ctx, entry, endpoint, apiKeyEnv, opts)
	}

	switch entry.ID {
	case ModelLayaONNX:
		return m.installLayaONNX(ctx, entry, endpoint)
	case ModelKev:
		return m.installKev(ctx, entry, endpoint)
	case ModelOpenJev:
		return m.installOpenJev(ctx, entry, endpoint)
	case ModelJevAPI:
		return m.installJevAPI(entry, endpoint, apiKeyEnv)
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownModel, id)
	}
}

func (m *Manager) installArtifacts(
	ctx context.Context,
	entry CatalogEntry,
	endpoint string,
	apiKeyEnv string,
	opts InstallOptions,
) (*InstallManifest, error) {
	dir := m.Paths.SystemOneDir(entry.ID)
	wasInstalled := m.IsInstalled(entry.ID)
	if err := os.MkdirAll(dir, store.DirPerm); err != nil {
		return nil, fmt.Errorf("create system-one dir %s: %w", dir, err)
	}

	var artifacts []ArtifactRecord
	runnerPath := strings.TrimSpace(opts.RunnerPath)

	for _, spec := range opts.Artifacts {
		name := filepath.Base(strings.TrimSpace(spec.Name))
		if name == "" || name == "." || name == "/" {
			if !wasInstalled {
				_ = os.RemoveAll(dir)
			}
			return nil, fmt.Errorf("%w: artifact name must not be empty", ErrInvalidInput)
		}
		perm := spec.Perm
		if perm == 0 {
			perm = store.FilePerm
		}
		dest := filepath.Join(dir, name)
		rec, err := DownloadAndVerify(ctx, m.httpClient(), spec.URL, spec.SHA256, dest, perm)
		if err != nil {
			if !wasInstalled {
				_ = os.RemoveAll(dir)
			}
			return nil, err
		}
		rec.Name = name
		artifacts = append(artifacts, rec)
		if runnerPath == "" && perm&0111 != 0 {
			runnerPath = dest
		}
	}

	manifest := &InstallManifest{
		ID:          entry.ID,
		Name:        entry.Name,
		Runtime:     entry.Runtime,
		Endpoint:    endpoint,
		APIKeyEnv:   apiKeyEnv,
		Hosted:      entry.Hosted,
		RunnerPath:  runnerPath,
		Artifacts:   artifacts,
		InstalledAt: m.now(),
	}
	if err := store.AtomicWriteJSON(m.ManifestPath(entry.ID), manifest, store.FilePerm); err != nil {
		return nil, fmt.Errorf("write system-one manifest: %w", err)
	}
	return manifest, nil
}

func (m *Manager) installLayaONNX(ctx context.Context, entry CatalogEntry, endpoint string) (*InstallManifest, error) {
	if _, err := m.lookPath("node"); err != nil {
		return nil, fmt.Errorf("laya-onnx requires Node.js on PATH (install Node.js 20+ from https://nodejs.org): %w", err)
	}
	if _, err := m.lookPath("npm"); err != nil {
		return nil, fmt.Errorf("laya-onnx requires npm on PATH (install Node.js 20+ from https://nodejs.org): %w", err)
	}

	port, err := extractEndpointPort(endpoint, defaultLayaPort)
	if err != nil {
		return nil, err
	}

	dir := m.Paths.SystemOneDir(entry.ID)
	wasInstalled := m.IsInstalled(entry.ID)
	if err := os.MkdirAll(dir, store.DirPerm); err != nil {
		return nil, fmt.Errorf("create system-one dir %s: %w", dir, err)
	}

	cleanupOnErr := func(pid int) {
		if pid > 0 {
			_ = m.stopProcess(pid)
		}
		_ = os.Remove(filepath.Join(dir, "server.pid"))
		if !wasInstalled {
			_ = os.RemoveAll(dir)
		}
	}

	// Stop any previously running daemon for this model before reinstalling.
	m.stopFromPIDFile(filepath.Join(dir, "server.pid"))

	pkgJSON := []byte("{\n  \"name\": \"model-buddy-laya\",\n  \"private\": true,\n  \"type\": \"module\"\n}\n")
	pkgPath := filepath.Join(dir, "package.json")
	if err := store.AtomicWriteFile(pkgPath, pkgJSON, store.FilePerm); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("write laya package.json: %w", err)
	}

	if out, err := m.runCmd(ctx, dir, nil, "npm", "install", "--no-audit", "--no-fund", "@receptron/laya"); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("npm install @receptron/laya failed: %v%s", err, formatCmdOutput(out))
	}

	serverBytes := []byte(layaServerMJS)
	serverPath := filepath.Join(dir, "server.mjs")
	if err := store.AtomicWriteFile(serverPath, serverBytes, store.FilePerm); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("write laya server.mjs: %w", err)
	}

	startBytes := []byte(fmt.Sprintf(`#!/bin/sh
set -eu
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
cd "$DIR"
export LAYA_PORT="${LAYA_PORT:-%d}"
echo $$ > "$DIR/server.pid"
exec node "$DIR/server.mjs"
`, port))
	startPath := filepath.Join(dir, "start.sh")
	if err := store.AtomicWriteFile(startPath, startBytes, store.ExecPerm); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("write laya start.sh: %w", err)
	}

	stopBytes := []byte(stopScriptTemplate)
	stopPath := filepath.Join(dir, "stop.sh")
	if err := store.AtomicWriteFile(stopPath, stopBytes, store.ExecPerm); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("write laya stop.sh: %w", err)
	}

	pidPath := filepath.Join(dir, "server.pid")
	logPath := filepath.Join(dir, "server.log")
	handle, err := m.launchAndWaitHealth(ctx, entry.ID, dir, startPath, pidPath, logPath, endpoint, []string{fmt.Sprintf("LAYA_PORT=%d", port)}, true)
	if err != nil {
		cleanupOnErr(handle.PID)
		return nil, err
	}

	manifest := &InstallManifest{
		ID:          entry.ID,
		Name:        entry.Name,
		Runtime:     entry.Runtime,
		Endpoint:    endpoint,
		Hosted:      false,
		PIDFile:     pidPath,
		LogFile:     logPath,
		StartScript: startPath,
		StopScript:  stopPath,
		Artifacts: []ArtifactRecord{
			recordLocalFile("package.json", pkgJSON),
			recordLocalFile("server.mjs", serverBytes),
			recordLocalFile("start.sh", startBytes),
			recordLocalFile("stop.sh", stopBytes),
		},
		InstalledAt: m.now(),
	}
	if err := store.AtomicWriteJSON(m.ManifestPath(entry.ID), manifest, store.FilePerm); err != nil {
		cleanupOnErr(handle.PID)
		return nil, fmt.Errorf("write laya manifest: %w", err)
	}
	return manifest, nil
}

func (m *Manager) installKev(ctx context.Context, entry CatalogEntry, endpoint string) (*InstallManifest, error) {
	if _, err := m.lookPath("git"); err != nil {
		return nil, fmt.Errorf("kev requires git on PATH: %w", err)
	}
	if _, err := m.lookPath("uv"); err != nil {
		return nil, fmt.Errorf("kev requires uv on PATH (install uv from https://docs.astral.sh/uv/): %w", err)
	}

	port, err := extractEndpointPort(endpoint, defaultKevPort)
	if err != nil {
		return nil, err
	}

	dir := m.Paths.SystemOneDir(entry.ID)
	wasInstalled := m.IsInstalled(entry.ID)
	if err := os.MkdirAll(dir, store.DirPerm); err != nil {
		return nil, fmt.Errorf("create system-one dir %s: %w", dir, err)
	}

	cleanupOnErr := func(pid int) {
		if pid > 0 {
			_ = m.stopProcess(pid)
		}
		_ = os.Remove(filepath.Join(dir, "server.pid"))
		if !wasInstalled {
			_ = os.RemoveAll(dir)
		}
	}

	m.stopFromPIDFile(filepath.Join(dir, "server.pid"))

	repoDir := filepath.Join(dir, "repo")
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); err == nil {
		if out, err := m.runCmd(ctx, repoDir, nil, "git", "pull", "--ff-only"); err != nil {
			cleanupOnErr(0)
			return nil, fmt.Errorf("git pull kev failed: %v%s", err, formatCmdOutput(out))
		}
	} else {
		if out, err := m.runCmd(ctx, dir, nil, "git", "clone", "--depth", "1", "https://github.com/jaredpalmer/kev.git", repoDir); err != nil {
			cleanupOnErr(0)
			return nil, fmt.Errorf("git clone kev failed: %v%s", err, formatCmdOutput(out))
		}
	}

	if out, err := m.runCmd(ctx, repoDir, nil, "uv", "sync", "--extra", "serve"); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("uv sync --extra serve for kev failed: %v%s", err, formatCmdOutput(out))
	}

	startBytes := []byte(fmt.Sprintf(`#!/bin/sh
set -eu
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
cd "$DIR/repo"
export KEV_DTYPE="${KEV_DTYPE:-bf16}"
echo $$ > "$DIR/server.pid"
exec uv run --extra serve python -m kev.serve --run jaredpalmer/kev-0.8b --host 127.0.0.1 --port %d
`, port))
	startPath := filepath.Join(dir, "start.sh")
	if err := store.AtomicWriteFile(startPath, startBytes, store.ExecPerm); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("write kev start.sh: %w", err)
	}

	stopBytes := []byte(stopScriptTemplate)
	stopPath := filepath.Join(dir, "stop.sh")
	if err := store.AtomicWriteFile(stopPath, stopBytes, store.ExecPerm); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("write kev stop.sh: %w", err)
	}

	pidPath := filepath.Join(dir, "server.pid")
	logPath := filepath.Join(dir, "server.log")
	handle, err := m.launchAndWaitHealth(ctx, entry.ID, dir, startPath, pidPath, logPath, endpoint, []string{"KEV_DTYPE=bf16"}, false)
	if err != nil {
		cleanupOnErr(handle.PID)
		return nil, err
	}

	manifest := &InstallManifest{
		ID:          entry.ID,
		Name:        entry.Name,
		Runtime:     entry.Runtime,
		Endpoint:    endpoint,
		Hosted:      false,
		PIDFile:     pidPath,
		LogFile:     logPath,
		StartScript: startPath,
		StopScript:  stopPath,
		Artifacts: []ArtifactRecord{
			recordLocalFile("start.sh", startBytes),
			recordLocalFile("stop.sh", stopBytes),
		},
		InstalledAt: m.now(),
	}
	if err := store.AtomicWriteJSON(m.ManifestPath(entry.ID), manifest, store.FilePerm); err != nil {
		cleanupOnErr(handle.PID)
		return nil, fmt.Errorf("write kev manifest: %w", err)
	}
	return manifest, nil
}

func (m *Manager) installOpenJev(ctx context.Context, entry CatalogEntry, endpoint string) (*InstallManifest, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid openjev endpoint %q", ErrInvalidInput, endpoint)
	}

	// Remote OpenJev server registration (non-loopback HTTP/HTTPS URL).
	if !isLoopbackHost(u.Hostname()) {
		if !m.probeEndpointWithMode(ctx, endpoint, false) {
			return nil, fmt.Errorf("remote OpenJev endpoint %s is unreachable", endpoint)
		}
		dir := m.Paths.SystemOneDir(entry.ID)
		if err := os.MkdirAll(dir, store.DirPerm); err != nil {
			return nil, fmt.Errorf("create system-one dir %s: %w", dir, err)
		}
		manifest := &InstallManifest{
			ID:          entry.ID,
			Name:        entry.Name,
			Runtime:     entry.Runtime,
			Endpoint:    endpoint,
			Hosted:      false,
			InstalledAt: m.now(),
		}
		if err := store.AtomicWriteJSON(m.ManifestPath(entry.ID), manifest, store.FilePerm); err != nil {
			return nil, fmt.Errorf("write openjev remote manifest: %w", err)
		}
		return manifest, nil
	}

	// Local OpenJev requires Linux + NVIDIA CUDA (fla-core).
	if m.goos() == "darwin" {
		return nil, errors.New("OpenJev requires Linux + NVIDIA CUDA (fla-core); use Laya (ONNX) or Kev locally on macOS, or pass a remote --endpoint URL")
	}
	if _, err := m.lookPath("nvidia-smi"); err != nil {
		return nil, errors.New("OpenJev requires Linux + NVIDIA CUDA (fla-core); use Laya (ONNX) or Kev locally on macOS, or pass a remote --endpoint URL")
	}
	if _, err := m.lookPath("git"); err != nil {
		return nil, fmt.Errorf("openjev requires git on PATH: %w", err)
	}
	_, uvErr := m.lookPath("uv")
	_, pyErr := m.lookPath("python3")
	if uvErr != nil && pyErr != nil {
		return nil, errors.New("openjev requires uv or python3 on PATH")
	}

	port, err := extractEndpointPort(endpoint, defaultOpenJevPort)
	if err != nil {
		return nil, err
	}

	dir := m.Paths.SystemOneDir(entry.ID)
	wasInstalled := m.IsInstalled(entry.ID)
	if err := os.MkdirAll(dir, store.DirPerm); err != nil {
		return nil, fmt.Errorf("create system-one dir %s: %w", dir, err)
	}

	cleanupOnErr := func(pid int) {
		if pid > 0 {
			_ = m.stopProcess(pid)
		}
		_ = os.Remove(filepath.Join(dir, "server.pid"))
		if !wasInstalled {
			_ = os.RemoveAll(dir)
		}
	}

	m.stopFromPIDFile(filepath.Join(dir, "server.pid"))

	repoDir := filepath.Join(dir, "repo")
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); err == nil {
		if out, err := m.runCmd(ctx, repoDir, nil, "git", "pull", "--ff-only"); err != nil {
			cleanupOnErr(0)
			return nil, fmt.Errorf("git pull OpenJev failed: %v%s", err, formatCmdOutput(out))
		}
	} else {
		if out, err := m.runCmd(ctx, dir, nil, "git", "clone", "--depth", "1", "https://github.com/ejhshen/OpenJev.git", repoDir); err != nil {
			cleanupOnErr(0)
			return nil, fmt.Errorf("git clone OpenJev failed: %v%s", err, formatCmdOutput(out))
		}
	}

	venvDir := filepath.Join(dir, ".venv")
	if uvErr == nil {
		if out, err := m.runCmd(ctx, repoDir, nil, "uv", "venv", venvDir); err != nil {
			cleanupOnErr(0)
			return nil, fmt.Errorf("uv venv for openjev failed: %v%s", err, formatCmdOutput(out))
		}
		if out, err := m.runCmd(ctx, repoDir, []string{"VIRTUAL_ENV=" + venvDir}, "uv", "pip", "install", ".[serve]", "fla-core==0.5.2"); err != nil {
			cleanupOnErr(0)
			return nil, fmt.Errorf("uv pip install for openjev failed: %v%s", err, formatCmdOutput(out))
		}
	} else {
		if out, err := m.runCmd(ctx, repoDir, nil, "python3", "-m", "venv", venvDir); err != nil {
			cleanupOnErr(0)
			return nil, fmt.Errorf("python3 -m venv for openjev failed: %v%s", err, formatCmdOutput(out))
		}
		pipBin := filepath.Join(venvDir, "bin", "pip")
		if out, err := m.runCmd(ctx, repoDir, nil, pipBin, "install", ".[serve]", "fla-core==0.5.2"); err != nil {
			cleanupOnErr(0)
			return nil, fmt.Errorf("pip install for openjev failed: %v%s", err, formatCmdOutput(out))
		}
	}

	serverPy := []byte(openJevServerPy)
	serverPyPath := filepath.Join(dir, "server.py")
	if err := store.AtomicWriteFile(serverPyPath, serverPy, store.FilePerm); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("write openjev server.py: %w", err)
	}

	startBytes := []byte(fmt.Sprintf(`#!/bin/sh
set -eu
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
cd "$DIR"
export OPENJEV_PORT="${OPENJEV_PORT:-%d}"
echo $$ > "$DIR/server.pid"
exec "$DIR/.venv/bin/python" "$DIR/server.py"
`, port))
	startPath := filepath.Join(dir, "start.sh")
	if err := store.AtomicWriteFile(startPath, startBytes, store.ExecPerm); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("write openjev start.sh: %w", err)
	}

	stopBytes := []byte(stopScriptTemplate)
	stopPath := filepath.Join(dir, "stop.sh")
	if err := store.AtomicWriteFile(stopPath, stopBytes, store.ExecPerm); err != nil {
		cleanupOnErr(0)
		return nil, fmt.Errorf("write openjev stop.sh: %w", err)
	}

	pidPath := filepath.Join(dir, "server.pid")
	logPath := filepath.Join(dir, "server.log")
	handle, err := m.launchAndWaitHealth(ctx, entry.ID, dir, startPath, pidPath, logPath, endpoint, []string{fmt.Sprintf("OPENJEV_PORT=%d", port)}, true)
	if err != nil {
		cleanupOnErr(handle.PID)
		return nil, err
	}

	manifest := &InstallManifest{
		ID:          entry.ID,
		Name:        entry.Name,
		Runtime:     entry.Runtime,
		Endpoint:    endpoint,
		Hosted:      false,
		PIDFile:     pidPath,
		LogFile:     logPath,
		StartScript: startPath,
		StopScript:  stopPath,
		Artifacts: []ArtifactRecord{
			recordLocalFile("server.py", serverPy),
			recordLocalFile("start.sh", startBytes),
			recordLocalFile("stop.sh", stopBytes),
		},
		InstalledAt: m.now(),
	}
	if err := store.AtomicWriteJSON(m.ManifestPath(entry.ID), manifest, store.FilePerm); err != nil {
		cleanupOnErr(handle.PID)
		return nil, fmt.Errorf("write openjev manifest: %w", err)
	}
	return manifest, nil
}

func (m *Manager) installJevAPI(entry CatalogEntry, endpoint, apiKeyEnv string) (*InstallManifest, error) {
	dir := m.Paths.SystemOneDir(entry.ID)
	if err := os.MkdirAll(dir, store.DirPerm); err != nil {
		return nil, fmt.Errorf("create system-one dir %s: %w", dir, err)
	}
	manifest := &InstallManifest{
		ID:          entry.ID,
		Name:        entry.Name,
		Runtime:     entry.Runtime,
		Endpoint:    endpoint,
		APIKeyEnv:   apiKeyEnv,
		Hosted:      true,
		InstalledAt: m.now(),
	}
	if err := store.AtomicWriteJSON(m.ManifestPath(entry.ID), manifest, store.FilePerm); err != nil {
		return nil, fmt.Errorf("write jev-api manifest: %w", err)
	}
	return manifest, nil
}

// Start launches an installed local System One daemon if it is not already running.
func (m *Manager) Start(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	entry, ok := CatalogByID(id)
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownModel, id)
	}
	manifest, err := m.LoadManifest(id)
	if err != nil {
		return fmt.Errorf("%w: %q", ErrNotInstalled, id)
	}

	endpoint := manifest.Endpoint
	if endpoint == "" {
		endpoint = entry.DefaultEndpoint
	}
	apiKeyEnv := manifest.APIKeyEnv
	if apiKeyEnv == "" {
		apiKeyEnv = entry.DefaultAPIKeyEnv
	}

	if m.checkInstalledHealth(ctx, entry, manifest, endpoint, apiKeyEnv) {
		return nil
	}

	if entry.Hosted {
		if strings.TrimSpace(m.getenv(apiKeyEnv)) == "" {
			return fmt.Errorf("hosted model %s requires environment variable %s to be set", entry.ID, apiKeyEnv)
		}
		return fmt.Errorf("hosted model %s endpoint %s is unreachable", entry.ID, endpoint)
	}

	dir := m.Paths.SystemOneDir(id)
	startPath := manifest.StartScript
	if startPath == "" {
		startPath = filepath.Join(dir, "start.sh")
	}
	if !isExecutableFile(startPath) {
		return fmt.Errorf("system-one model %q has no local start script (reinstall or verify remote endpoint %s)", id, endpoint)
	}

	pidPath := manifest.PIDFile
	if pidPath == "" {
		pidPath = filepath.Join(dir, "server.pid")
	}
	logPath := manifest.LogFile
	if logPath == "" {
		logPath = filepath.Join(dir, "server.log")
	}

	m.stopFromPIDFile(pidPath)

	strictHealth := entry.ID == ModelLayaONNX || entry.ID == ModelOpenJev
	handle, err := m.launchAndWaitHealth(ctx, entry.ID, dir, startPath, pidPath, logPath, endpoint, nil, strictHealth)
	if err != nil {
		if handle.PID > 0 {
			_ = m.stopProcess(handle.PID)
		}
		_ = os.Remove(pidPath)
		return err
	}
	return nil
}

// EnsureStarted starts an installed local System One daemon if it is currently stopped.
func (m *Manager) EnsureStarted(ctx context.Context, id string) error {
	return m.Start(ctx, id)
}

func (m *Manager) launchAndWaitHealth(
	ctx context.Context,
	modelID string,
	dir string,
	startPath string,
	pidPath string,
	logPath string,
	endpoint string,
	env []string,
	strictHealth bool,
) (DaemonHandle, error) {
	handle, err := m.startDaemon(dir, startPath, logPath, env)
	if err != nil {
		return DaemonHandle{}, fmt.Errorf("start %s daemon: %w", modelID, err)
	}
	if handle.PID > 0 {
		_ = store.AtomicWriteFile(pidPath, []byte(strconv.Itoa(handle.PID)+"\n"), store.FilePerm)
	}

	waitCtx, cancel := context.WithTimeout(ctx, m.installHealthTimeout())
	defer cancel()

	ticker := time.NewTicker(m.healthPollInterval())
	defer ticker.Stop()

	checkNow := func() bool {
		return m.probeEndpointWithMode(waitCtx, endpoint, strictHealth)
	}

	if checkNow() {
		return handle, nil
	}

	for {
		select {
		case exitErr, ok := <-handle.Exited:
			// Give one last probe in case daemon exited right after handing off.
			if checkNow() {
				return handle, nil
			}
			tail := readLogTail(logPath)
			if !ok {
				exitErr = nil
			}
			return handle, formatDaemonFailure(modelID, fmt.Sprintf("daemon exited before becoming healthy (%v)", exitErr), tail)

		case <-waitCtx.Done():
			tail := readLogTail(logPath)
			return handle, formatDaemonFailure(modelID, fmt.Sprintf("timed out waiting for %s health check: %v", endpoint, waitCtx.Err()), tail)

		case <-ticker.C:
			if checkNow() {
				return handle, nil
			}
			if handle.PID > 0 && handle.Exited == nil && !m.isProcessAlive(handle.PID) {
				tail := readLogTail(logPath)
				return handle, formatDaemonFailure(modelID, "daemon exited before becoming healthy", tail)
			}
		}
	}
}

// Remove stops any running daemon for id and deletes all installed files.
// Returns (wasInstalled, nil) on success.
func (m *Manager) Remove(id string) (bool, error) {
	id = strings.TrimSpace(id)
	if _, ok := CatalogByID(id); !ok {
		return false, fmt.Errorf("%w: %q", ErrUnknownModel, id)
	}
	dir := m.Paths.SystemOneDir(id)
	_, statErr := os.Stat(dir)
	wasInstalled := statErr == nil

	// Stop running daemon cleanly before deleting files.
	if manifest, err := m.LoadManifest(id); err == nil && manifest.PIDFile != "" {
		m.stopFromPIDFile(manifest.PIDFile)
	}
	m.stopFromPIDFile(filepath.Join(dir, "server.pid"))

	if err := os.RemoveAll(dir); err != nil {
		return false, fmt.Errorf("remove system-one dir %s: %w", dir, err)
	}
	return wasInstalled, nil
}

func (m *Manager) stopFromPIDFile(pidPath string) {
	pid, err := readPIDFile(pidPath)
	if err != nil || pid <= 0 {
		return
	}
	_ = m.stopProcess(pid)
	_ = os.Remove(pidPath)
}

// Status returns the full System One status payload for all 4 catalog models.
func (m *Manager) Status(ctx context.Context, cfg config.SystemOneConfig) StatusSnapshot {
	activeID := strings.TrimSpace(cfg.ActiveModel)
	models := make([]ModelStatus, 0, len(catalogEntries))

	for _, entry := range catalogEntries {
		manifest, err := m.LoadManifest(entry.ID)
		installed := err == nil

		endpoint := entry.DefaultEndpoint
		apiKeyEnv := entry.DefaultAPIKeyEnv
		if installed {
			if manifest.Endpoint != "" {
				endpoint = manifest.Endpoint
			}
			if manifest.APIKeyEnv != "" {
				apiKeyEnv = manifest.APIKeyEnv
			}
		}
		isActive := activeID != "" && activeID == entry.ID
		if isActive {
			if strings.TrimSpace(cfg.Endpoint) != "" {
				endpoint = strings.TrimSpace(cfg.Endpoint)
			}
			if entry.Hosted && strings.TrimSpace(cfg.APIKeyEnv) != "" {
				apiKeyEnv = strings.TrimSpace(cfg.APIKeyEnv)
			}
		}

		healthy := false
		if installed {
			healthy = m.checkInstalledHealth(ctx, entry, manifest, endpoint, apiKeyEnv)
		}

		models = append(models, ModelStatus{
			ID:        entry.ID,
			Name:      entry.Name,
			Badge:     entry.Badge,
			Runtime:   entry.Runtime,
			Size:      entry.Size,
			Latency:   entry.Latency,
			Installed: installed,
			Active:    isActive,
			Healthy:   healthy,
			Endpoint:  endpoint,
			APIKeyEnv: apiKeyEnv,
		})
	}

	return StatusSnapshot{
		Active: activeID,
		Models: models,
	}
}

// CheckHealth checks whether a specific System One model is installed and healthy.
func (m *Manager) CheckHealth(ctx context.Context, id string, cfg config.SystemOneConfig) bool {
	entry, ok := CatalogByID(id)
	if !ok {
		return false
	}
	manifest, err := m.LoadManifest(entry.ID)
	if err != nil {
		return false
	}

	endpoint := manifest.Endpoint
	if endpoint == "" {
		endpoint = entry.DefaultEndpoint
	}
	apiKeyEnv := manifest.APIKeyEnv
	if apiKeyEnv == "" {
		apiKeyEnv = entry.DefaultAPIKeyEnv
	}
	if strings.TrimSpace(cfg.ActiveModel) == entry.ID {
		if strings.TrimSpace(cfg.Endpoint) != "" {
			endpoint = strings.TrimSpace(cfg.Endpoint)
		}
		if entry.Hosted && strings.TrimSpace(cfg.APIKeyEnv) != "" {
			apiKeyEnv = strings.TrimSpace(cfg.APIKeyEnv)
		}
	}
	return m.checkInstalledHealth(ctx, entry, manifest, endpoint, apiKeyEnv)
}

func (m *Manager) checkInstalledHealth(
	ctx context.Context,
	entry CatalogEntry,
	manifest *InstallManifest,
	endpoint string,
	apiKeyEnv string,
) bool {
	if entry.Hosted {
		if apiKeyEnv == "" {
			apiKeyEnv = DefaultAPIKeyEnv
		}
		if strings.TrimSpace(m.getenv(apiKeyEnv)) == "" {
			return false
		}
		if m.ProbeEndpoint != nil {
			return m.ProbeEndpoint(ctx, endpoint)
		}
		u, err := url.Parse(endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return false
		}
		if isLoopbackHost(u.Hostname()) {
			return m.probeHTTPHealth(ctx, u, false)
		}
		return true
	}

	if strings.HasPrefix(endpoint, "local://") {
		if manifest != nil && manifest.RunnerPath != "" && isExecutableFile(manifest.RunnerPath) {
			return true
		}
		_, found := m.FindLocalRunner(entry.ID)
		return found
	}

	strictHealth := entry.ID == ModelLayaONNX
	return m.probeEndpointWithMode(ctx, endpoint, strictHealth)
}

func (m *Manager) probeEndpointWithMode(ctx context.Context, endpoint string, strict200 bool) bool {
	if m.ProbeEndpoint != nil {
		return m.ProbeEndpoint(ctx, endpoint)
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	return m.probeHTTPHealth(ctx, u, strict200)
}

func (m *Manager) probeHTTPHealth(ctx context.Context, u *url.URL, strict200 bool) bool {
	healthURL := fmt.Sprintf("%s://%s/health", u.Scheme, u.Host)
	pCtx, cancel := context.WithTimeout(ctx, m.healthTimeout())
	defer cancel()

	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false
	}
	client := m.httpClient()
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	if strict200 {
		return resp.StatusCode >= 200 && resp.StatusCode < 300
	}
	// Servers like kev.serve may return 200 on /health or 404/405 when listening without /health.
	return resp.StatusCode >= 200 && resp.StatusCode < 500
}

// SHA256Hex returns the lowercase hexadecimal SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// VerifySHA256 verifies that data matches expectedHex (case-insensitive hex SHA-256).
func VerifySHA256(data []byte, expectedHex string) error {
	want := strings.ToLower(strings.TrimSpace(expectedHex))
	if want == "" {
		return fmt.Errorf("%w: expected sha256 checksum is empty", ErrInvalidInput)
	}
	got := SHA256Hex(data)
	if got != want {
		return fmt.Errorf("%w: got %s, want %s", ErrChecksumMismatch, got, want)
	}
	return nil
}

// VerifyFileSHA256 computes the SHA-256 digest of the file at path and verifies it against expectedHex.
func VerifyFileSHA256(path string, expectedHex string) error {
	want := strings.ToLower(strings.TrimSpace(expectedHex))
	if want == "" {
		return fmt.Errorf("%w: expected sha256 checksum is empty", ErrInvalidInput)
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open file for sha256 check: %w", err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("hash file %s: %w", path, err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != want {
		return fmt.Errorf("%w: %s got %s, want %s", ErrChecksumMismatch, filepath.Base(path), got, want)
	}
	return nil
}

// DownloadAndVerify downloads rawURL, verifies its SHA-256 checksum against expectedSHA256,
// and atomically writes the verified bytes to destPath with perm. On checksum mismatch or
// HTTP failure, destPath is never created or modified.
func DownloadAndVerify(
	ctx context.Context,
	client *http.Client,
	rawURL string,
	expectedSHA256 string,
	destPath string,
	perm os.FileMode,
) (ArtifactRecord, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ArtifactRecord{}, fmt.Errorf("%w: invalid artifact url %q", ErrInvalidInput, rawURL)
	}
	if strings.TrimSpace(expectedSHA256) == "" {
		return ArtifactRecord{}, fmt.Errorf("%w: expected sha256 checksum is required", ErrInvalidInput)
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ArtifactRecord{}, fmt.Errorf("build artifact request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return ArtifactRecord{}, fmt.Errorf("download artifact %s: %w", rawURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ArtifactRecord{}, fmt.Errorf("download artifact %s: unexpected HTTP %d", rawURL, resp.StatusCode)
	}

	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, store.DirPerm); err != nil {
		return ArtifactRecord{}, fmt.Errorf("create dir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return ArtifactRecord{}, fmt.Errorf("create temp download file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(resp.Body, maxArtifactBytes+1))
	if err != nil {
		_ = tmp.Close()
		return ArtifactRecord{}, fmt.Errorf("read artifact body: %w", err)
	}
	if n > maxArtifactBytes {
		_ = tmp.Close()
		return ArtifactRecord{}, fmt.Errorf("artifact %s exceeded maximum allowed size", rawURL)
	}

	gotHex := hex.EncodeToString(hasher.Sum(nil))
	wantHex := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if gotHex != wantHex {
		_ = tmp.Close()
		return ArtifactRecord{}, fmt.Errorf("%w: artifact %s got %s, want %s", ErrChecksumMismatch, filepath.Base(destPath), gotHex, wantHex)
	}

	if perm == 0 {
		perm = store.FilePerm
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return ArtifactRecord{}, fmt.Errorf("chmod artifact: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return ArtifactRecord{}, fmt.Errorf("sync artifact: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return ArtifactRecord{}, fmt.Errorf("close artifact: %w", err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return ArtifactRecord{}, fmt.Errorf("install artifact %s: %w", destPath, err)
	}
	cleanup = false

	return ArtifactRecord{
		Name:   filepath.Base(destPath),
		URL:    rawURL,
		SHA256: gotHex,
		Size:   n,
	}, nil
}

func defaultStartDaemon(dir, scriptPath, logPath string, env []string) (DaemonHandle, error) {
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, store.FilePerm)
	if err != nil {
		return DaemonHandle{}, fmt.Errorf("open daemon log %s: %w", logPath, err)
	}

	cmd := exec.Command("/bin/sh", scriptPath)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return DaemonHandle{}, err
	}
	// Close parent copy of logFile; child process keeps its inherited descriptor open.
	_ = logFile.Close()

	exited := make(chan error, 1)
	go func() {
		exited <- cmd.Wait()
		close(exited)
	}()

	return DaemonHandle{
		PID:    cmd.Process.Pid,
		Exited: exited,
	}, nil
}

func defaultProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

func defaultStopProcess(pid int) error {
	if pid <= 0 {
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return nil
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !defaultProcessAlive(pid) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}

	if err := proc.Signal(syscall.SIGKILL); err != nil && !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	return nil
}

func readPIDFile(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("invalid pid in %s", path)
	}
	return pid, nil
}

func readLogTail(logPath string) string {
	data, err := os.ReadFile(logPath)
	if err != nil || len(data) == 0 {
		return ""
	}
	if len(data) > maxLogTailBytes {
		data = data[len(data)-maxLogTailBytes:]
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) > maxLogTailLines {
		lines = lines[len(lines)-maxLogTailLines:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func formatDaemonFailure(modelID, msg, logTail string) error {
	if logTail == "" {
		return fmt.Errorf("%s: %s", modelID, msg)
	}
	return fmt.Errorf("%s: %s\n--- server.log ---\n%s", modelID, msg, logTail)
}

func formatCmdOutput(out []byte) string {
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return ""
	}
	if len(trimmed) > 600 {
		trimmed = trimmed[len(trimmed)-600:]
	}
	return ": " + trimmed
}

func recordLocalFile(name string, data []byte) ArtifactRecord {
	return ArtifactRecord{
		Name:   name,
		SHA256: SHA256Hex(data),
		Size:   int64(len(data)),
	}
}

func extractEndpointPort(endpoint string, fallback int) (int, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return 0, fmt.Errorf("%w: invalid endpoint %q", ErrInvalidInput, endpoint)
	}
	if pStr := u.Port(); pStr != "" {
		p, err := strconv.Atoi(pStr)
		if err != nil || p <= 0 || p > 65535 {
			return 0, fmt.Errorf("%w: invalid port in endpoint %q", ErrInvalidInput, endpoint)
		}
		return p, nil
	}
	return fallback, nil
}

func validateEndpoint(entry CatalogEntry, endpoint string) error {
	if endpoint == "" {
		return fmt.Errorf("%w: endpoint must not be empty", ErrInvalidInput)
	}
	if !entry.Hosted && entry.ID == ModelLayaONNX && strings.HasPrefix(endpoint, "local://") {
		if strings.TrimSpace(strings.TrimPrefix(endpoint, "local://")) == "" {
			return fmt.Errorf("%w: invalid local endpoint %q", ErrInvalidInput, endpoint)
		}
		return nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: invalid endpoint %q (must be http(s)://...)", ErrInvalidInput, endpoint)
	}
	return nil
}

func isExecutableFile(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode().Perm()&0111 != 0
}

func isLoopbackHost(host string) bool {
	h := strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

const stopScriptTemplate = `#!/bin/sh
set -eu
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
PID_FILE="$DIR/server.pid"
if [ ! -f "$PID_FILE" ]; then
  exit 0
fi
PID="$(cat "$PID_FILE" 2>/dev/null || true)"
if [ -n "$PID" ] && kill -0 "$PID" 2>/dev/null; then
  kill -TERM "$PID" 2>/dev/null || true
  i=0
  while [ "$i" -lt 20 ] && kill -0 "$PID" 2>/dev/null; do
    sleep 0.1
    i=$((i + 1))
  done
  if kill -0 "$PID" 2>/dev/null; then
    kill -KILL "$PID" 2>/dev/null || true
  fi
fi
rm -f "$PID_FILE"
`

const layaServerMJS = `import http from 'node:http';
import * as layaPkg from '@receptron/laya';

const PORT = Number(process.env.LAYA_PORT || 8786);
const HOST = '127.0.0.1';
const MAX_BODY_BYTES = 1024 * 1024;

function resolveLayaLoader(pkg) {
  const candidates = [pkg.Laya, pkg.default?.Laya, pkg.default, pkg];
  for (const c of candidates) {
    if (c && typeof c.load === 'function') {
      return () => c.load();
    }
    if (typeof c === 'function') {
      return () => c();
    }
  }
  throw new Error('@receptron/laya does not export a load() function');
}

function normalizeRequest(body) {
  let state = typeof body?.state === 'string' ? body.state : '';
  let questions = body?.questions && typeof body.questions === 'object' ? body.questions : null;

  if (!state && typeof body?.input === 'string') {
    state = body.input;
  }
  if (!questions && Array.isArray(body?.options)) {
    const criteria = {};
    for (const opt of body.options) {
      if (!opt || !opt.id) continue;
      const tags = Array.isArray(opt.tags) && opt.tags.length > 0 ? ': ' + opt.tags.join(', ') : '';
      criteria[String(opt.id)] = String(opt.label || opt.id) + tags;
    }
    questions = {
      lane: {
        type: 'choice',
        instructions: 'Select the routing lane that best matches the task.',
        criteria,
      },
    };
  }
  return { state, questions };
}

async function readJSONBody(req) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    let total = 0;
    req.on('data', (chunk) => {
      total += chunk.length;
      if (total > MAX_BODY_BYTES) {
        reject(new Error('request body too large'));
        req.destroy();
        return;
      }
      chunks.push(chunk);
    });
    req.on('end', () => {
      try {
        const raw = Buffer.concat(chunks).toString('utf8');
        resolve(raw ? JSON.parse(raw) : {});
      } catch (err) {
        reject(new Error('invalid JSON body: ' + err.message));
      }
    });
    req.on('error', reject);
  });
}

function sendJSON(res, statusCode, payload) {
  const data = JSON.stringify(payload);
  res.writeHead(statusCode, {
    'Content-Type': 'application/json; charset=utf-8',
    'Content-Length': Buffer.byteLength(data),
  });
  res.end(data);
}

console.log('[laya-onnx] Loading ONNX model via @receptron/laya...');
const loadLaya = resolveLayaLoader(layaPkg);
const model = await loadLaya();
console.log('[laya-onnx] Model loaded and ready.');

const server = http.createServer(async (req, res) => {
  try {
    const urlPath = (req.url || '/').split('?')[0];
    if (req.method === 'GET' && urlPath === '/health') {
      sendJSON(res, 200, { ok: true, model: 'laya-onnx' });
      return;
    }
    if (req.method === 'POST' && urlPath === '/v1/systemone') {
      const body = await readJSONBody(req);
      const { state, questions } = normalizeRequest(body);
      if (!questions || typeof questions !== 'object') {
        sendJSON(res, 400, { error: 'missing questions or options field' });
        return;
      }
      let result;
      if (typeof model.systemOne === 'function') {
        result = await model.systemOne(state, questions);
      } else if (typeof model.predict === 'function') {
        result = await model.predict(state, questions);
      } else {
        throw new Error('loaded laya model has neither systemOne() nor predict()');
      }
      const answers = result && typeof result === 'object' && result.answers ? result.answers : result;
      sendJSON(res, 200, { model: 'laya-onnx', answers });
      return;
    }
    sendJSON(res, 404, { error: 'not found' });
  } catch (err) {
    console.error('[laya-onnx] request error:', err);
    sendJSON(res, 500, { error: err?.message || 'internal error' });
  }
});

server.listen(PORT, HOST, () => {
  console.log('[laya-onnx] Listening on http://' + HOST + ':' + PORT);
});

for (const sig of ['SIGTERM', 'SIGINT']) {
  process.on(sig, () => {
    server.close(() => process.exit(0));
    setTimeout(() => process.exit(0), 2000).unref();
  });
}
`

const openJevServerPy = `import json
import os
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT = int(os.environ.get("OPENJEV_PORT", "8788"))
HOST = "127.0.0.1"

try:
    import openjev  # type: ignore
except Exception as exc:
    sys.stderr.write(f"[openjev] failed to import openjev: {exc}\n")
    sys.exit(1)

MODEL = openjev.load() if hasattr(openjev, "load") else openjev.OpenJev()


class Handler(BaseHTTPRequestHandler):
    def _send(self, status: int, payload: dict) -> None:
        raw = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self) -> None:
        if self.path.split("?", 1)[0] == "/health":
            self._send(200, {"ok": True, "model": "openjev"})
            return
        self._send(404, {"error": "not found"})

    def do_POST(self) -> None:
        if self.path.split("?", 1)[0] != "/v1/systemone":
            self._send(404, {"error": "not found"})
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
            body = json.loads(self.rfile.read(length).decode("utf-8") or "{}")
            state = body.get("state", "")
            questions = body.get("questions", {})
            if hasattr(MODEL, "system_one"):
                result = MODEL.system_one(state, questions)
            elif hasattr(MODEL, "predict"):
                result = MODEL.predict(state, questions)
            else:
                raise RuntimeError("openjev model missing system_one/predict")
            answers = result.get("answers", result) if isinstance(result, dict) else result
            self._send(200, {"model": "openjev", "answers": answers})
        except Exception as exc:
            self._send(500, {"error": str(exc)})


if __name__ == "__main__":
    srv = ThreadingHTTPServer((HOST, PORT), Handler)
    sys.stdout.write(f"[openjev] Listening on http://{HOST}:{PORT}\n")
    sys.stdout.flush()
    srv.serve_forever()
`
