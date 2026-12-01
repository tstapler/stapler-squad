// Package pisession owns the pi coding-agent state of one session: the pi session data,
// the status-only `pi --mode json` subprocess and its event stream. session/instance holds a
// State by value and hands it out from Pi(). It never imports session/instance or server.
package pisession

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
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
	// SessionIDChanged asks for the new pi session ID to be persisted. It is called from the
	// subprocess reader, which Stop joins, so it must not block.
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
	// session holds pi-coding-agent session information for resume-on-restart.
	// Guarded by sessionMu, not the session's lock.
	session *domain.PiSessionData
	// sessionMu protects session. SetSessionID is called from PiStatusSource's
	// reader goroutine (via the onSessionID callback) while saves and restarts
	// read it.
	sessionMu sync.Mutex
	// sessionExists reports whether pi has a session file for an ID; nil means the real check.
	sessionExists func(id string) bool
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
	// Wire the "session" header event's ID back to this State so a later
	// restart can inject --session <id> and actually resume. Must be set before
	// Start() -- see SetOnSessionIDCallback's doc comment.
	src.SetOnSessionIDCallback(func(id string) {
		if s.SetSessionID(id) && s.resumable(id) {
			host.SessionIDChanged()
		}
	})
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
	// Only an ID pi can resume: the status-only run reports an ID but writes no session file,
	// and `pi --session <id>` exits 1 for an ID without one.
	sessionID := s.ResumableSessionID()

	return func() *exec.Cmd {
		args := []string{"--mode", "json"}
		if sessionID != "" {
			args = append(args, "--session", sessionID)
		}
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

// SessionFilePath is where pi keeps the session with this ID.
func SessionFilePath(id string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".pi", "sessions", id+".jsonl"), nil
}

func (s *State) resumable(id string) bool {
	if id == "" {
		return false
	}
	if s.sessionExists != nil {
		return s.sessionExists(id)
	}
	path, err := SessionFilePath(id)
	if err != nil {
		return false
	}
	_, statErr := os.Stat(path)
	return statErr == nil
}

// ResumableSessionID is the session ID when pi has a session file for it, "" otherwise. Only
// such an ID may be passed to `pi --session` or persisted.
func (s *State) ResumableSessionID() string {
	if id := s.SessionID(); s.resumable(id) {
		return id
	}
	return ""
}

// PersistableData is the pi session data when its ID is resumable, empty otherwise.
func (s *State) PersistableData() domain.PiSessionData {
	data := s.Data()
	if !s.resumable(data.SessionID) {
		return domain.PiSessionData{}
	}
	return data
}

// Forget drops the pi session, for a restart that cannot resume it.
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

// SetSessionID records the real pi session UUID observed from the status
// subprocess's "session" header event, so a later restart can resume the
// conversation, and reports whether it changed. An empty id is ignored.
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
