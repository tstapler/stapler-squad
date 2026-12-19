package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services"
	"github.com/tstapler/stapler-squad/server/services/secretscan"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/gitprovider"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/instancestore"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/movestore"
	"github.com/tstapler/stapler-squad/session/movetranscript"
	"github.com/tstapler/stapler-squad/session/peertunnel"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// moveReconcileInterval is how often the reconciler sweeps; it is cheap and idempotent.
const moveReconcileInterval = time.Minute

// moveRemoteTimeoutEnv overrides movegit.DefaultRemoteTimeout, e.g. "10m" for a large first push
// over a slow link. An unparsable or non-positive value is ignored.
const moveRemoteTimeoutEnv = "STAPLER_SQUAD_MOVE_REMOTE_TIMEOUT"

func moveRemoteTimeout(getenv func(string) string) time.Duration {
	d, err := time.ParseDuration(getenv(moveRemoteTimeoutEnv))
	if err != nil || d <= 0 {
		return 0
	}
	return d
}

// moveCodeTransportEnv sets the default code transport for moves that name none: origin (the
// default), peer-bundle, rsync or auto. A move names its own through the RPC's code_transport.
const moveCodeTransportEnv = "STAPLER_SQUAD_MOVE_CODE_TRANSPORT"

// moveTransports is the registry of code transports besides origin. A new transport is one new
// file and one line here.
func moveTransports(git *movegit.Git, host interface {
	Dir(uuid movespec.SessionUUID) (string, bool)
	TargetPaths(req sessionmove.FetchRequest) (repoDir, worktree string, err error)
}, getenv func(string) string) []sessionmove.CodeTransport {
	sides := packSides{Ops: git, SourceDir: host.Dir, TargetPaths: host.TargetPaths}
	return []sessionmove.CodeTransport{
		peerBundleTransport{packSides: sides},
		rsyncTransport{packSides: sides, TargetSpec: getenv(moveRsyncTargetEnv), Rsh: getenv(moveRsyncRshEnv), Budget: moveRemoteTimeout(getenv)},
	}
}

// SessionMoveBoot gathers what the running server owns that the move needs.
type SessionMoveBoot struct {
	ConfigDir string
	Identity  hostclaim.HostIdentity
	Registry  *hostclaim.HostRegistry
	Storage   *session.Storage
	Sessions  *services.SessionService
	// ClaudeProjectsDir is where Claude keeps conversations; defaults to ~/.claude/projects.
	ClaudeProjectsDir string
	DialContext       func(ctx context.Context, network, addr string) (net.Conn, error)
	// Bind receives the move service and store for the RPC handler; nil skips it.
	Bind func(*sessionmove.Service, *movestore.Moves)
}

// WireSessionMove builds the adapters, registers the move routes (404 until both config-only
// flags are on), re-enters in-flight moves and starts the reconciler. It returns the service so
// callers can start a move.
func WireSessionMove(ctx context.Context, mux *http.ServeMux, b SessionMoveBoot) (*sessionmove.Service, error) {
	moves := movestore.New(b.Storage.GetEntClient(), movestore.Ports{ArchiveSessionTx: instancestore.ArchiveSessionTx})
	host := b.Sessions.NewMoveHost(moves, filepath.Join(b.ConfigDir, "worktrees"))
	git := &movegit.Git{Backend: gitprovider.Backend(), Scanner: secretFileScanner{}, RemoteTimeout: moveRemoteTimeout(os.Getenv)}

	quiescer := liveMoveQuiescer{
		Pane: host, Committer: git, Dir: host.Dir,
		Transcript: func(uuid movespec.SessionUUID) string { return host.TranscriptPath(ctx, uuid) },
		ExpectsTranscript: func(uuid movespec.SessionUUID) bool {
			inst, ok := host.Find(string(uuid))
			return ok && programKindOf(inst.Snapshot().Program).CarriesClaudeTranscript()
		},
	}
	source := liveMoveSource{
		Lookup: func(uuid string) (moveLiveInstance, bool) {
			inst, ok := host.Find(uuid)
			if !ok {
				return nil, false
			}
			return inst, true
		},
		Q: quiescer,
		Revive: func(c context.Context, uuid movespec.SessionUUID) error {
			return host.Restart(c, uuid)
		},
	}
	placer := claudeTranscriptPlacer{ProjectsDir: b.projectsDir()}
	target := liveMoveTarget{Host: host, Transcripts: placer}
	revival := &liveMoveRevival{Host: host, Git: git, Transcripts: placer, StateDir: filepath.Join(b.ConfigDir, "move-revive")}
	code := liveMoveCode{
		Ops:         git,
		SourceDir:   host.Dir,
		MoveDir:     func(c context.Context, id movespec.MoveID) (string, bool) { return host.MoveDir(c, moves, id) },
		TargetPaths: host.TargetPaths,

		FetchedWorktree: host.FetchedWorktree,
	}
	svc, err := RegisterSessionMove(mux, SessionMoveConfig{
		ConfigDir: b.ConfigDir, Identity: b.Identity, Registry: b.Registry, Moves: moves,
		Session: newMoveSessionPort(source, target), Code: code,
		Transports: moveTransports(git, host, os.Getenv), DefaultTransport: os.Getenv(moveCodeTransportEnv), DialContext: b.DialContext, Route: peertunnel.NewRoutes(b.ConfigDir).Lookup,
		Tomb: revival,
	})
	if err != nil {
		return nil, err
	}
	if b.Bind != nil {
		b.Bind(svc, moves)
	}
	if svc.Enabled() {
		if err := svc.Recover(ctx); err != nil {
			log.Warn("session move recovery reported errors", "err", err)
		}
	}
	go runMoveReconciler(ctx, sessionmove.Reconciler{Svc: svc, Inv: host})
	return svc, nil
}

// BindSessionMove attaches the move service to the SessionMoveService handler.
func (s *Server) BindSessionMove(svc *sessionmove.Service, store *movestore.Moves) {
	if s.moveRPC != nil {
		s.moveRPC.Bind(svc, store)
	}
}

func (b SessionMoveBoot) projectsDir() string {
	if b.ClaudeProjectsDir != "" {
		return b.ClaudeProjectsDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
}

func runMoveReconciler(ctx context.Context, r sessionmove.Reconciler) {
	t := time.NewTicker(moveReconcileInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			findings, err := r.Run(ctx)
			if err != nil {
				log.Warn("session move reconcile failed", "err", err)
			}
			for _, f := range findings {
				log.Warn("session move reconcile finding", "kind", f.Kind, "session", f.Session, "move", f.MoveID, "detail", f.Detail)
			}
		}
	}
}

// secretFileScanner flags files whose first bytes match a known secret pattern. It returns
// paths only, never matched text.
type secretFileScanner struct{}

func (secretFileScanner) ScanFiles(_ context.Context, root string, relPaths []string) ([]string, error) {
	var flagged []string
	for _, rel := range relPaths {
		raw, err := readHead(filepath.Join(root, rel), 4096)
		if err != nil {
			return nil, fmt.Errorf("scan %s: %w", rel, err)
		}
		if secretscan.ScanForSecrets(string(raw)).Found {
			flagged = append(flagged, rel)
		}
	}
	return flagged, nil
}

func readHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // deleted in the working tree: nothing to leak
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, n)
	read, err := f.Read(buf)
	if err != nil && read == 0 {
		return nil, nil //nolint:nilerr // an empty file has no secret
	}
	return buf[:read], nil
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// claudeTranscriptPlacer copies a bundle transcript to where Claude resumes it from:
// <projects>/<worktree path with every non-alphanumeric byte as "-">/<conversation id>.jsonl.
type claudeTranscriptPlacer struct{ ProjectsDir string }

func (p claudeTranscriptPlacer) Place(_ context.Context, in sessionmove.ImportedSession) error {
	id := in.Projection.ClaudeConversationID
	if id == "" || p.ProjectsDir == "" {
		return fmt.Errorf("sessionmove: no conversation id or projects dir to place a transcript")
	}
	dir := filepath.Join(p.ProjectsDir, nonAlnum.ReplaceAllString(in.WorktreePath, "-"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := os.ReadFile(in.TranscriptPath)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, id+".jsonl"), raw, 0o600)
}

// layout is the Claude home the revival swaps transcripts in. ProjectsDir must be <home>/projects,
// the layout Claude itself uses; anything else cannot be revived into.
func (p claudeTranscriptPlacer) layout() (movetranscript.Layout, error) {
	if filepath.Base(p.ProjectsDir) != "projects" {
		return movetranscript.Layout{}, fmt.Errorf("sessionmove: claude projects dir %q is not <home>/projects", p.ProjectsDir)
	}
	return movetranscript.Layout{ClaudeHome: filepath.Dir(p.ProjectsDir)}, nil
}

// Replace places the bundle transcript for the held worktree, keeping the old one as <id>.jsonl.orig
// when it is a byte prefix of the incoming one and refusing otherwise.
func (p claudeTranscriptPlacer) Replace(worktree string, in sessionmove.ImportedSession) (movetranscript.PlaceResult, error) {
	l, err := p.layout()
	if err != nil {
		return movetranscript.PlaceResult{}, err
	}
	f, err := os.Open(in.TranscriptPath)
	if err != nil {
		return movetranscript.PlaceResult{}, err
	}
	defer func() { _ = f.Close() }()
	return l.Place(worktree, in.Projection.ClaudeConversationID, f, movetranscript.PlaceOptions{Replace: true})
}

// State reports whether the worktree already has a transcript for the conversation, and a
// kept-aside .orig beside it.
func (p claudeTranscriptPlacer) State(worktree, conversationID string) (transcript, orig bool, err error) {
	l, err := p.layout()
	if err != nil {
		return false, false, err
	}
	path, err := l.TranscriptPath(worktree, conversationID)
	if err != nil {
		return false, false, err
	}
	exists := func(p string) (bool, error) {
		if _, err := os.Lstat(p); err != nil {
			if os.IsNotExist(err) {
				return false, nil
			}
			return false, err
		}
		return true, nil
	}
	if transcript, err = exists(path); err != nil {
		return false, false, err
	}
	orig, err = exists(path + ".orig")
	return transcript, orig, err
}

// Restore undoes Replace: it puts the .orig back, or removes the file Replace created.
func (p claudeTranscriptPlacer) Restore(worktree, conversationID string, created bool) error {
	l, err := p.layout()
	if err != nil {
		return err
	}
	if created {
		return l.RemovePlaced(worktree, conversationID)
	}
	return l.RestoreOrig(worktree, conversationID)
}

// Finalize drops the .orig kept by Replace.
func (p claudeTranscriptPlacer) Finalize(worktree, conversationID string) error {
	l, err := p.layout()
	if err != nil {
		return err
	}
	return l.FinalizeOrig(worktree, conversationID)
}
