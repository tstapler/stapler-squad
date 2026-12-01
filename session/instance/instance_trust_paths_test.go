package instance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

// Every way a claude session is launched pre-trusts its folder, so the first-run trust
// dialog (which cannot be answered by key) never appears.
func TestLaunchPaths_should_PreTrustTheFolder_When_ProgramIsClaude(t *testing.T) {
	t.Parallel()
	for name, launch := range map[string]func(*Instance) error{
		"first start":  func(i *Instance) error { return i.Start(true) },
		"cold restore": func(i *Instance) error { return i.Start(false) },
		"restart":      func(i *Instance) error { return i.Restart(false, "") },
		"resume": func(i *Instance) error {
			i.mu.Lock()
			i.Status = domain.Paused
			snap := BuildSnapshot(i)
			i.mu.Unlock()
			i.snapshot.Store(snap)
			return i.Resume()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newDisplayFixture(t)
			f.inst.Program = "claude"
			store := &recordingTrustStore{}
			f.inst.launchState.SetTrustStore(store)
			if name == "restart" || name == "resume" {
				require.NoError(t, f.inst.Start(true))
				store.dirs = nil
			}

			require.NoError(t, launch(f.inst))

			assert.Equal(t, []string{f.inst.GetEffectiveRootDir()}, store.dirs)
		})
	}
}
