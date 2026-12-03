package instance

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/launch"
	"github.com/tstapler/stapler-squad/session/launchcmd"
)

const (
	testMCPProof = launch.MCPProofValuePrefix + "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	testMCPURL   = "http://localhost:8543/mcp"
)

// installMCPProofProvider wires a provider that mints testMCPProof, optionally
// writing the proof file the way server/services.McpProofs does, and counts calls.
func installMCPProofProvider(t *testing.T, writeFile bool) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	launch.SetMCPProofProvider(func(sessionUUID string) (string, bool) {
		calls.Add(1)
		if writeFile {
			dir, err := config.GetConfigDir()
			require.NoError(t, err)
			require.NoError(t, os.MkdirAll(filepath.Join(dir, launch.MCPProofsDirName), 0o700))
			require.NoError(t, os.WriteFile(launch.MCPProofFilePath(dir, sessionUUID), []byte(testMCPProof), 0o600))
		}
		return testMCPProof, true
	})
	t.Cleanup(func() { launch.SetMCPProofProvider(nil) })
	return &calls
}

func requirePerm(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, want, info.Mode().Perm(), path)
}

func TestBuildLaunchCommand_should_KeepProofOutOfArgvAndEnv_When_ClaudeSessionLaunches(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	installMCPProofProvider(t, true)
	// The env var also puts a --settings override into the command asserted below.
	inst := NewWithData(fields.Data{Program: "claude", UUID: "uuid-nonleak", EnvVars: map[string]string{"K": "v"}})
	inst.SetMCPServerURLProvider(func() string { return testMCPURL })

	for _, resume := range []string{"", "resumed-conversation"} {
		cmd := inst.buildLaunchCommand(resume)
		assert.NotContains(t, cmd, testMCPProof, "launch command resume=%q", resume)
		assert.Contains(t, cmd, "--settings")
		assert.Contains(t, cmd, "--mcp-config")
		dir, err := config.GetConfigDir()
		require.NoError(t, err)
		assert.Contains(t, cmd, filepath.Join(dir, "mcp", "uuid-nonleak.json"))
	}
	assert.NotContains(t, strings.Join(inst.buildExtraEnv(), "\n"), testMCPProof)
}

func TestBuildLaunchCommand_should_DeliverOpenCodeProofByFile_When_ProofFilePresent(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	installMCPProofProvider(t, true)
	inst := NewWithData(fields.Data{Program: "opencode", UUID: "uuid-oc"})
	inst.SetMCPServerURLProvider(func() string { return testMCPURL })

	cmd := inst.buildLaunchCommand("")

	cfgPath := filepath.Join(dir, "mcp", "uuid-oc.opencode.json")
	assert.True(t, strings.HasPrefix(cmd, "OPENCODE_CONFIG="+launchcmd.Quote(cfgPath)+" opencode"), cmd)
	assert.NotContains(t, cmd, testMCPProof)
	assert.NotContains(t, strings.Join(inst.buildExtraEnv(), "\n"), testMCPProof)
	requirePerm(t, cfgPath, 0o600)
	raw, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), testMCPProof, "the config references the proof file, never the value")
	assert.Contains(t, string(raw), "{file:"+launch.MCPProofFilePath(dir, "uuid-oc")+"}")
	assert.Contains(t, string(raw), testMCPURL)
}

func TestBuildLaunchCommand_should_FailClosedForOpenCode_When_NoProofFileOrProvider(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	inst := NewWithData(fields.Data{Program: "opencode", UUID: "uuid-oc2"})
	inst.SetMCPServerURLProvider(func() string { return testMCPURL })
	assert.Equal(t, "opencode", inst.buildLaunchCommand(""), "no provider")

	installMCPProofProvider(t, false) // provider mints a value but the proof file is missing
	assert.Equal(t, "opencode", inst.buildLaunchCommand(""), "no proof file")
}

// Harnesses Spike S5 did not pass never reach the provider, so no proof or
// proof-bearing config exists for them.
func TestBuildLaunchCommand_should_MintNothing_When_HarnessIsNotProofCapable(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	calls := installMCPProofProvider(t, true)

	for _, program := range []string{"pi", "gemini", "agy", "aider", "sleep 300"} {
		inst := NewWithData(fields.Data{Program: program, UUID: "uuid-" + strings.Fields(program)[0]})
		inst.SetMCPServerURLProvider(func() string { return testMCPURL })
		cmd := inst.buildLaunchCommand("")
		assert.NotContains(t, cmd, "--mcp-config", program)
		assert.NotContains(t, cmd, "OPENCODE_CONFIG", program)
		assert.NotContains(t, cmd, testMCPProof, program)
	}
	assert.Zero(t, calls.Load(), "provider must not be consulted for non-proof harnesses")
	entries, err := os.ReadDir(filepath.Join(dir, launch.MCPProofsDirName))
	assert.True(t, os.IsNotExist(err) || len(entries) == 0, "no proof files for non-proof harnesses")
}
