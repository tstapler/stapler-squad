package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/tstapler/stapler-squad/log"
)

const setupTokenTTL = time.Hour

// SetupTokenDir is the subdirectory inside the config dir that holds the setup token.
// Using a dedicated subdirectory keeps the fsnotify watcher away from the busy root
// state directory, eliminating spurious wakeups from unrelated session state writes.
const SetupTokenDir = "auth"

// SetupTokenFile is the well-known filename written by print-qr-codes and
// watched by the running server.
const SetupTokenFile = "setup-token.json"

// setupTokenRecord is the on-disk representation of a setup token.
type setupTokenRecord struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// SetupManager handles the bootstrap flow: a one-time setup token that
// allows the first passkey to be registered without existing auth.
//
// Tokens are stored in-memory and can be refreshed from a file written by
// the print-qr-codes CLI command. The server watches the file via WatchFile.
type SetupManager struct {
	mu        sync.Mutex
	token     string
	expiresAt time.Time
	used      bool
	fromFile  bool        // the current token was read from, or written to, the token file
	fileGate  func() bool // nil = file tokens are always honoured
}

// SetFileTokenGate makes a token from the setup-token file count only while
// allow returns true. Tokens from Init are not affected.
func (s *SetupManager) SetFileTokenGate(allow func() bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fileGate = allow
}

// usableLocked reports whether the current token is unused and may be honoured.
func (s *SetupManager) usableLocked() bool {
	if s.token == "" || s.used {
		return false
	}
	return !s.fromFile || s.fileGate == nil || s.fileGate()
}

// NewSetupManager creates a SetupManager. Call Init() to generate a token.
func NewSetupManager() *SetupManager {
	return &SetupManager{}
}

// Init generates a new single-use setup token valid for setupTokenTTL and
// holds it in memory. Used at server startup when no passkeys are registered.
func (s *SetupManager) Init() (string, error) {
	token, err := randomHex(16)
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = token
	s.expiresAt = time.Now().Add(setupTokenTTL)
	s.used = false
	s.fromFile = false

	log.Info("auth: setup token generated", "expires_in", "1h")
	return token, nil
}

// GenerateToFile generates a new setup token, writes it to path, and loads it
// into the manager. Called by the print-qr-codes CLI command.
func (s *SetupManager) GenerateToFile(path string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", fmt.Errorf("create setup token dir: %w", err)
	}
	token, err := randomHex(16)
	if err != nil {
		return "", err
	}
	rec := setupTokenRecord{
		Token:     token,
		ExpiresAt: time.Now().Add(setupTokenTTL),
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal setup token: %w", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return "", fmt.Errorf("write setup token file: %w", err)
	}
	s.loadRecord(rec)
	return token, nil
}

// LoadFromFile reads a token from path and loads it into the manager.
func (s *SetupManager) LoadFromFile(path string) error {
	// #nosec G304 -- path is always configDir/SetupTokenDir/SetupTokenFile (see main.go),
	// built from constants and the internal config dir; never network/RPC input.
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read setup token file: %w", err)
	}
	var rec setupTokenRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return fmt.Errorf("parse setup token file: %w", err)
	}
	if rec.Token == "" {
		return fmt.Errorf("setup token file has empty token")
	}
	s.loadRecord(rec)
	log.Info("auth: setup token loaded from file", "expires_at", rec.ExpiresAt.Format(time.RFC3339))
	return nil
}

func (s *SetupManager) loadRecord(rec setupTokenRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = rec.Token
	s.expiresAt = rec.ExpiresAt
	s.used = false
	s.fromFile = true
}

// WatchFile watches path for writes and reloads the token on each change.
// Blocks until ctx is cancelled; intended to be run in a goroutine.
func (s *SetupManager) WatchFile(ctx context.Context, path string) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		log.Warn("auth: setup token watcher", "err", err)
		return
	}
	defer watcher.Close()

	// Watch the directory so we catch file creation events (file may not exist yet).
	dir := dirOf(path)
	if err := watcher.Add(dir); err != nil {
		log.Warn("auth: setup token watcher add dir", "err", err)
		return
	}

	// Also add the file itself if it already exists.
	if _, statErr := os.Stat(path); statErr == nil {
		_ = watcher.Add(path)
		// Load any token that's already on disk.
		if loadErr := s.LoadFromFile(path); loadErr != nil {
			log.Warn("auth: initial setup token load", "err", loadErr)
		}
	}

	log.Info("auth: watching for new setup tokens", "path", path)

	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			if event.Name != path {
				continue
			}
			if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) {
				// Re-add the file on create so we catch future writes.
				_ = watcher.Add(path)
				if loadErr := s.LoadFromFile(path); loadErr != nil {
					log.Warn("auth: reload setup token", "err", loadErr)
				}
			}
			if event.Has(fsnotify.Rename) {
				// Atomic writes (write-to-tmp then rename) remove the inode we
				// were watching. The directory watch will fire a Create event
				// when the new file lands, but we also re-add here in case the
				// file is already present by the time we process the event.
				_ = watcher.Add(path)
				if loadErr := s.LoadFromFile(path); loadErr != nil {
					log.Warn("auth: reload setup token during rename", "err", loadErr)
				}
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			log.Warn("auth: setup token watcher error", "err", err)
		}
	}
}

// IsValid checks whether the candidate token is valid without consuming it.
func (s *SetupManager) IsValid(candidate string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.usableLocked() {
		return false
	}
	if time.Now().After(s.expiresAt) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(s.token), []byte(candidate)) == 1
}

// Consume marks the setup token as used. Call after the full ceremony completes.
func (s *SetupManager) Consume(candidate string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.usableLocked() {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(s.token), []byte(candidate)) != 1 {
		return false
	}
	s.used = true
	return true
}

// IsActive returns true if a valid (unused, non-expired) setup token exists.
func (s *SetupManager) IsActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.usableLocked() && time.Now().Before(s.expiresAt)
}

// dirOf returns the directory containing path.
func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[:i]
		}
	}
	return "."
}
