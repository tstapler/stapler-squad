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

	ctx, cancel := context.WithTimeout(ctx, daemonHealthCheckTimeout)
	defer cancel()
	resp, err := transport.ListSessions(ctx, connect.NewRequest(&v1.ListSessionsRequest{}))
	if err != nil {
		cfg := DaemonConfig{Addr: addr, SocketPath: resolveSocketPath()}
		if !portListening(cfg) && !unixSocketListening(cfg) {
			return SessionSnapshot{}, nil
		}
		return SessionSnapshot{}, fmt.Errorf("tymux: cannot list sessions at %s: %w", addr, err)
	}

	snap := SessionSnapshot{DaemonPID: recordedDaemonPID()}
	for _, s := range resp.Msg.GetSessions() {
		if s.GetLiveness() == v1.Liveness_LIVENESS_DEAD {
			continue
		}
		snap.Sessions = append(snap.Sessions, SessionRef{ID: s.GetId(), Name: s.GetName()})
	}
	return snap, nil
}

// LostSessions returns the sessions of before that did not survive into after. A changed daemon
// pid loses all of them: panes are tymuxd's children, so a replacement daemon cannot hold them.
func LostSessions(before, after SessionSnapshot) []SessionRef {
	if before.DaemonPID != 0 && after.DaemonPID != 0 && before.DaemonPID != after.DaemonPID {
		return before.Sessions
	}
	alive := make(map[string]bool, len(after.Sessions))
	for _, s := range after.Sessions {
		alive[s.ID] = true
	}
	var lost []SessionRef
	for _, s := range before.Sessions {
		if !alive[s.ID] {
			lost = append(lost, s)
		}
	}
	return lost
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
