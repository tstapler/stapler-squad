package driver

import (
	"context"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/require"
	"golang.org/x/term"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// ptyWritePM routes SendKeys to a real PTY master and makes Close close one end
// of the pair, modelling TmuxSession.Close (master) and the kill of the attach
// process (slave).
type ptyWritePM struct {
	*stuckDialogProcessManager
	master, slave *os.File
	closeSlave    bool
	closeOnce     sync.Once
}

func (p *ptyWritePM) SendKeys(keys string) (int, error) { return p.master.WriteString(keys) }

func (p *ptyWritePM) Close() (err error) {
	p.closeOnce.Do(func() {
		if p.closeSlave {
			err = p.slave.Close()
			return
		}
		err = p.master.Close()
	})
	return err
}

// T-WL-07: a write wedged on a real PTY whose reader stopped keeps the lease,
// and Pause and Delete complete while it is wedged (they are not acquirers).
//
// Settled finding (plan assumption was INFERRED, now VERIFIED the other way):
// closing the master does NOT wake a blocked master write; a slave reader does on
// Linux, and closing the slave also does on macOS. So the lease is released only when
// the blocked goroutine's write returns (here: after the test drains the slave).
func TestWedgedWrite_ShouldKeepTheLeaseAndPauseAndDeleteShouldCompleteWhileItIsWedged_WhenARealPtyPairStopsBeingRead(t *testing.T) {
	for _, tc := range []struct {
		name       string
		closeSlave bool
	}{{"close master", false}, {"close slave", true}} {
		t.Run(tc.name, func(t *testing.T) {
			master, slave, err := pty.Open()
			require.NoError(t, err)
			_, err = term.MakeRaw(int(slave.Fd()))
			require.NoError(t, err)

			pm := &ptyWritePM{
				stuckDialogProcessManager: &stuckDialogProcessManager{dialogText: "idle"},
				master:                    master, slave: slave, closeSlave: tc.closeSlave,
			}
			inst := (instance.NewWithData(fields.Data{Title: "wedged-" + tc.name, Status: domain.Active, Permissions: domain.GetManagedPermissions()})).WithProcessManagerForTest(pm)
			inst.MarkStarted()
			inst.SetLeaseFlag(&writelease.LeaseFlag{})

			lease, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterSteer)
			require.True(t, ok)
			err = writelease.SendKeysWithTimeout(context.Background(), inst, lease, strings.Repeat("x", 4<<20), 100*time.Millisecond)
			require.ErrorIs(t, err, context.DeadlineExceeded, "the write must wedge on the unread PTY")

			_, ok = inst.TryTerminalWriteLease(writelease.LeaseWriterDriver)
			require.False(t, ok, "no forced release: the wedged write still holds the lease")

			// Pause (which closes the PTY) completes while the write is wedged.
			paused := make(chan error, 1)
			go func() { paused <- inst.Pause() }()
			select {
			case err := <-paused:
				require.NoError(t, err)
			case <-time.After(10 * time.Second):
				t.Fatal("Pause queued behind the wedged write")
			}

			// Delete completes too.
			deleted := make(chan error, 1)
			go func() { deleted <- inst.Destroy() }()
			select {
			case err := <-deleted:
				require.NoError(t, err)
			case <-time.After(10 * time.Second):
				t.Fatal("Destroy queued behind the wedged write")
			}

			// Observed, not asserted: whether the closes above woke the write.
			if l, free := inst.TryTerminalWriteLease(writelease.LeaseWriterOther); free {
				l.Release()
				t.Logf("%s: the PTY close woke the blocked write", tc.name)
			} else {
				t.Logf("%s: the PTY close has not woken the blocked write (a standalone 2s probe of the same pair never saw it wake; only a slave reader does)", tc.name)
			}

			// macOS: once the master is closed, a blocked write on it never returns, even with a
			// slave reader (stdlib-only repro: write stays blocked 3s after reopening the slave),
			// so there is no release to wait for. Linux does release it, which the wait below checks.
			if runtime.GOOS == "darwin" && !tc.closeSlave {
				t.Logf("%s: blocked master write is unreleasable after master close on macOS; skipping the release wait", tc.name)
				t.Cleanup(func() { _ = slave.Close() })
				return
			}

			// A slave reader is what ends a blocked master write: attach one
			// (re-opening the slave by name when the pair's slave was closed)
			// so the writer goroutine joins and the lease is released.
			reader, err := os.OpenFile(slave.Name(), os.O_RDWR|syscall.O_NOCTTY, 0)
			require.NoError(t, err)
			go func() { _, _ = io.Copy(io.Discard, reader) }()
			t.Cleanup(func() { _ = reader.Close() })
			waitLeaseFree(t, inst)
		})
	}
}
