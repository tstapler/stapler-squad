// Package pisession owns the pi coding-agent state of one session: the pi session data,
// the status-only `pi --mode json` subprocess and its event stream. session/instance holds a
// State by value and hands it out from Pi(). It never imports session/instance or server.
package pisession

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/programkind"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

// Host is what Start and Stop read from the session that owns the State. Each method is
// read at the moment it is needed, so it must return the live value.
type Host interface {
	// Title names the session in log lines and keys the status registrar.
	Title() string
	// Program is the configured program command the status subprocess runs.
	Program() string
	// Path is the working directory of the status subprocess.
	Path() string
	// StatusRegistrar is nil (not a nil pointer) when no status manager is set.
	StatusRegistrar() Registrar
	// MayRun is false for a session that is destroyed, archived or not started.
	MayRun() bool
	// SessionIDChanged asks for a newly chosen pi session ID to be persisted. It must not block.
	SessionIDChanged()
}

// Registrar is where a running status source is published; *statusmgr.InstanceStatusManager
// satisfies it.
type Registrar interface {
	RegisterPiStatusSource(title string, source statusmgr.PiSource)
	UnregisterPiStatusSource(title string)
}

// State is one session's pi state, held by value on the session. The zero value has no pi
// session data and no running status source.
type State struct {
	// session holds the pi session ID the interactive pi is launched with (--session-id), for
	// resume-on-restart. Guarded by sessionMu, not the session's lock.
	session *domain.PiSessionData
	// sessionMu protects session: launches choose the ID while saves and restarts read it.
	sessionMu sync.Mutex
	// supportedOverride replaces the pi-support feature flag in tests, which must not write the
	// process-global flag.
	supportedOverride *bool

	// statusSrc holds the status-only subprocess. Set by Start, cleared by Stop.
	// atomic.Pointer since Start/Stop can race concurrent Running reads.
	statusSrc atomic.Pointer[PiStatusSource]

	// startMu serializes Start, Stop and Rekey. Without it two Starts can both spawn
	// a subprocess and a Stop can miss the one an in-flight Start is about to store.
	startMu sync.Mutex
	// starting is true while a Start is in flight, so Running() reports it.
	starting atomic.Bool
	// registeredAs is the title statusSrc is registered under; guarded by startMu.
	registeredAs string
}

// Supported reports whether a NEW Start should happen for program: it must
// resolve to pi and the pi-support feature flag must be enabled. Checked only
// before starting (Bug 2 fix) -- stopping instead routes on Running() (live
// registration state), so a running PiStatusSource always gets stopped
// regardless of a mid-flight flag flip. Re-checking the flag at stop time was
// the bug: disabling pi-support while a pi session's PiStatusSource was still
// running left it un-Stop()-ed, leaking its subprocess and goroutines.
func (s *State) Supported(program string) bool {
	if s.supportedOverride != nil {
		return programkind.IsPi(program) && *s.supportedOverride
	}
	return programkind.IsPi(program) && config.LoadConfig().GetFeatureFlag(config.FeaturePiSupport)
}

// Running reports whether a PiStatusSource is registered or being started.
func (s *State) Running() bool {
	// starting first: Start stores statusSrc before it clears starting.
	return s.starting.Load() || s.statusSrc.Load() != nil
}

// Start launches the status-only `pi --mode json` subprocess and registers it
// with the host's status registrar, if there is one. A no-op if a source is
// already registered or the host may not run one.
//
// startMu is held for the entire check-then-act sequence; see its doc comment.
func (s *State) Start(host Host) error {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	s.starting.Store(true)
	defer s.starting.Store(false)

	// Checked after starting is set: a retiring caller either sees Running() and
	// waits in Stop, or retired the host early enough to be seen here.
	if !host.MayRun() {
		log.Debug("instance may not run, refusing to start pi status source", "session", host.Title())
		return nil
	}
	if s.statusSrc.Load() != nil {
		log.Debug("pi status source already exists for instance", "session", host.Title())
		return nil
	}

	registrar := host.StatusRegistrar()
	if registrar == nil {
		log.Debug("no status manager set for instance, skipping pi status source", "session", host.Title())
		return nil
	}

	src := NewPiStatusSource(host.Title(), s.commandFactory(host.Program(), host.Path()))
	if err := src.Start(); err != nil {
		return err
	}

	s.statusSrc.Store(src)
	s.registeredAs = host.Title()
	registrar.RegisterPiStatusSource(s.registeredAs, src)

	log.Info("started pi status source for instance", "session", s.registeredAs)
	return nil
}

// Rekey moves a running source's registration to the host's current title after a rename.
func (s *State) Rekey(host Host) {
	s.startMu.Lock()
	defer s.startMu.Unlock()

	src, title := s.statusSrc.Load(), host.Title()
	registrar := host.StatusRegistrar()
	if src == nil || registrar == nil || title == s.registeredAs {
		return
	}
	registrar.UnregisterPiStatusSource(s.registeredAs)
	s.registeredAs = title
	registrar.RegisterPiStatusSource(title, src)
}

// Stop stops and unregisters the status subprocess, if one is running. Safe to
// call even when no source was ever started. Waits for an in-flight Start.
func (s *State) Stop(host Host) {
	src := s.detach(host)
	if src == nil {
		return
	}
	src.Stop()

	log.Info("stopped pi status source for instance", "session", host.Title())
}

// detach removes and unregisters the running source, if any, for the caller to stop.
func (s *State) detach(host Host) *PiStatusSource {
	s.startMu.Lock()
	defer s.startMu.Unlock()

	src := s.statusSrc.Swap(nil)
	if src == nil {
		return nil
	}
	if registrar := host.StatusRegistrar(); registrar != nil {
		title := s.registeredAs
		if title == "" { // installed by SetSourceForTest
			title = host.Title()
		}
		registrar.UnregisterPiStatusSource(title)
	}
	s.registeredAs = ""
	return src
}

// commandFactory builds the piCommandFactory used to (re)launch the status-only
// pi subprocess: `<program> --mode json [--session <id>]`, run in path.
//
// This is a SEPARATE pi invocation from the tmux-launched interactive session,
// not an attachment to it — pi's `--mode json` output mode was only verified
// (Phase 1 spike) as a fresh, non-interactive invocation; there is no confirmed
// way to attach a `--mode json` stream to an already-running interactive pi
// process. A pi session with pi-support enabled therefore costs two live pi
// processes for its lifetime (see plan.md Task 5.2.1c). If pi later adds a way
// to attach to an existing session's event stream, this factory is the place to
// switch to it.
func (s *State) commandFactory(program, path string) piCommandFactory {
	return func() *exec.Cmd {
		// No session flag: this run is not the interactive session, and `pi --session <id>`
		// exits 1 for an ID with no file, which would leave the source relaunching to StatusError.
		args := []string{"--mode", "json"}
		// context.Background(): this subprocess outlives any single request
		// and is torn down by PiStatusSource.Stop() calling cmd.Process.Kill()
		// directly (not via context cancellation) -- same convention as
		// session/procbackend/native_process_manager.go's managed subprocess.
		cmd := safeexec.CommandContext(context.Background(), program, args...) //nolint:gosec // program is the operator-configured program command, same trust boundary as the tmux-launched invocation (buildPiCommand)
		if path != "" {
			cmd.Dir = path
		}
		return cmd
	}
}

// SessionID returns the pi session ID, "" when there is no pi session data.
func (s *State) SessionID() string {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if s.session == nil {
		return ""
	}
	return s.session.SessionID
}

// EnsureSessionID returns the session's pi session ID, choosing a new one when there is none.
// created reports that it chose one, which the caller should persist.
//
// stapler-squad owns this ID and passes it to the interactive pi as --session-id (see
// launch.buildPiCommand), so it never has to be discovered from a running pi. The status-only
// `pi --mode json` run is a different pi process with its own throwaway session, so its header
// ID is deliberately not recorded.
func (s *State) EnsureSessionID() (id string, created bool) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if s.session != nil && s.session.SessionID != "" {
		return s.session.SessionID, false
	}
	if s.session == nil {
		s.session = &domain.PiSessionData{}
	}
	s.session.SessionID = newSessionID()
	s.session.LastAttached = time.Now()
	return s.session.SessionID, true
}

// newSessionID is a random UUID (version 4) in the dashed form pi's own IDs take, which
// validSessionID accepts.
func newSessionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("pisession: no randomness for a session ID: " + err.Error()) // crypto/rand does not fail on supported platforms
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// piSessionDirs lists where pi keeps session files. pi (config.js, session-manager.js,
// main.js) stores them as <sessionDir>/<timestamp>_<id>.jsonl, where sessionDir is, in order:
// $PI_CODING_AGENT_SESSION_DIR when set, else a per-project directory
// <agentDir>/sessions/--<cwd with separators replaced by "-">--, with agentDir =
// $PI_CODING_AGENT_DIR or ~/.pi/agent. A project directory is not derivable from an ID, so
// every one under <agentDir>/sessions is searched. A sessionDir configured in pi's
// settings.json or passed as --session-dir is not known here.
func piSessionDirs() []string {
	if dir := os.Getenv("PI_CODING_AGENT_SESSION_DIR"); dir != "" {
		return []string{expandHome(dir)}
	}
	agentDir := os.Getenv("PI_CODING_AGENT_DIR")
	if agentDir != "" {
		agentDir = expandHome(agentDir)
	} else if home, err := os.UserHomeDir(); err == nil {
		agentDir = filepath.Join(home, ".pi", "agent")
	} else {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(agentDir, "sessions"))
	if err != nil {
		return nil
	}
	dirs := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, filepath.Join(agentDir, "sessions", entry.Name()))
		}
	}
	return dirs
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

// validSessionID is pi's own rule for an ID (session-manager.js assertValidSessionId): letters,
// digits, '.', '-' and '_', starting and ending with a letter or digit. It also keeps path
// separators and glob characters out of the file lookup.
func validSessionID(id string) bool {
	alnum := func(r byte) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
	}
	if id == "" || !alnum(id[0]) || !alnum(id[len(id)-1]) {
		return false
	}
	for i := 0; i < len(id); i++ {
		if !alnum(id[i]) && !strings.ContainsRune("._-", rune(id[i])) {
			return false
		}
	}
	return true
}

// FindSessionFile returns the path of pi's session file for id, or false when pi has none (pi
// writes the file only once the session has an assistant message). The ID is the one in the
// file's header, which pi also puts after the "_" in the file name. `pi --session-id` searches
// only the working directory's project dir, so a match there wins; otherwise the newest file.
func FindSessionFile(id, cwd string) (string, bool) {
	if !validSessionID(id) {
		return "", false
	}
	projectDir := projectDirName(cwd)
	var best string
	var bestTime time.Time
	for _, dir := range piSessionDirs() {
		matches, err := filepath.Glob(filepath.Join(dir, "*_"+id+".jsonl"))
		if err != nil {
			continue
		}
		for _, match := range matches {
			if !isSessionFileOf(match, id) {
				continue
			}
			if projectDir != "" && filepath.Base(filepath.Dir(match)) == projectDir {
				return match, true
			}
			if info, err := os.Stat(match); err == nil && (best == "" || info.ModTime().After(bestTime)) {
				best, bestTime = match, info.ModTime()
			}
		}
	}
	return best, best != ""
}

// isSessionFileOf reports whether path is named <timestamp>_<id>.jsonl. The timestamp has no
// underscore, so the first one splits it from the ID; a longer ID ending in "_<id>" is not a match.
func isSessionFileOf(path, id string) bool {
	_, rest, ok := strings.Cut(strings.TrimSuffix(filepath.Base(path), ".jsonl"), "_")
	return ok && rest == id
}

// projectDirName is the directory pi keeps cwd's sessions in (session-manager's safePath):
// "--" + cwd without its leading separator and with separators and ':' as '-' + "--".
func projectDirName(cwd string) string {
	if cwd == "" {
		return ""
	}
	cwd = strings.TrimPrefix(strings.TrimPrefix(cwd, "/"), `\`)
	return "--" + strings.NewReplacer("/", "-", `\`, "-", ":", "-").Replace(cwd) + "--"
}

// Forget drops the pi session, for a restart that cannot reuse it (its project directory
// changed); the next launch chooses a new ID.
func (s *State) Forget() {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	s.session = nil
}

// WithSession runs fn on the pi session data under its lock, allocating it first
// when nil (the Pi history adapter's Export stamps a fresh session ID).
func (s *State) WithSession(fn func(*domain.PiSessionData)) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if s.session == nil {
		s.session = &domain.PiSessionData{}
	}
	fn(s.session)
}

// SetSessionID records a pi session ID and reports whether it changed. An empty id is ignored.
func (s *State) SetSessionID(id string) bool {
	if id == "" {
		return false
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if s.session != nil && s.session.SessionID == id {
		return false
	}
	if s.session == nil {
		s.session = &domain.PiSessionData{}
	}
	s.session.SessionID = id
	s.session.LastAttached = time.Now()
	return true
}

// Data returns a copy of the pi session data for persistence.
func (s *State) Data() domain.PiSessionData {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if s.session == nil {
		return domain.PiSessionData{}
	}
	return *s.session
}

// Restore installs persisted pi session data; data without a session ID is ignored.
func (s *State) Restore(data domain.PiSessionData) {
	if data.SessionID == "" {
		return
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	s.session = &data
}
