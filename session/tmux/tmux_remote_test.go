package tmux

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// TestEnsureRemoteSession_RequiresRemoteRunner verifies EnsureRemoteSession
// refuses to run against the default LocalRunner: the local session-creation
// path (start(), via Start/StartWithCleanup) is the one that already
// implements the equivalent local flow, so EnsureRemoteSession must not be
// silently usable as a second, divergent local code path.
func TestEnsureRemoteSession_RequiresRemoteRunner(t *testing.T) {
	sess := NewTmuxSessionWithDeps("local-only", "sleep 1", MakePtyFactory(), nil)
	err := sess.EnsureRemoteSession(context.Background(), t.TempDir())
	if !errors.Is(err, ErrEnsureRemoteSessionRequiresRemoteRunner) {
		t.Fatalf("EnsureRemoteSession() error = %v, want errors.Is(_, ErrEnsureRemoteSessionRequiresRemoteRunner)", err)
	}
}

type exitStatusError struct{ status int }

func (e exitStatusError) Error() string {
	return fmt.Sprintf("Process exited with status %d", e.status)
}
func (e exitStatusError) ExitStatus() int { return e.status }

// An unreachable host is not a missing session: EnsureRemoteSession must report it as an error
// and must not go on to create anything (or call the directory missing).
func TestEnsureRemoteSession_ShouldReportUnreachable_WhenTheHostCannotBeReached(t *testing.T) {
	t.Parallel()
	runner := &scriptedRemoteRunner{reply: func(string) ([]byte, error) { return nil, errors.New("dial tcp: connection refused") }}
	sess := newRemoteSession(t, "ensure-unreachable", runner)

	err := sess.EnsureRemoteSession(context.Background(), "/srv/work")

	if !errors.Is(err, ErrRemoteUnreachable) {
		t.Fatalf("EnsureRemoteSession() = %v, want ErrRemoteUnreachable", err)
	}
	if errors.Is(err, ErrWorkDirMissing) {
		t.Fatalf("an unreachable host was reported as a missing working directory: %v", err)
	}
	if runner.ran("new-session") {
		t.Fatal("created a session on an unreachable host")
	}
}

func TestEnsureRemoteSession_ShouldReportUnreachable_WhenOnlyTheDirectoryCheckFails(t *testing.T) {
	t.Parallel()
	runner := &scriptedRemoteRunner{reply: func(cmd string) ([]byte, error) {
		if strings.HasPrefix(cmd, "test -d") {
			return nil, errors.New("ssh: connection lost")
		}
		return nil, exitStatusError{1} // has-session: absent
	}}
	sess := newRemoteSession(t, "ensure-dir-unreachable", runner)

	err := sess.EnsureRemoteSession(context.Background(), "/srv/work")

	if !errors.Is(err, ErrRemoteUnreachable) || errors.Is(err, ErrWorkDirMissing) {
		t.Fatalf("EnsureRemoteSession() = %v, want ErrRemoteUnreachable and not ErrWorkDirMissing", err)
	}
}

func TestEnsureRemoteSession_ShouldStillCreate_WhenTheHostAnswersThatTheSessionIsAbsent(t *testing.T) {
	t.Parallel()
	runner := &scriptedRemoteRunner{}
	runner.reply = func(cmd string) ([]byte, error) {
		switch {
		case strings.Contains(cmd, "has-session"):
			if runner.ran("new-session") {
				return nil, nil
			}
			return nil, exitStatusError{1}
		default:
			return nil, nil
		}
	}
	sess := newRemoteSession(t, "ensure-absent", runner)

	if err := sess.EnsureRemoteSession(context.Background(), "/srv/work"); err != nil {
		t.Fatalf("EnsureRemoteSession() = %v, want nil", err)
	}
	if !runner.ran("new-session") {
		t.Fatal("an absent session was not created")
	}
}

// The bool API cannot say "unknown", but it must not remember an unanswered host as "absent":
// the next call has to ask again instead of serving a cached "missing" for the cache TTL.
func TestDoesSessionExist_ShouldNotCacheAbsent_WhenTheRemoteHostDidNotAnswer(t *testing.T) {
	t.Parallel()
	runner := &scriptedRemoteRunner{reply: func(string) ([]byte, error) { return nil, errors.New("ssh: connection lost") }}
	sess := newRemoteSession(t, "exists-unanswered", runner)

	for call := 1; call <= 2; call++ {
		if sess.DoesSessionExist() {
			t.Fatalf("call %d: an unreachable host must not read as an existing session", call)
		}
	}

	runner.mu.Lock()
	defer runner.mu.Unlock()
	lists := 0
	for _, c := range runner.cmds {
		if strings.Contains(c, "list-sessions") {
			lists++
		}
	}
	if lists != 2 {
		t.Fatalf("list-sessions ran %d times for two calls, want 2 (an unanswered check must not be cached as absent)", lists)
	}
}

func TestProbeRemoteSession_ShouldDistinguishAbsentFromUnreachable(t *testing.T) {
	t.Parallel()
	absent := newRemoteSession(t, "probe-absent", &scriptedRemoteRunner{reply: func(string) ([]byte, error) { return nil, exitStatusError{1} }})
	if exists, err := absent.ProbeRemoteSession(context.Background()); err != nil || exists {
		t.Fatalf("absent: ProbeRemoteSession() = %v, %v; want false, nil", exists, err)
	}
	down := newRemoteSession(t, "probe-down", &scriptedRemoteRunner{reply: func(string) ([]byte, error) { return nil, errors.New("connection reset") }})
	if _, err := down.ProbeRemoteSession(context.Background()); !errors.Is(err, ErrRemoteUnreachable) {
		t.Fatalf("unreachable: ProbeRemoteSession() error = %v, want ErrRemoteUnreachable", err)
	}
	up := newRemoteSession(t, "probe-up", &scriptedRemoteRunner{reply: func(string) ([]byte, error) { return nil, nil }})
	if exists, err := up.ProbeRemoteSession(context.Background()); err != nil || !exists {
		t.Fatalf("present: ProbeRemoteSession() = %v, %v; want true, nil", exists, err)
	}
}
