//go:build !unix

package store

import (
	"sync"
)

var (
	fallbackMu    sync.Mutex
	fallbackLocks = map[string]*sync.Mutex{}
)

func getFallbackLock(lockPath string) *sync.Mutex {
	fallbackMu.Lock()
	defer fallbackMu.Unlock()
	m, ok := fallbackLocks[lockPath]
	if !ok {
		m = &sync.Mutex{}
		fallbackLocks[lockPath] = m
	}
	return m
}

func WithFileLock(lockPath string, fn func() error) error {
	m := getFallbackLock(lockPath)
	m.Lock()
	defer m.Unlock()
	return fn()
}

func TryFileLock(lockPath string) (func() error, bool, error) {
	m := getFallbackLock(lockPath)
	if !m.TryLock() {
		return nil, false, nil
	}
	return func() error {
		m.Unlock()
		return nil
	}, true, nil
}
