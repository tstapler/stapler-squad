package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Not parallel: t.Setenv.
func TestServer_should_WireTheDomainChecker_Only_When_TheToggleIsOn(t *testing.T) {
	for name, tc := range map[string]struct {
		env  string
		want bool
	}{"default off": {"", false}, "toggle on": {"1", true}} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
			t.Setenv(DomainAgeCheckEnv, tc.env)
			deps, err := BuildDependencies()
			require.NoError(t, err)

			srv := NewServerWithDeps("localhost:0", deps, nil)
			t.Cleanup(func() { require.NoError(t, srv.Shutdown()) })

			require.NotNil(t, srv.hookIPC)
			assert.Equal(t, tc.want, srv.hookIPC.classifier.HasDomainChecker())
		})
	}
}
