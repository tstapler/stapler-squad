package tymux

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	v1 "github.com/tstapler/tymux/clients/go/gen/tymux/v1"

	"github.com/tstapler/stapler-squad/config"
)

// SessionSnapshot is the set of live tymux sessions at one moment, used to report what a
// service restart destroyed.
type SessionSnapshot struct {
	Running   bool         `json:"running"`
	DaemonPID int          `json:"daemon_pid"` // 0 when no pid file names the daemon
	Sessions  []SessionRef `json:"sessions"`
}

// SessionRef identifies one tymux session.
type SessionRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// TakeSessionSnapshot lists the live sessions of this instance's tymuxd. It never spawns one. No
// daemon listening is an empty snapshot; any other failure is returned.
func TakeSessionSnapshot(ctx context.Context) (SessionSnapshot, error) {
	addr := resolveDaemonAddr()
	transport, release := newProbeTransport(addr)
	defer release()

	ctx, cancel := context.WithTimeout(ctx, daemonProbeTimeout)
	defer cancel()
	resp, err := transport.ListSessions(ctx, connect.NewRequest(&v1.ListSessionsRequest{}))
	if err != nil {
		cfg := DaemonConfig{Addr: addr, SocketPath: resolveSocketPath()}
		if !portListening(cfg) && !unixSocketListening(cfg) {
			return SessionSnapshot{}, nil
		}
		return SessionSnapshot{}, fmt.Errorf("tymux: cannot list sessions at %s: %w", addr, err)
	}

	snap := SessionSnapshot{Running: true, DaemonPID: recordedDaemonPID()}
	for _, s := range resp.Msg.GetSessions() {
		if s.GetLiveness() == v1.Liveness_LIVENESS_DEAD {
			continue
		}
		snap.Sessions = append(snap.Sessions, SessionRef{ID: s.GetId(), Name: s.GetName()})
	}
	return snap, nil
}

// LostSessions returns the sessions of before that did not survive into after, and whether the
// daemon itself was stopped or replaced. A changed daemon pid loses all of them: panes are
// tymuxd's children. Under the same daemon, a missing session may simply have finished.
func LostSessions(before, after SessionSnapshot) (lost []SessionRef, daemonLost bool) {
	if len(before.Sessions) == 0 {
		return nil, false
	}
	if !after.Running || (before.DaemonPID != 0 && after.DaemonPID != 0 && before.DaemonPID != after.DaemonPID) {
		return before.Sessions, true
	}
	alive := make(map[string]bool, len(after.Sessions))
	for _, s := range after.Sessions {
		alive[s.ID] = true
	}
	for _, s := range before.Sessions {
		if !alive[s.ID] {
			lost = append(lost, s)
		}
	}
	// Without both pids a replacement shows only as every earlier session being gone.
	pidUnknown := before.DaemonPID == 0 || after.DaemonPID == 0
	return lost, pidUnknown && len(lost) == len(before.Sessions)
}

func recordedDaemonPID() int {
	configDir, err := config.GetConfigDir()
	if err != nil {
		return 0
	}
	data, err := os.ReadFile(filepath.Join(configDir, tymuxdPIDFileName)) // #nosec G304 -- configDir + a hardcoded constant
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0
	}
	return pid
}
