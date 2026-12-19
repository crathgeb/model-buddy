package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"time"
)

// DefaultInflightTTL is the fallback reservation TTL for custom lanes and `record`.
const DefaultInflightTTL = 10 * time.Minute

// Reservation tracks a single short-TTL in-flight dispatch against a harness pool.
type Reservation struct {
	ID        string    `json:"id"`
	Harness   string    `json:"harness"`
	Pool      string    `json:"pool"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// InflightFile is the on-disk schema of inflight.json.
type InflightFile struct {
	Reservations []Reservation `json:"reservations"`
}

// InflightStore manages flock-protected read-prune-modify-write operations on inflight.json.
type InflightStore struct {
	Paths Paths
	Now   func() time.Time
}

// NewInflightStore creates an InflightStore backed by paths.
func NewInflightStore(paths Paths) *InflightStore {
	return &InflightStore{
		Paths: paths,
		Now:   time.Now,
	}
}

func (s *InflightStore) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func newReservationID() (string, error) {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate reservation id: %w", err)
	}
	return "res_" + hex.EncodeToString(buf[:]), nil
}

func (s *InflightStore) loadUnlocked() (InflightFile, error) {
	var data InflightFile
	err := ReadJSON(s.Paths.InflightFile(), &data)
	if errors.Is(err, os.ErrNotExist) {
		return InflightFile{Reservations: []Reservation{}}, nil
	}
	if err != nil {
		return InflightFile{}, err
	}
	if data.Reservations == nil {
		data.Reservations = []Reservation{}
	}
	return data, nil
}

func (s *InflightStore) saveUnlocked(data InflightFile) error {
	if data.Reservations == nil {
		data.Reservations = []Reservation{}
	}
	return AtomicWriteJSON(s.Paths.InflightFile(), data, FilePerm)
}

// InflightTx provides read/write access to inflight.json while holding inflight.lock.
type InflightTx struct {
	store *InflightStore
	now   time.Time
	data  InflightFile
	dirty bool
}

// Active returns all non-expired reservations currently in the transaction view.
func (tx *InflightTx) Active() []Reservation {
	active := make([]Reservation, 0, len(tx.data.Reservations))
	for _, r := range tx.data.Reservations {
		if r.ExpiresAt.After(tx.now) {
			active = append(active, r)
		}
	}
	return active
}

// Add appends a new reservation in the locked transaction view.
func (tx *InflightTx) Add(harness, pool string, ttl time.Duration) (Reservation, error) {
	if ttl <= 0 {
		ttl = DefaultInflightTTL
	}
	id, err := newReservationID()
	if err != nil {
		return Reservation{}, err
	}

	active := tx.Active()
	created := Reservation{
		ID:        id,
		Harness:   harness,
		Pool:      pool,
		CreatedAt: tx.now,
		ExpiresAt: tx.now.Add(ttl),
	}
	tx.data.Reservations = append(active, created)
	tx.dirty = true
	return created, nil
}

// WithLock executes fn while holding the exclusive flock on inflight.lock,
// persisting any mutations atomically before releasing the lock.
func (s *InflightStore) WithLock(fn func(tx *InflightTx) error) error {
	return WithFileLock(s.Paths.InflightLockFile(), func() error {
		now := s.now()
		data, err := s.loadUnlocked()
		if err != nil {
			return err
		}
		tx := &InflightTx{
			store: s,
			now:   now,
			data:  data,
		}
		if err := fn(tx); err != nil {
			return err
		}
		if tx.dirty {
			return s.saveUnlocked(tx.data)
		}
		return nil
	})
}

// Add atomically prunes expired reservations, appends a new reservation, and writes inflight.json.
func (s *InflightStore) Add(harness, pool string, ttl time.Duration) (Reservation, error) {
	var created Reservation
	err := s.WithLock(func(tx *InflightTx) error {
		var err error
		created, err = tx.Add(harness, pool, ttl)
		return err
	})
	if err != nil {
		return Reservation{}, err
	}
	return created, nil
}

// Release removes a reservation by ID under exclusive flock.
// It is idempotent: releasing an already-released, expired, or unknown ID returns (false, nil).
func (s *InflightStore) Release(id string) (bool, error) {
	if id == "" {
		return false, nil
	}
	var removed bool
	err := WithFileLock(s.Paths.InflightLockFile(), func() error {
		now := s.now()
		data, err := s.loadUnlocked()
		if err != nil {
			return err
		}

		kept := make([]Reservation, 0, len(data.Reservations))
		changed := false
		for _, r := range data.Reservations {
			if r.ID == id {
				removed = true
				changed = true
				continue
			}
			if !r.ExpiresAt.After(now) {
				changed = true
				continue
			}
			kept = append(kept, r)
		}

		if changed {
			data.Reservations = kept
			return s.saveUnlocked(data)
		}
		return nil
	})
	return removed, err
}

// Active returns all non-expired reservations as of now.
func (s *InflightStore) Active() ([]Reservation, error) {
	var result []Reservation
	err := WithFileLock(s.Paths.InflightLockFile(), func() error {
		now := s.now()
		data, err := s.loadUnlocked()
		if err != nil {
			return err
		}
		result = make([]Reservation, 0, len(data.Reservations))
		for _, r := range data.Reservations {
			if r.ExpiresAt.After(now) {
				result = append(result, r)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// PruneSuperseded removes expired reservations and any reservation for the given harness
// whose pool is in poolsFetched and whose created_at <= fetched_at.
func (s *InflightStore) PruneSuperseded(harness string, poolsFetched map[string]time.Time) (int, error) {
	if len(poolsFetched) == 0 {
		return 0, nil
	}
	var pruned int
	err := WithFileLock(s.Paths.InflightLockFile(), func() error {
		now := s.now()
		data, err := s.loadUnlocked()
		if err != nil {
			return err
		}

		kept := make([]Reservation, 0, len(data.Reservations))
		changed := false
		for _, r := range data.Reservations {
			if !r.ExpiresAt.After(now) {
				changed = true
				continue
			}
			if r.Harness == harness {
				if fetchedAt, ok := poolsFetched[r.Pool]; ok && !fetchedAt.IsZero() && !r.CreatedAt.After(fetchedAt) {
					pruned++
					changed = true
					continue
				}
			}
			kept = append(kept, r)
		}

		if changed {
			data.Reservations = kept
			return s.saveUnlocked(data)
		}
		return nil
	})
	return pruned, err
}

// CountActiveForPool counts active reservations for (harness, pool) that have not been
// superseded by snapshotFetchedAt. When snapshotSource == "none" or snapshotFetchedAt.IsZero(),
// all non-expired reservations for (harness, pool) are counted.
func CountActiveForPool(reservations []Reservation, harness, pool string, now time.Time, snapshotFetchedAt time.Time, snapshotSource string) int {
	count := 0
	dedupBySnapshot := snapshotSource != "none" && !snapshotFetchedAt.IsZero()
	for _, r := range reservations {
		if r.Harness != harness || r.Pool != pool {
			continue
		}
		if !r.ExpiresAt.After(now) {
			continue
		}
		if dedupBySnapshot && !r.CreatedAt.After(snapshotFetchedAt) {
			continue
		}
		count++
	}
	return count
}
