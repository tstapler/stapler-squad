package launch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/programkind"
)

// TrustStore records that claude has been pre-authorized to skip its
// interactive first-run "trust this folder?" dialog for a directory.
// MarkTrusted is idempotent and best-effort: implementations return an error
// only for genuine I/O/parse failures, never for "already trusted".
//
// Two implementations: fileTrustStore (production default) persists
// into Claude Code's own ~/.claude.json, so a decision made here is honored
// by every claude invocation on the machine, not just stapler-squad's.
// memoryTrustStore (test default) never touches disk. See
// State.trustStore's doc comment for how the choice between them is made.
type TrustStore interface {
	MarkTrusted(dir string) error
}

// fileTrustStore is TrustStore's real, disk-backed
// implementation: it pre-seeds ~/.claude.json's
// projects[absDir].hasTrustDialogAccepted, mirroring exactly what Claude Code
// itself writes there after a human answers the dialog once interactively --
// the same trust record, just written proactively by the tool that's about
// to launch claude instead of collected reactively from a person at a
// keyboard that, in an automated/workflow-run session, isn't there.
type fileTrustStore struct{}

// MarkTrusted implements TrustStore. Preserves every other key in the
// file and in the target project's own entry, touching only
// hasTrustDialogAccepted.
func (fileTrustStore) MarkTrusted(dir string) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("failed to resolve absolute path for %q: %w", dir, err)
	}

	path, err := claudeGlobalConfigPath()
	if err != nil {
		return fmt.Errorf("failed to resolve claude config path: %w", err)
	}

	raw, err := os.ReadFile(path) //nolint:gosec -- fixed path under $HOME, not user-controlled
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to read %s: %w", path, err)
	}

	root := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &root); err != nil {
			return fmt.Errorf("failed to parse %s: %w", path, err)
		}
	}

	projects, _ := root["projects"].(map[string]any)
	if projects == nil {
		projects = map[string]any{}
	}
	entry, _ := projects[absDir].(map[string]any)
	if entry == nil {
		entry = map[string]any{}
	}
	if trusted, ok := entry["hasTrustDialogAccepted"].(bool); ok && trusted {
		return nil // already trusted -- skip the rewrite
	}
	entry["hasTrustDialogAccepted"] = true
	projects[absDir] = entry
	root["projects"] = projects

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal %s: %w", path, err)
	}

	// Write via temp file + rename: ~/.claude.json is read by every claude
	// invocation on the machine (not just stapler-squad's), so a crash
	// mid-write must never leave it truncated or corrupt.
	tmp := path + ".tmp-" + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return fmt.Errorf("failed to write temp file for %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("failed to rename temp file into %s: %w", path, err)
	}
	return nil
}

// claudeGlobalConfigPath returns the path to Claude Code's own global config
// file (~/.claude.json), where it persists per-project settings including the
// one-time workspace-trust decision.
func claudeGlobalConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve home directory: %w", err)
	}
	return filepath.Join(home, ".claude.json"), nil
}

// memoryTrustStore is TrustStore's in-memory implementation: never touches
// disk, so it's safe as the default for `go test` binaries.
type memoryTrustStore struct {
	mu      sync.Mutex
	trusted map[string]bool
}

func newMemoryTrustStore() *memoryTrustStore {
	return &memoryTrustStore{trusted: map[string]bool{}}
}

// MarkTrusted implements TrustStore.
func (s *memoryTrustStore) MarkTrusted(dir string) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("failed to resolve absolute path for %q: %w", dir, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trusted[absDir] = true
	return nil
}

// IsTrusted reports whether MarkTrusted has recorded dir. Test-only helper —
// production code never needs to read this back.
func (s *memoryTrustStore) IsTrusted(dir string) bool {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.trusted[absDir]
}

// SetTrustStore replaces the default store, for a test that asserts on what got trusted.
func (s *State) SetTrustStore(store TrustStore) {
	s.trustMu.Lock()
	defer s.trustMu.Unlock()
	s.trust = store
}

// trustStore returns the session's TrustStore, lazily defaulting on first use:
// fileTrustStore in production, memoryTrustStore under
// config.IsIsolatedInstance() (true for every `go test` binary via
// IsTestMode(), plus named/STAPLER_SQUAD_TEST_DIR instances). This is the
// single place that default lives.
//
// This exists because ~/.claude.json is real, shared, developer-machine
// state outside every one of this app's own isolation mechanisms (unlike
// ~/.stapler-squad, it has no STAPLER_SQUAD_* override) -- plenty of tests
// start real claude-program sessions, and those must never write to the
// developer's real Claude Code config.
func (s *State) trustStore() TrustStore {
	s.trustMu.Lock()
	defer s.trustMu.Unlock()
	if s.trust == nil {
		if config.IsIsolatedInstance() {
			s.trust = newMemoryTrustStore()
		} else {
			s.trust = fileTrustStore{}
		}
	}
	return s.trust
}

// MarkWorkingDirTrusted pre-trusts workingDir() for claude sessions only -- see
// TrustStore's doc comment. No-op for every other agent (aider, pi, ...), none
// of which read ~/.claude.json. Logs and continues on failure rather than
// propagating it: this is a startup-latency optimization (skip a dialog) at
// worst, never something session creation should fail over.
func (s *State) MarkWorkingDirTrusted(title, program string, workingDir func() string) {
	if !programkind.IsClaude(program) {
		return
	}
	dir := workingDir()
	if dir == "" {
		return
	}
	if err := s.trustStore().MarkTrusted(dir); err != nil {
		log.Warn("failed to pre-trust working directory for claude", "session", title, "path", dir, "err", err)
	}
}
