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

func TestCountActiveForPoolCountsAllNonExpiredUntilReleaseOrExpiry(t *testing.T) {
	base := t.TempDir()
	paths := Paths{ConfigDir: filepath.Join(base, "cfg"), StateDir: filepath.Join(base, "state")}

	t0 := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	current := t0
	st := NewInflightStore(paths)
	st.Now = func() time.Time { return current }

	// Reservation created at t0 with 15m TTL.
	r1, err := st.Add("antigravity", "agy-gemini", 15*time.Minute)
	if err != nil {
		t.Fatalf("Add r1: %v", err)
	}
	// Reservation created at t0 + 2m with 2m TTL (expires at t0 + 4m).
	current = t0.Add(2 * time.Minute)
	r2, err := st.Add("antigravity", "agy-gemini", 2*time.Minute)
	if err != nil {
		t.Fatalf("Add r2: %v", err)
	}
	// Reservation on another pool on the same harness.
	current = t0
	rOtherPool, err := st.Add("antigravity", "agy-claude", 15*time.Minute)
	if err != nil {
		t.Fatalf("Add rOtherPool: %v", err)
	}
	// Reservation on another harness.
	rOtherHarness, err := st.Add("claude-code", "claude-main", 15*time.Minute)
	if err != nil {
		t.Fatalf("Add rOtherHarness: %v", err)
	}

	// At t0 + 3m, both r1 and r2 are active for (antigravity, agy-gemini).
	current = t0.Add(3 * time.Minute)
	active, err := st.Active()
	if err != nil {
		t.Fatalf("Active: %v", err)
	}
	if got := CountActiveForPool(active, "antigravity", "agy-gemini", current); got != 2 {
		t.Fatalf("CountActiveForPool(agy-gemini) = %d, want 2 (r1=%s, r2=%s)", got, r1.ID, r2.ID)
	}
	if got := CountActiveForPool(active, "antigravity", "agy-claude", current); got != 1 {
		t.Fatalf("CountActiveForPool(agy-claude) = %d, want 1 (rOtherPool=%s)", got, rOtherPool.ID)
	}
	if got := CountActiveForPool(active, "claude-code", "claude-main", current); got != 1 {
		t.Fatalf("CountActiveForPool(claude-main) = %d, want 1 (rOtherHarness=%s)", got, rOtherHarness.ID)
	}

	// Advancing past r2's ExpiresAt (t0 + 4m): CountActiveForPool ignores expired r2 even on an unpruned slice.
	atExpiry := t0.Add(4 * time.Minute)
	if got := CountActiveForPool(active, "antigravity", "agy-gemini", atExpiry); got != 1 {
		t.Fatalf("CountActiveForPool at r2 expiry = %d, want 1", got)
	}

	// Explicitly releasing r1 drops active count for agy-gemini to 0.
	current = atExpiry
	removed, err := st.Release(r1.ID)
	if err != nil || !removed {
		t.Fatalf("Release(r1) = (%v, %v), want (true, nil)", removed, err)
	}
	remaining, err := st.Active()
	if err != nil {
		t.Fatalf("Active after release: %v", err)
	}
	if got := CountActiveForPool(remaining, "antigravity", "agy-gemini", current); got != 0 {
		t.Fatalf("CountActiveForPool after release + expiry = %d, want 0", got)
	}
	if len(remaining) != 2 {
		t.Fatalf("expected 2 remaining reservations (rOtherPool, rOtherHarness), got %d", len(remaining))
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
