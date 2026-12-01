package instance

import (
	"os"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/launch"
	"github.com/tstapler/stapler-squad/session/launchcmd"
)

// Every Input field gets a distinct value, so a dropped or crossed assignment fails. The
// snapshot is published before Program and friends change, which pins which fields are read
// from it and which live.
func TestLaunchInput_should_CopyEachSessionField_When_Built(t *testing.T) {
	t.Parallel()
	inst := &Instance{
		Title: "in-title", UUID: "in-uuid", Prompt: "in-prompt",
		Program: "snap-program", CLIFlags: "--snap-flag", EnvVars: map[string]string{"SNAP": "1"},
		MCPServerURL: "http://snap/mcp", ExtraArgs: []string{"extra"},
		PermissionMode: "in-mode", AppendSystemPrompt: "in-system", AllowedTools: "in-tools",
		AutoYes: true, AutoApprove: true, OneShot: true,
	}
	inst.snapshot.Store(BuildSnapshot(inst))
	inst.Program, inst.CLIFlags, inst.MCPServerURL = "live-program", "--live-flag", "http://live/mcp"
	inst.EnvVars = map[string]string{"LIVE": "1"}
	inst.piState.SetSessionID("in-pi")
	inst.SetMCPServerURLProvider(func() string { return "http://provider/mcp" })

	got := inst.launchInput("in-resume")

	assert.Equal(t, launch.Input{
		Title: "in-title", Program: "live-program", ConfiguredProgram: "snap-program",
		CLIFlags: "--snap-flag", EnvVars: map[string]string{"SNAP": "1"}, ExtraArgs: []string{"extra"},
		SessionUUID: "in-uuid", PromptKey: "in-uuid", Prompt: "in-prompt",
		ResumeSessionID: "in-resume", PiSessionID: "in-pi",
		PermissionMode: "in-mode", AppendSystemPrompt: "in-system", AllowedTools: "in-tools",
		AutoYes: true, AutoApprove: true, OneShot: true,
		MCPURLProvider: inst.mcpServerURLProvider.Load(), MCPURLFallback: "http://snap/mcp",
	}, got)
	fields := reflect.ValueOf(got)
	for k := range fields.NumField() {
		assert.False(t, fields.Field(k).IsZero(), "launch.Input.%s is not wired or not covered here", fields.Type().Field(k).Name)
	}
}

func TestLaunchInput_should_KeyPromptFilesByTitle_When_NoUUID(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "legacy-title"}

	assert.Equal(t, "legacy-title", inst.launchInput("").PromptKey)
	assert.Nil(t, inst.launchInput("").MCPURLProvider, "no provider must stay nil so nothing is logged")
}

type recordingTrustStore struct{ dirs []string }

func (r *recordingTrustStore) MarkTrusted(dir string) error {
	r.dirs = append(r.dirs, dir)
	return nil
}

func TestMarkWorkingDirTrusted_should_TrustTheEffectiveRoot_When_ProgramIsClaude(t *testing.T) {
	t.Parallel()
	claudeStore, aiderStore := &recordingTrustStore{}, &recordingTrustStore{}
	workDir := t.TempDir()
	claude := &Instance{Title: "trust-claude", Program: "claude", Path: workDir}
	claude.launchState.SetTrustStore(claudeStore)
	aider := &Instance{Title: "trust-aider", Program: "aider", Path: workDir}
	aider.launchState.SetTrustStore(aiderStore)

	claude.markWorkingDirTrusted()
	aider.markWorkingDirTrusted()

	assert.Equal(t, []string{claude.GetEffectiveRootDir()}, claudeStore.dirs)
	assert.Empty(t, aiderStore.dirs)
}

// Destroy must remove the prompt file the launch of this same instance wrote.
func TestDestroy_should_RemoveTheLaunchPromptFile_When_PromptIsLarge(t *testing.T) {
	t.Parallel()
	prompt := make([]byte, launchcmd.MaxArgBytes)
	for k := range prompt {
		prompt[k] = 'p'
	}
	inst := &Instance{Title: "destroy-prompt", UUID: "destroy-prompt-uuid", Program: "claude", OneShot: true, Prompt: string(prompt)}
	path := inst.launchCommand("").StdinFile
	require.NotEmpty(t, path)
	t.Cleanup(func() { _ = os.Remove(path) })
	require.FileExists(t, path)

	require.NoError(t, inst.Destroy())

	assert.NoFileExists(t, path)
}
