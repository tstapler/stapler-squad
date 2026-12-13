package claudeproc

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPickAdoptable(t *testing.T) {
	t.Parallel()
	now := time.Now()
	dir := t.TempDir()
	candidate := func(id string, started, modTime time.Time) HistoryFileInfo {
		p := filepath.Join(dir, id+".jsonl")
		require.NoError(t, os.WriteFile(p, []byte(`{"timestamp":"`+started.UTC().Format(time.RFC3339Nano)+`"}`+"\n"), 0o600))
		require.NoError(t, os.Chtimes(p, modTime, modTime))
		return HistoryFileInfo{ConversationUUID: id, HistoryFilePath: p}
	}
	newest := candidate("newest", now.Add(-time.Hour), now)
	older := candidate("older", now, now.Add(-time.Hour))
	both := []HistoryFileInfo{newest, older}
	ownsNewest := func(id, path string) (string, bool) { return "sibling", id == "newest" && path == "/repo" }

	for name, tc := range map[string]struct {
		filter AdoptionFilter
		want   string
	}{
		"shared directory with two candidates is not guessed": {AdoptionFilter{}, ""},
		"exclusive directory takes the newest":                {AdoptionFilter{ExclusiveDir: true}, "newest"},
		"owned conversation is skipped":                       {AdoptionFilter{ExclusiveDir: true, OwnedByOther: ownsNewest}, "older"},
		"file untouched since the clear is skipped":           {AdoptionFilter{ClearedAt: now.Add(-time.Minute)}, "newest"},
		"conversation older than the session is skipped":      {AdoptionFilter{NotBefore: now.Add(-time.Minute)}, "older"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := PickAdoptable(both, "/repo", tc.filter)
			if tc.want == "" {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, tc.want, got.ConversationUUID)
		})
	}
}
