package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	lockWaitTimeout = 5 * time.Second
	lockStaleAfter  = 30 * time.Second
	lockRetryDelay  = 10 * time.Millisecond
)

// withFileLock serializes registry writers across processes using an atomic
// lock file. Stale locks older than lockStaleAfter are removed.
func withFileLock(path string, fn func() error) error {
	if path == "" {
		return fmt.Errorf("registry path is empty")
	}
	lockPath := path + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0750); err != nil {
		return fmt.Errorf("create lock directory: %w", err)
	}
	deadline := time.Now().Add(lockWaitTimeout)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600) // #nosec G304 -- lock path is derived from the configured routes file
		if err == nil {
			_ = f.Close()
			defer func() { _ = os.Remove(lockPath) }()
			return fn()
		}
		if !os.IsExist(err) {
			return fmt.Errorf("create lock file %s: %w", lockPath, err)
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > lockStaleAfter {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for registry lock %s", lockPath)
		}
		time.Sleep(lockRetryDelay)
	}
}
