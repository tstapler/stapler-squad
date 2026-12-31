package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
)

// autoYesPolicy is what the daemon consults under pane_write_gate before pressing Enter.
type autoYesPolicy struct {
	gateOn          bool
	ownerEnabled    func() bool
	approvalWaiting func() bool
}

// autoAccept presses Enter for a detected prompt. Under the pane write gate it never does so
// while a hook approval waits, and answers a dialog only where the owner enabled auto-yes.
// Unexported on purpose: the exemption belongs to the daemon's own loop and nothing else.
func autoAccept(pane interface{ CheckFreeformWrite() error }, p autoYesPolicy, tap func()) {
	if p.gateOn {
		if p.approvalWaiting() {
			log.Debug("auto-yes held back: an approval is waiting")
			return
		}
		if !p.ownerEnabled() {
			if err := pane.CheckFreeformWrite(); err != nil {
				log.Debug("auto-yes held back", "err", err)
				return
			}
		}
	}
	tap()
}

type sessionReader interface {
	Get(ctx context.Context, title string) (*domain.InstanceData, error)
}

// autoYesEnabled reads the stored setting at decision time, so a session deleted and
// recreated under the same title does not inherit the old one's.
func autoYesEnabled(sessions sessionReader, title, uuid string) bool {
	data, err := sessions.Get(context.Background(), title)
	return err == nil && data.AutoYes && data.UUID == uuid
}

// approvalWaiting reads the server's pending-approvals file, the only view of hook approvals
// this process has. A record with no known session counts for all; an unreadable file too.
func approvalWaiting(path string, sessionIDs ...string) bool {
	raw, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	var records []struct {
		SessionID string    `json:"session_id"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err != nil || json.Unmarshal(raw, &records) != nil {
		return true
	}
	for _, r := range records {
		unattributed := r.SessionID == "" || r.SessionID == "unknown"
		if time.Now().Before(r.ExpiresAt) && (unattributed || slices.Contains(sessionIDs, r.SessionID)) {
			return true
		}
	}
	return false
}

func pendingApprovalsPath() string {
	dir, err := config.GetConfigDir()
	if err != nil {
		return "" // reads as unreadable, so the daemon holds back
	}
	return filepath.Join(dir, "pending_approvals.json")
}

// assumeAutoYes treats every session as auto-yes because the daemon is running. That value
// is saved back on a clean exit; under the write gate the stored per-session one stands.
func assumeAutoYes(session interface{ SetAutoYes(bool) }, gateOn bool) {
	if !gateOn {
		session.SetAutoYes(true)
	}
}
