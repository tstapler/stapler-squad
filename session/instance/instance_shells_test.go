package instance

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/shells"
)

func TestShellHost_should_ReadLiveInstanceFields_When_Asked(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "t", Path: "/p", WorkingDir: "/w", TmuxServerSocket: "sock"})
	inst.SetProcessManagerForTest(namedPM{name: "tmux-name"})
	host := shellHost{inst}

	inst.Title = "renamed"

	assert.Equal(t, "renamed", host.Title())
	assert.Equal(t, "/p", host.ActiveDir(), "without a worktree, the repository root")
	assert.Equal(t, "/w", host.WorkingDir())
	assert.Equal(t, "sock", host.TmuxServerSocket())
	assert.Equal(t, "tmux-name", host.TmuxSessionName())
}

type namedPM struct {
	noopProcessManager
	name string
}

func (p namedPM) GetSessionIdentifier() string { return p.name }

type stoppedShellRepo struct {
	shells.ShellRepository
	titles []string
}

func (r *stoppedShellRepo) ListShells(_ context.Context, title string) ([]domain.ShellData, error) {
	r.titles = append(r.titles, title)
	return []domain.ShellData{{ID: "a", Status: string(shells.ShellStatusStopped)}}, nil
}

// Both constructors must initialise the registry: without it reconciled shells are dropped.
func TestShells_should_KeepReconciledShells_When_BuiltByEitherConstructor(t *testing.T) {
	t.Parallel()
	constructors := map[string]func(t *testing.T) *Instance{
		"NewInstance": func(t *testing.T) *Instance {
			inst, err := NewInstance(InstanceOptions{Title: "shells-new", Path: t.TempDir(), Program: "bash"})
			require.NoError(t, err)
			return inst
		},
		"FromInstanceData": func(t *testing.T) *Instance {
			inst, err := FromInstanceData(domain.InstanceData{
				Title: "shells-restored", Path: t.TempDir(), Program: "bash",
				Status: domain.Paused, CreatedAt: time.Now(),
			})
			require.NoError(t, err)
			return inst
		},
	}
	for name, build := range constructors {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := build(t)
			repo := &stoppedShellRepo{}
			inst.Shells().SetShellRepository(repo)

			inst.Shells().ReconcileShells(context.Background())

			assert.Len(t, inst.Shells().ListShellsInMemory(), 1)
			assert.Equal(t, []string{inst.Title}, repo.titles)
		})
	}
}
