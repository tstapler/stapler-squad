package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/tmux"
)

type rowsStore struct {
	session.InstanceStore
	rows []domain.InstanceData
}

func (s rowsStore) ListInstanceData() ([]domain.InstanceData, error) { return s.rows, nil }

// Not parallel: swaps the package's tmux seams.
func TestReapArchivedSessions_should_KillOnlyArchivedOwnedSessions(t *testing.T) {
	now := time.Now()
	archived := func(title, uuid string) domain.InstanceData {
		return domain.InstanceData{Title: title, UUID: uuid, ArchivedAt: &now}
	}
	name := stapleSquadTmuxName
	rows := []domain.InstanceData{
		archived("gone-work", "u1"),
		{Title: "renamed", TmuxTitle: "named-after", UUID: "u2", ArchivedAt: &now},
		archived("reused", "u3"),
		{Title: "reused-now", TmuxTitle: "reused", UUID: "u4"},
		archived("someone-else", "u5"),
		{Title: "live", UUID: "u6"},
	}
	owners := map[string]string{name("gone-work"): "u1", name("named-after"): "u2", name("someone-else"): "other", name("live"): "u6"}
	running := []string{name("gone-work"), name("gone-work") + "_shell_9", name("named-after"), name("reused"), name("someone-else"), name("live")}

	origList, origKill, origOwner := listTmuxSessionNames, runTmuxKillSession, readSessionOwnerUUID
	t.Cleanup(func() { listTmuxSessionNames, runTmuxKillSession, readSessionOwnerUUID = origList, origKill, origOwner })
	listTmuxSessionNames = func(context.Context) ([]string, error) { return running, nil }
	readSessionOwnerUUID = func(_ context.Context, _ tmux.Socket, n string) (string, error) { return owners[n], nil }
	var killed []string
	runTmuxKillSession = func(_ context.Context, n string) ([]byte, error) { killed = append(killed, n); return nil, nil }

	(&SessionService{storage: rowsStore{rows: rows}}).ReapArchivedSessions(context.Background())

	assert.ElementsMatch(t, []string{name("gone-work"), name("gone-work") + "_shell_9", name("named-after")}, killed)
}

// Not parallel: swaps the package's tmux seams.
func TestReapArchivedSessions_should_SkipRow_When_TrackedInstanceIsUnarchived(t *testing.T) {
	now := time.Now()
	name := stapleSquadTmuxName
	// A moved-in session was started and unarchived in memory, but its row still says archived.
	rows := []domain.InstanceData{{Title: "moved-in", UUID: "u1", ArchivedAt: &now}}
	running := []string{name("moved-in")}

	origList, origKill, origOwner := listTmuxSessionNames, runTmuxKillSession, readSessionOwnerUUID
	t.Cleanup(func() { listTmuxSessionNames, runTmuxKillSession, readSessionOwnerUUID = origList, origKill, origOwner })
	listTmuxSessionNames = func(context.Context) ([]string, error) { return running, nil }
	readSessionOwnerUUID = func(context.Context, tmux.Socket, string) (string, error) { return "u1", nil }
	var killed []string
	runTmuxKillSession = func(_ context.Context, n string) ([]byte, error) { killed = append(killed, n); return nil, nil }

	fix := setupForkTestFixture(t)
	svc := fix.svc
	svc.storage = rowsStore{rows: rows}
	fix.poller.AddInstance(instance.NewWithData(fields.Data{Title: "moved-in", UUID: "u1", Path: t.TempDir(), Status: domain.Active}))

	svc.ReapArchivedSessions(context.Background())

	assert.Empty(t, killed, "the in-memory instance is the truth: a live unarchived session's pane must survive a stale archived row")
}
