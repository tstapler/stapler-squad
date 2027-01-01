package questionkit

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

// tidyStore serves fixed open rows and records which ones were cancelled.
type tidyStore struct {
	GuidanceMirrorStore
	rows      []*domain.GuidanceRequestData
	cancelled []string
}

func (s *tidyStore) ListOpenGuidanceRequestsByAsker(context.Context, string, ...domain.QuestionSource) ([]*domain.GuidanceRequestData, error) {
	return s.rows, nil
}

func (s *tidyStore) GetGuidanceRequest(_ context.Context, id uuid.UUID) (*domain.GuidanceRequestData, error) {
	return &domain.GuidanceRequestData{ID: id.String()}, nil
}

func (s *tidyStore) CancelGuidanceRequest(_ context.Context, id uuid.UUID, _ string) (bool, error) {
	s.cancelled = append(s.cancelled, id.String())
	return true, nil
}

// Tidying runs after Mirror has replied, so by then the session may have asked again.
func TestSupersedeOlder_should_KeepALaterQuestion_WhenTidyingRunsLate(t *testing.T) {
	t.Parallel()
	pane, err := os.ReadFile(filepath.Join(sessionTestdataRoot, "dialog_presence", "idle_composer.txt"))
	require.NoError(t, err)
	askedAt := time.Now().Add(-time.Minute)
	row := func(after time.Duration) *domain.GuidanceRequestData {
		return &domain.GuidanceRequestData{ID: uuid.NewString(), Source: domain.QuestionSourceHook, CreatedAt: askedAt.Add(after)}
	}
	older, together, kept, later := row(-30*time.Second), row(-time.Second), row(0), row(30*time.Second)
	store := &tidyStore{rows: []*domain.GuidanceRequestData{older, together, kept, later}}
	m := NewGuidanceHookMirror(store, NewPendingQuestionStore(nil), nil, nil, nil)
	m.SetPaneCapture(func(context.Context, string) (string, error) { return string(pane), nil })

	m.supersedeOlder(context.Background(), "session", kept)

	assert.Equal(t, []string{older.ID}, store.cancelled)
}
