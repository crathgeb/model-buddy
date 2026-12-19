package sysone

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/store"
)

const (
	ModelLayaONNX = "laya-onnx"
	ModelKev      = "kev"
	ModelOpenJev  = "openjev"
	ModelJevAPI   = "jev-api"

	DefaultAPIKeyEnv     = "OPENROUTER_API_KEY"
	DefaultHealthTimeout = 300 * time.Millisecond
	maxArtifactBytes     = 1 << 30 // 1 GiB safety cap
)

var (
	// ErrUnknownModel indicates a System One model ID is not in the catalog.
	ErrUnknownModel = errors.New("unknown system-one model")
	// ErrInvalidInput indicates invalid endpoint, env var name, or install option.
	ErrInvalidInput = errors.New("invalid system-one configuration")
	// ErrChecksumMismatch indicates a downloaded or local file failed SHA-256 verification.
	ErrChecksumMismatch = errors.New("sha256 checksum mismatch")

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
		Runtime:         "receptron/laya-onnx · Local ONNX (no Python)",
		Size:            "~180 MB",
		Latency:         "~60ms · $0",
		DefaultEndpoint: "local://laya-onnx",
		Hosted:          false,
	},
	{
		ID:              ModelKev,
		Name:            "Kev (Qwen3.5 System One)",
		Badge:           "High accuracy",
		Runtime:         "jaredpalmer/kev · Local /v1/systemone server",
		Size:            "~450 MB",
		Latency:         "~90ms · $0",
		DefaultEndpoint: "http://localhost:8787/v1/systemone",
		Hosted:          false,
	},
	{
		ID:              ModelOpenJev,
		Name:            "OpenJev",
		Badge:           "Open weights",
		Runtime:         "ejhshen/OpenJev · Cross-encoder decision weights",
		Size:            "~600 MB",
		Latency:         "~110ms · $0",
		DefaultEndpoint: "http://localhost:8788/v1/systemone",
		Hosted:          false,
	},
	{
		ID:               ModelJevAPI,
		Name:             "Hosted Jev API (TypeSafe AI / OpenRouter)",
		Badge:            "No download",
		Runtime:          "Cloud API · typesafe/jev-latest",
		Size:             "0 MB",
		Latency:          "~150ms · API $",
		DefaultEndpoint:  "https://openrouter.ai/api/v1/systemone",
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

// Manager manages System One installation, checksum verification, removal, and health checks.
type Manager struct {
	Paths         store.Paths
	HTTPClient    *http.Client
	Now           func() time.Time
	HealthTimeout time.Duration
	Getenv        func(string) string
	ProbeEndpoint func(ctx context.Context, endpoint string) bool
}

// NewManager creates a Manager backed by paths.
func NewManager(paths store.Paths) *Manager {
	if paths.ConfigDir == "" && paths.StateDir == "" {
		paths = store.DefaultPaths()
	}
	return &Manager{
		Paths:         paths,
		HTTPClient:    &http.Client{Timeout: 30 * time.Second},
		Now:           time.Now,
		HealthTimeout: DefaultHealthTimeout,
		Getenv:        os.Getenv,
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

// FindLocalRunner locates an executable runner for a local System One model (e.g. laya-onnx).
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

// Install installs or configures the specified System One model under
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

	dir := m.Paths.SystemOneDir(id)
	wasInstalled := m.IsInstalled(id)
	if err := os.MkdirAll(dir, store.DirPerm); err != nil {
		return nil, fmt.Errorf("create system-one dir %s: %w", dir, err)
	}

	var artifacts []ArtifactRecord
	runnerPath := strings.TrimSpace(opts.RunnerPath)

	if !entry.Hosted {
		if len(opts.Artifacts) > 0 {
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
		} else {
			// Offline/managed local registration writes a verified metadata descriptor.
			metaPayload, err := json.MarshalIndent(map[string]any{
				"id":       entry.ID,
				"name":     entry.Name,
				"runtime":  entry.Runtime,
				"endpoint": endpoint,
			}, "", "  ")
			if err != nil {
				return nil, fmt.Errorf("marshal local model descriptor: %w", err)
			}
			metaPayload = append(metaPayload, '\n')
			metaDigest := SHA256Hex(metaPayload)
			metaPath := filepath.Join(dir, "model.json")
			if err := store.AtomicWriteFile(metaPath, metaPayload, store.FilePerm); err != nil {
				return nil, fmt.Errorf("write local model descriptor: %w", err)
			}
			if err := VerifyFileSHA256(metaPath, metaDigest); err != nil {
				return nil, err
			}
			artifacts = append(artifacts, ArtifactRecord{
				Name:   "model.json",
				SHA256: metaDigest,
				Size:   int64(len(metaPayload)),
			})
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

	if err := store.AtomicWriteJSON(m.ManifestPath(id), manifest, store.FilePerm); err != nil {
		return nil, fmt.Errorf("write system-one manifest: %w", err)
	}
	return manifest, nil
}

// Remove deletes all installed files for a System One model ID.
// Returns (wasInstalled, nil) on success.
func (m *Manager) Remove(id string) (bool, error) {
	id = strings.TrimSpace(id)
	if _, ok := CatalogByID(id); !ok {
		return false, fmt.Errorf("%w: %q", ErrUnknownModel, id)
	}
	dir := m.Paths.SystemOneDir(id)
	_, statErr := os.Stat(dir)
	wasInstalled := statErr == nil
	if err := os.RemoveAll(dir); err != nil {
		return false, fmt.Errorf("remove system-one dir %s: %w", dir, err)
	}
	return wasInstalled, nil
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
			return m.probeTCP(ctx, u)
		}
		return true
	}

	if strings.HasPrefix(endpoint, "local://") || entry.ID == ModelLayaONNX {
		if strings.HasPrefix(endpoint, "http://") || strings.HasPrefix(endpoint, "https://") {
			return m.probeEndpoint(ctx, endpoint)
		}
		if manifest != nil && manifest.RunnerPath != "" && isExecutableFile(manifest.RunnerPath) {
			return true
		}
		_, found := m.FindLocalRunner(entry.ID)
		return found
	}

	return m.probeEndpoint(ctx, endpoint)
}

func (m *Manager) probeEndpoint(ctx context.Context, endpoint string) bool {
	if m.ProbeEndpoint != nil {
		return m.ProbeEndpoint(ctx, endpoint)
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	return m.probeTCP(ctx, u)
}

func (m *Manager) probeTCP(ctx context.Context, u *url.URL) bool {
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	dialer := &net.Dialer{Timeout: m.healthTimeout()}
	pCtx, cancel := context.WithTimeout(ctx, m.healthTimeout())
	defer cancel()

	conn, err := dialer.DialContext(pCtx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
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
