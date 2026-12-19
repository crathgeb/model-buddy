package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultPathsRespectsXDG(t *testing.T) {
	cfgHome := filepath.Join(t.TempDir(), "xdg-cfg")
	stateHome := filepath.Join(t.TempDir(), "xdg-state")
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_STATE_HOME", stateHome)

	p := DefaultPaths()
	if got, want := p.ConfigFile(), filepath.Join(cfgHome, "model-buddy", "config.yaml"); got != want {
		t.Errorf("ConfigFile() = %q, want %q", got, want)
	}
	if got, want := p.UsageFile("antigravity"), filepath.Join(stateHome, "model-buddy", "usage", "antigravity.json"); got != want {
		t.Errorf("UsageFile() = %q, want %q", got, want)
	}
	if got, want := p.ModelsFile("claude-code"), filepath.Join(stateHome, "model-buddy", "models", "claude-code.json"); got != want {
		t.Errorf("ModelsFile() = %q, want %q", got, want)
	}
	if got, want := p.RefreshLockFile("antigravity"), filepath.Join(stateHome, "model-buddy", "refresh-antigravity.lock"); got != want {
		t.Errorf("RefreshLockFile() = %q, want %q", got, want)
	}
	if got, want := p.ClaudeStatuslineShim(), filepath.Join(stateHome, "model-buddy", "shims", "claude-statusline.sh"); got != want {
		t.Errorf("ClaudeStatuslineShim() = %q, want %q", got, want)
	}
}

func TestInflightStoreLifecycleAndIdempotentRelease(t *testing.T) {
	base := t.TempDir()
	paths := Paths{ConfigDir: filepath.Join(base, "cfg"), StateDir: filepath.Join(base, "state")}

	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	st := NewInflightStore(paths)
	st.Now = func() time.Time { return now }

	r1, err := st.Add("claude-code", "claude-main", 15*time.Minute)
	if err != nil {
		t.Fatalf("Add r1: %v", err)
	}
	r2, err := st.Add("claude-code", "claude-main", 2*time.Minute)
	if err != nil {
		t.Fatalf("Add r2: %v", err)
	}

	active, err := st.Active()
	if err != nil {
		t.Fatalf("Active: %v", err)
	}
	if len(active) != 2 {
		t.Fatalf("expected 2 active reservations, got %d", len(active))
	}

	// Verify file permissions.
	info, err := os.Stat(paths.InflightFile())
	if err != nil {
		t.Fatalf("stat inflight.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Errorf("inflight.json perm = %o, want 0600", perm)
	}

	// Release r1 -> removed = true.
	removed, err := st.Release(r1.ID)
	if err != nil || !removed {
		t.Fatalf("Release(r1) = (%v, %v), want (true, nil)", removed, err)
	}
	// Second release of r1 -> idempotent (false, nil).
	removed, err = st.Release(r1.ID)
	if err != nil || removed {
		t.Fatalf("second Release(r1) = (%v, %v), want (false, nil)", removed, err)
	}
	// Unknown ID -> idempotent (false, nil).
	removed, err = st.Release("res_does_not_exist")
	if err != nil || removed {
		t.Fatalf("Release(unknown) = (%v, %v), want (false, nil)", removed, err)
	}

	// Advance clock past r2's 2m TTL.
	now = now.Add(3 * time.Minute)
	active, err = st.Active()
	if err != nil {
		t.Fatalf("Active after expiry: %v", err)
	}
	if len(active) != 0 {
		t.Fatalf("expected 0 active reservations after expiry, got %d (r2=%+v)", len(active), r2)
	}
}

func TestInflightSnapshotDeduplicationAndPruneSuperseded(t *testing.T) {
	base := t.TempDir()
	paths := Paths{ConfigDir: filepath.Join(base, "cfg"), StateDir: filepath.Join(base, "state")}

	t0 := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	current := t0
	st := NewInflightStore(paths)
	st.Now = func() time.Time { return current }

	// Reservation created at t0.
	rOld, err := st.Add("antigravity", "agy-gemini", 15*time.Minute)
	if err != nil {
		t.Fatalf("Add rOld: %v", err)
	}
	// Reservation created at t0 + 2m (after telemetry fetched at t0 + 1m).
	current = t0.Add(2 * time.Minute)
	rNew, err := st.Add("antigravity", "agy-gemini", 15*time.Minute)
	if err != nil {
		t.Fatalf("Add rNew: %v", err)
	}
	// Reservation on another pool created at t0.
	current = t0
	rOther, err := st.Add("antigravity", "agy-claude", 15*time.Minute)
	if err != nil {
		t.Fatalf("Add rOther: %v", err)
	}

	current = t0.Add(3 * time.Minute)
	active, err := st.Active()
	if err != nil {
		t.Fatalf("Active: %v", err)
	}

	snapshotFetchedAt := t0.Add(1 * time.Minute)
	// Deduplication: only rNew (created_at > fetched_at) should count for agy-gemini.
	if got := CountActiveForPool(active, "antigravity", "agy-gemini", current, snapshotFetchedAt, "agy-usage-json"); got != 1 {
		t.Fatalf("CountActiveForPool = %d, want 1 (rOld=%v should be ignored, rNew=%v counted)", got, rOld.CreatedAt, rNew.CreatedAt)
	}
	// When Source == "none", all non-expired reservations count.
	if got := CountActiveForPool(active, "antigravity", "agy-gemini", current, snapshotFetchedAt, "none"); got != 2 {
		t.Fatalf("CountActiveForPool(source=none) = %d, want 2", got)
	}

	// PruneSuperseded for agy-gemini at t0+1m removes rOld, keeps rNew and rOther.
	pruned, err := st.PruneSuperseded("antigravity", map[string]time.Time{
		"agy-gemini": snapshotFetchedAt,
	})
	if err != nil {
		t.Fatalf("PruneSuperseded: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("PruneSuperseded pruned = %d, want 1", pruned)
	}

	remaining, err := st.Active()
	if err != nil {
		t.Fatalf("Active after prune: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("expected 2 remaining reservations (rNew, rOther), got %d", len(remaining))
	}
	ids := map[string]bool{remaining[0].ID: true, remaining[1].ID: true}
	if !ids[rNew.ID] || !ids[rOther.ID] {
		t.Fatalf("unexpected remaining IDs: %+v", remaining)
	}
}

func TestTryFileLockNonBlockingDeduplication(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "refresh-antigravity.lock")

	release1, acquired1, err := TryFileLock(lockPath)
	if err != nil || !acquired1 {
		t.Fatalf("first TryFileLock = (%v, %v), want (true, nil)", acquired1, err)
	}

	// Second concurrent attempt must fail immediately without blocking.
	release2, acquired2, err := TryFileLock(lockPath)
	if err != nil || acquired2 || release2 != nil {
		t.Fatalf("second TryFileLock while locked = (%v, %v), want (false, nil)", acquired2, err)
	}

	if err := release1(); err != nil {
		t.Fatalf("release1: %v", err)
	}

	// After release, acquiring succeeds again.
	release3, acquired3, err := TryFileLock(lockPath)
	if err != nil || !acquired3 {
		t.Fatalf("third TryFileLock after release = (%v, %v), want (true, nil)", acquired3, err)
	}
	_ = release3()
}
