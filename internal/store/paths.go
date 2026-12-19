package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const (
	DirPerm  os.FileMode = 0700
	FilePerm os.FileMode = 0600
	ExecPerm os.FileMode = 0755
)

// Paths resolves XDG-compliant filesystem paths for model-buddy.
type Paths struct {
	ConfigDir string
	StateDir  string
}

// DefaultPaths returns Paths resolved from XDG_CONFIG_HOME / XDG_STATE_HOME
// with fallback to ~/.config/model-buddy and ~/.local/state/model-buddy.
func DefaultPaths() Paths {
	home, _ := os.UserHomeDir()

	cfgBase := os.Getenv("XDG_CONFIG_HOME")
	if cfgBase == "" && home != "" {
		cfgBase = filepath.Join(home, ".config")
	}

	stateBase := os.Getenv("XDG_STATE_HOME")
	if stateBase == "" && home != "" {
		stateBase = filepath.Join(home, ".local", "state")
	}

	return Paths{
		ConfigDir: filepath.Join(cfgBase, "model-buddy"),
		StateDir:  filepath.Join(stateBase, "model-buddy"),
	}
}

func (p Paths) ConfigFile() string {
	return filepath.Join(p.ConfigDir, "config.yaml")
}

func (p Paths) UsageFile(harnessID string) string {
	return filepath.Join(p.StateDir, "usage", harnessID+".json")
}

func (p Paths) ModelsFile(harnessID string) string {
	return filepath.Join(p.StateDir, "models", harnessID+".json")
}

func (p Paths) InflightFile() string {
	return filepath.Join(p.StateDir, "inflight.json")
}

func (p Paths) InflightLockFile() string {
	return filepath.Join(p.StateDir, "inflight.lock")
}

func (p Paths) AuditFile() string {
	return filepath.Join(p.StateDir, "audit.jsonl")
}

func (p Paths) AuditLockFile() string {
	return filepath.Join(p.StateDir, "audit.lock")
}

func (p Paths) RefreshLockFile(harnessID string) string {
	return filepath.Join(p.StateDir, fmt.Sprintf("refresh-%s.lock", harnessID))
}

func (p Paths) SystemOneDir(modelID string) string {
	return filepath.Join(p.StateDir, "system-one", modelID)
}

func (p Paths) ShimsDir() string {
	return filepath.Join(p.StateDir, "shims")
}

func (p Paths) ClaudeStatuslineShim() string {
	return filepath.Join(p.ShimsDir(), "claude-statusline.sh")
}

func (p Paths) ClaudeStatuslineUpstream() string {
	return filepath.Join(p.ShimsDir(), "claude-statusline-upstream.txt")
}

// AtomicWriteFile writes data to a temporary file in the target directory,
// fsyncs it, sets permissions, and atomically renames it into place.
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, DirPerm); err != nil {
		return fmt.Errorf("create dir %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename %s to %s: %w", tmpPath, path, err)
	}
	cleanup = false
	return nil
}

// AtomicWriteJSON marshals v as indented JSON and writes it atomically.
func AtomicWriteJSON(path string, v any, perm os.FileMode) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal json for %s: %w", path, err)
	}
	data = append(data, '\n')
	return AtomicWriteFile(path, data, perm)
}

// ReadJSON reads and unmarshals JSON from path into v.
func ReadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("parse json %s: %w", path, err)
	}
	return nil
}

// UpdateCheckFile is the cached result of the last release lookup.
func (p Paths) UpdateCheckFile() string {
	return filepath.Join(p.StateDir, "update-check.json")
}
