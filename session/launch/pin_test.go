package launch

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/launchcmd"
)

func setPinning(t *testing.T, on bool) {
	t.Helper()
	envtest.NewIsolatedStateDir(t)
	cfg := config.LoadConfig()
	cfg.FeatureFlags = map[string]bool{config.FlagSessionHookPinning: on}
	require.NoError(t, config.SaveConfig(cfg))
}

func pinState() *State {
	return &State{hookTarget: func() hookTarget {
		return hookTarget{Binary: "/opt/ssq-hooks", Socket: "/run/hook.sock", Instance: "fp"}
	}}
}

type pinned struct {
	DisableAllHooks *bool             `json:"disableAllHooks"`
	Env             map[string]string `json:"env"`
	Hooks           map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type, Command string
			Args          []string
			Timeout       int
		} `json:"hooks"`
	} `json:"hooks"`
}

// settingsArgs returns the positions of every --settings flag and of "--" (or len).
func settingsArgs(cmd launchcmd.ExecCommand) (at []int, end int) {
	end = len(cmd.Argv)
	for i, a := range cmd.Argv {
		if isSettingsFlag(a) {
			at = append(at, i)
		}
		if a == launchcmd.Arg(flagEndOfOptions) && end == len(cmd.Argv) {
			end = i
		}
	}
	return at, end
}

func decodePinned(t *testing.T, a launchcmd.Arg) pinned {
	t.Helper()
	lit, ok := a.(launchcmd.Literal)
	require.True(t, ok)
	var p pinned
	require.NoError(t, json.Unmarshal([]byte(lit), &p))
	return p
}

func TestCommand_should_PinTheHookInOneSettingsFlag_When_FlagIsOn(t *testing.T) {
	setPinning(t, true)

	cmd := pinState().Command(Input{
		ConfiguredProgram: "claude", SessionUUID: "uuid-1", Prompt: "do it",
		EnvVars: map[string]string{"ANTHROPIC_BASE_URL": "http://proxy", "LD_LIBRARY_PATH": "/mine"},
	})

	at, end := settingsArgs(cmd)
	require.Len(t, at, 1, "claude reads only the last --settings, so env and hook share one")
	require.Less(t, at[0], end, "past -- the flag would be prompt text")
	p := decodePinned(t, cmd.Argv[at[0]+1])
	require.NotNil(t, p.DisableAllHooks)
	assert.False(t, *p.DisableAllHooks)
	require.Len(t, p.Hooks["PreToolUse"], 1)
	group := p.Hooks["PreToolUse"][0]
	assert.Empty(t, group.Matcher, "every tool")
	require.Len(t, group.Hooks, 2)
	// Exec form: with no shell, SHELLOPTS=noexec and friends cannot skip the check.
	check, guard := group.Hooks[0], group.Hooks[1]
	assert.Equal(t, "/opt/ssq-hooks", check.Command)
	assert.Equal(t, []string{"check", "--pinned", "--socket", "/run/hook.sock", "--instance", "fp"}, check.Args)
	assert.Equal(t, pinnedHookTimeoutSeconds, check.Timeout)
	assert.Nil(t, guard.Args)
	assert.Contains(t, guard.Command, "[ -x '/opt/ssq-hooks' ] || ")
	assert.NotContains(t, p.Env, "LD_TRACE_LOADED_OBJECTS", "the loader acts on it even when empty")
	assert.Equal(t, map[string]string{
		"CLAUDE_CODE_SHELL_PREFIX": "", "SHELLOPTS": "", "GLIBC_TUNABLES": "", "LD_DEBUG": "",
		"LD_PRELOAD": "", "LD_AUDIT": "",
		"DYLD_INSERT_LIBRARIES": "", "DYLD_LIBRARY_PATH": "",
		"BASH_ENV": "", "GOMAXPROCS": "", "GOMEMLIMIT": "", "GODEBUG": "", "GOGC": "", "GOTRACEBACK": "",
		"LD_LIBRARY_PATH": "/mine", "ANTHROPIC_BASE_URL": "http://proxy",
		"STAPLER_SESSION_UUID": "uuid-1",
	}, p.Env)
}

func TestCommand_should_ComeAfterTheSessionsOwnSettings_When_PromptedSessionPassesOne(t *testing.T) {
	setPinning(t, true)

	cmd := pinState().Command(Input{ConfiguredProgram: "claude", CLIFlags: `--settings {}`, ResumeSessionID: "abc"})

	at, _ := settingsArgs(cmd)
	require.Len(t, at, 2)
	assert.NotNil(t, decodePinned(t, cmd.Argv[at[1]+1]).DisableAllHooks, "the pin is last, so it wins")
}

func TestCommand_should_NotPin_When_FlagOffRemoteOrNotClaude(t *testing.T) {
	for name, tc := range map[string]struct {
		on bool
		in Input
	}{
		"flag off":   {false, Input{ConfiguredProgram: "claude"}},
		"remote":     {true, Input{ConfiguredProgram: "claude", Remote: true}},
		"not claude": {true, Input{ConfiguredProgram: "aider"}},
	} {
		t.Run(name, func(t *testing.T) {
			setPinning(t, tc.on)

			at, _ := settingsArgs(pinState().Command(tc.in))

			assert.Empty(t, at)
		})
	}
}

// claude continues when an exec-form hook cannot start, so the second hook must block then.
func TestHookTargetGuard_should_Exit2_When_TheBinaryCannotRun(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "it's here")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	present := filepath.Join(dir, "ssq-hooks")
	require.NoError(t, os.WriteFile(present, []byte("#!/bin/sh\n"), 0o700))
	dynamic, err := filepath.EvalSymlinks("/bin/sh")
	require.NoError(t, err)
	cases := map[string]struct {
		binary string
		want   int
	}{
		"missing": {filepath.Join(dir, "absent"), 2},
		"present": {present, 0},
	}
	if runtime.GOOS == "linux" {
		// A loader variable can stop a dynamic binary from running, so it is refused.
		cases["dynamically linked"] = struct {
			binary string
			want   int
		}{dynamic, 2}
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hooks := hookTarget{Binary: tc.binary}.hooks()
			guard, ok := hooks[len(hooks)-1].(map[string]any)["command"].(string)
			require.True(t, ok)

			err := safeexec.CommandContext(t.Context(), "/bin/sh", "-c", guard).Run()

			code := 0
			var exit interface{ ExitCode() int }
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, code)
		})
	}
}
