package tymux

import (
	"fmt"
	"path/filepath"
	"sync"

	"github.com/gofrs/flock"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
)

// tymuxdHoldersFileName is share-locked by every server using this config dir's daemon, so a
// shutting-down server can tell whether anyone else still does. The kernel drops a dead
// server's lock, so crashes and restarts leave nothing stale.
const tymuxdHoldersFileName = "tymuxd.holders"

var (
	holdersMu sync.Mutex
	holders   = map[string]*flock.Flock{} // by path; guarded by holdersMu
)

// holderLocked returns this process's lock handle for the current config dir. Callers hold holdersMu.
func holderLocked() (*flock.Flock, error) {
	configDir, err := config.GetConfigDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get config directory: %w", err)
	}
	path := filepath.Join(configDir, tymuxdHoldersFileName)
	if holders[path] == nil {
		holders[path] = flock.New(path)
	}
	return holders[path], nil
}

// holdTymuxd records that this process uses the daemon, for the rest of its life. Idempotent.
func holdTymuxd() {
	holdersMu.Lock()
	defer holdersMu.Unlock()
	lock, err := holderLocked()
	if err == nil && !lock.RLocked() {
		_, err = lock.TryRLock()
	}
	if err != nil {
		log.Warn("[tymux] could not register as a tymuxd user", "err", err)
	}
}

// StopOwnedTymuxd is the shutdown form of StopTymuxd: it stops the recorded daemon unless
// another running server uses it.
func StopOwnedTymuxd(reason StopReason) error {
	holdersMu.Lock()
	defer holdersMu.Unlock()
	lock, err := holderLocked()
	if err != nil {
		return err
	}
	alone, err := lock.TryLock() // upgrades this process's own shared lock
	if err != nil {
		return fmt.Errorf("failed to lock tymuxd holders file: %w", err)
	}
	if !alone {
		log.Info("[tymux] another running server uses tymuxd, leaving it")
		return lock.Unlock()
	}
	defer func() { _ = lock.Unlock() }()
	return StopTymuxd(reason)
}
