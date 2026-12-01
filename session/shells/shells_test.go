package shells

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

type fakeHost struct{ title, tmuxName, uuid string }

func (h fakeHost) Title() string            { return h.title }
func (h fakeHost) SessionUUID() string      { return h.uuid }
func (h fakeHost) Path() string             { return "" }
func (h fakeHost) WorkingDir() string       { return "" }
func (h fakeHost) TmuxServerSocket() string { return "" }
func (h fakeHost) TmuxSessionName() string  { return h.tmuxName }

// rowRepo serves fixed rows and records the session title they were asked for.
type rowRepo struct {
	ShellRepository
	rows   []domain.ShellData
	titles []string
}

func (r *rowRepo) ListShells(_ context.Context, title string) ([]domain.ShellData, error) {
	r.titles = append(r.titles, title)
	return r.rows, nil
}

func stoppedRow(id string) domain.ShellData {
	return domain.ShellData{ID: id, Name: id, Status: string(ShellStatusStopped)}
}

// The persisted shell name must be the one tmux.NewShellTmuxHandle creates.
func TestShellTmuxSessionName_should_ReplaceTargetSyntax_When_ParentWasAdopted(t *testing.T) {
	t.Parallel()
	var state State

	got := state.View(fakeHost{tmuxName: "ext.v1:2"}).shellTmuxSessionName("id")

	require.Equal(t, "ext_v1_2_shell_id", got)
}

func TestReconcileShells_should_DropRows_When_StateWasNeverInitialised(t *testing.T) {
	t.Parallel()
	var state State
	view := state.View(fakeHost{title: "s"})
	view.SetShellRepository(&rowRepo{rows: []domain.ShellData{stoppedRow("a")}})

	view.ReconcileShells(context.Background())

	assert.Empty(t, view.ListShellsInMemory())
}

func TestReconcileShells_should_RestoreStoppedShellsAcrossViews_When_Initialised(t *testing.T) {
	t.Parallel()
	var state State
	state.Init()
	repo := &rowRepo{rows: []domain.ShellData{stoppedRow("a")}}
	state.View(fakeHost{title: "s"}).SetShellRepository(repo)

	state.View(fakeHost{title: "renamed"}).ReconcileShells(context.Background())

	got := state.View(fakeHost{}).ListShellsInMemory()
	require.Len(t, got, 1)
	assert.Equal(t, "a", got[0].ID)
	assert.Equal(t, []string{"renamed"}, repo.titles, "the title is read from the host at call time")
	exitCh, ok := state.View(fakeHost{}).GetShellExitCh("a")
	require.True(t, ok)
	select {
	case <-exitCh:
	default:
		t.Fatal("a restored stopped shell must have a closed exit channel")
	}
}

func TestAddShellInMemory_should_CreateRegistryOnce_When_StateIsZero(t *testing.T) {
	t.Parallel()
	var state State
	view := state.View(fakeHost{})

	view.AddShellInMemory(&Shell{ID: "a", OrderIndex: 0})
	view.AddShellInMemory(&Shell{ID: "b", OrderIndex: 1})
	view.AddShellInMemory(nil)

	assert.Len(t, view.ListShellsInMemory(), 2)
}

func TestInit_should_ReplaceTheRegistry_When_CalledAgain(t *testing.T) {
	t.Parallel()
	var state State
	view := state.View(fakeHost{})
	view.AddShellInMemory(&Shell{ID: "a"})

	state.Init()

	assert.Empty(t, view.ListShellsInMemory())
}
