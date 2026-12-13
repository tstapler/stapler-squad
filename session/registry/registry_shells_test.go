package registry

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/shells"
)

type shellRepoSpy struct {
	shells.ShellRepository
	titles []string
}

func (s *shellRepoSpy) ListShells(_ context.Context, title string) ([]domain.ShellData, error) {
	s.titles = append(s.titles, title)
	return nil, nil
}

type shellStore struct {
	Store
	repo *shellRepoSpy
}

func (s shellStore) HydrateSessionPRs(context.Context, []domain.InstanceData) {}
func (s shellStore) ShellRepository() shells.ShellRepository                  { return s.repo }
func (s shellStore) InitialPromptRepository() instance.InitialPromptRepository {
	return nil
}

func TestNewLiveInstance_should_InjectTheShellRepository_When_Built(t *testing.T) {
	t.Parallel()
	repo := &shellRepoSpy{}

	live, err := newLiveInstance(domain.InstanceData{
		Title: "registry-shells", Path: t.TempDir(), Program: "bash",
		Status: domain.Paused, CreatedAt: time.Now(),
	}, shellStore{repo: repo})
	require.NoError(t, err)
	defer live.CancelForTest()

	live.Shells().ReconcileShells(context.Background())

	assert.Equal(t, []string{"registry-shells"}, repo.titles)
}
