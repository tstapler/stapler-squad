package procbackend

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tstapler/stapler-squad/session/internal/procbackendtest"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

func TestTymuxBackend_AppendLaunchEnv_ForwardsToManager(t *testing.T) {
	tests := []struct {
		name string
		env  []string
	}{
		{"single", []string{"DISPLAY=:99"}},
		{"several", []string{"A=1", "B=2"}},
		{"none", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &procbackendtest.FakeTymuxManagerForSetCommand{}
			NewTymuxBackend(fake).AppendLaunchEnv(tc.env...)
			assert.Equal(t, tc.env, fake.GotEnv)
		})
	}
}

// The session UUID is what ties a tymux pane's Claude record to its session.
func TestTymuxBackend_WireLaunch_PassesSessionEnv(t *testing.T) {
	t.Parallel()
	fake := &procbackendtest.FakeTymuxManagerForSetCommand{}
	NewTymuxBackend(fake).WireLaunch(proccontract.LaunchSpec{SessionEnv: []string{"STAPLER_SESSION_UUID=u1"}})
	assert.Equal(t, []string{"STAPLER_SESSION_UUID=u1"}, fake.GotEnv)
}
