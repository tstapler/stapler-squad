package instance

import (
	"os"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/launch"
	"github.com/tstapler/stapler-squad/session/launchcmd"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

// Every Input field gets a distinct value, so a dropped or crossed assignment fails. The
// fields change after the snapshot is published, which pins that none is read raw.
func TestLaunchInput_should_CopyEachSessionField_When_Built(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{
		Title: "in-title", UUID: "in-uuid", Prompt: "in-prompt",
		Program: "/snap/pi", CLIFlags: "--snap-flag", EnvVars: map[string]string{"SNAP": "1"},
		MCPServerURL: "http://snap/mcp", ExtraArgs: []string{"extra"},
		PermissionMode: "in-mode", AppendSystemPrompt: "in-system", AllowedTools: "in-tools",
		AutoYes: true, AutoApprove: true, OneShot: true,
	})
	inst.ExecutionTarget = proccontract.NewLazyRemoteExecutionTarget("box", nil)
	inst.snapshot().Store(BuildSnapshot(inst))
	inst.Title, inst.UUID, inst.Prompt = "raw-title", "raw-uuid", "raw-prompt"
	inst.Program, inst.CLIFlags, inst.MCPServerURL = "/raw/program", "--raw-flag", "http://raw/mcp"
	inst.EnvVars, inst.ExtraArgs = map[string]string{"RAW": "1"}, []string{"raw-extra"}
	inst.PermissionMode, inst.AppendSystemPrompt, inst.AllowedTools = "raw-mode", "raw-system", "raw-tools"
	inst.AutoYes, inst.AutoApprove, inst.OneShot = false, false, false
	inst.piState.SetSupportedForTest(true)
	inst.piState.SetSessionID("in-pi")
	inst.SetMCPServerURLProvider(func() string { return "http://provider/mcp" })

	got := inst.launchInput("in-resume")

	assert.Equal(t, launch.Input{
		Title: "in-title", ConfiguredProgram: "/snap/pi",
		CLIFlags: "--snap-flag", EnvVars: map[string]string{"SNAP": "1"}, ExtraArgs: []string{"extra"},
		SessionUUID: "in-uuid", PromptKey: "in-uuid", Prompt: "in-prompt",
		ResumeSessionID: "in-resume", PiSessionID: "in-pi",
		PermissionMode: "in-mode", AppendSystemPrompt: "in-system", AllowedTools: "in-tools",
		AutoYes: true, AutoApprove: true, OneShot: true, Remote: true,
		MCPURLProvider: inst.mcpServerURLProvider.Load(), MCPURLFallback: "http://snap/mcp",
	}, got)
	fields := reflect.ValueOf(got)
	for k := range fields.NumField() {
		assert.False(t, fields.Field(k).IsZero(), "launch.Input.%s is not wired or not covered here", fields.Type().Field(k).Name)
	}
}

func TestLaunchInput_should_KeyPromptFilesByTitle_When_NoUUID(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "legacy-title"})

	assert.Equal(t, "legacy-title", inst.launchInput("").PromptKey)
	assert.Nil(t, inst.launchInput("").MCPURLProvider, "no provider must stay nil so nothing is logged")
}

// Run under -race: building a launch command must not read fields the setters are writing.
func TestLaunchCommand_should_NotRace_When_SettersRunConcurrently(t *testing.T) {
	t.Parallel()
	for _, program := range []string{"pi", "claude", "opencode", "aider"} {
		t.Run(program, func(t *testing.T) {
			t.Parallel()
			inst := NewWithData(fields.Data{Title: "race-" + program, UUID: "race-uuid-" + program, Program: program})
			inst.Snapshot() // publish before the writers start

			done := make(chan struct{})
			go func() {
				defer close(done)
				for k := range 50 {
					inst.SetProgram(program)
					inst.SetAutoYes(k%2 == 0)
					assert.NoError(t, inst.SetAutoApprove(k%2 == 0, nil))
					inst.SetTitleDirect("race-renamed-" + program)
				}
			}()
			for range 50 {
				inst.buildLaunchCommand("")
			}
			<-done
		})
	}
}

// A tmux relaunch asks for the command again and must resume the current conversation.
func TestCurrentLaunchCommand_should_ResumeTheCurrentConversation_When_OneIsRecorded(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "relaunch", UUID: "relaunch-uuid", Program: "claude"})
	inst.SetClaudeConversationUUID("conv-relaunch")

	assert.Contains(t, inst.currentLaunchCommand().ShellString(), "--resume 'conv-relaunch'")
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
	claude := NewWithData(fields.Data{Title: "trust-claude", Program: "claude", Path: workDir})
	claude.launchState.SetTrustStore(claudeStore)
	aider := NewWithData(fields.Data{Title: "trust-aider", Program: "aider", Path: workDir})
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
	inst := NewWithData(fields.Data{Title: "destroy-prompt", UUID: "destroy-prompt-uuid", Program: "claude", OneShot: true, Prompt: string(prompt)})
	path := inst.launchCommand("").StdinFile
	require.NotEmpty(t, path)
	t.Cleanup(func() { _ = os.Remove(path) })
	require.FileExists(t, path)

	require.NoError(t, inst.Destroy())

	assert.NoFileExists(t, path)
}
