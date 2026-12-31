package launch

// pin.go passes a claude session's approval hook on the command line (--settings), which
// project settings files cannot disable or override. Behind config.FlagSessionHookPinning.
// Measured on claude 2.1.358; only the last --settings flag applies, so there is one payload.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/internal/hookipc"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/launchcmd"
)

// pinnedHookTimeoutSeconds must exceed ssq-hooks' own deadline: claude runs the tool when
// it times a hook out.
const pinnedHookTimeoutSeconds = 60

// pinnedEnvGuards are variables a project's `env` block could otherwise use to replace or
// kill the hook's shell. They are blanked unless the session's own env vars set them.
var pinnedEnvGuards = []string{
	"CLAUDE_CODE_SHELL_PREFIX",
	"LD_PRELOAD", "LD_AUDIT", "LD_LIBRARY_PATH",
	"DYLD_INSERT_LIBRARIES", "DYLD_LIBRARY_PATH",
}

// hookTarget is where the pinned hook runs from and whom it asks. A zero Socket or
// Instance still yields a hook, which then refuses every call.
type hookTarget struct {
	Binary   string
	Socket   string
	Instance string
}

// pinsHook reports whether in, a claude launch, gets its hook through --settings.
func pinsHook(in Input, cfg *config.Config) bool {
	return !in.Remote && cfg.GetFeatureFlag(config.FlagSessionHookPinning)
}

// localHookTarget is this process's installed ssq-hooks and hook socket.
func localHookTarget() hookTarget {
	t := hookTarget{Binary: "ssq-hooks"}
	if path, err := exec.LookPath("ssq-hooks"); err == nil && filepath.IsAbs(path) {
		t.Binary = path
	} else if home, err := os.UserHomeDir(); err == nil {
		t.Binary = filepath.Join(home, ".local", "bin", "ssq-hooks")
	}
	endpoint, err := hookipc.ResolveEndpoint("")
	if err != nil {
		log.Error("hook pinning: no hook socket, pinned sessions will have every tool call refused", "err", err)
		return t
	}
	t.Socket, t.Instance = endpoint.SocketPath, string(endpoint.InstanceFingerprint)
	return t
}

// command fails closed: any exit but 0, a missing binary included, becomes 2 (block).
func (t hookTarget) command() string {
	return launchcmd.Quote(t.Binary) + " check --pinned --socket " + launchcmd.Quote(t.Socket) +
		" --instance " + launchcmd.Quote(t.Instance) + " || exit 2"
}

func pinnedSettings(in Input, target hookTarget) (string, error) {
	env := make(map[string]string, len(pinnedEnvGuards)+1)
	for _, name := range pinnedEnvGuards {
		env[name] = ""
	}
	if in.SessionUUID != "" {
		env["STAPLER_SESSION_UUID"] = in.SessionUUID
	}
	for k, v := range ResolveEnvVars(in.ConfiguredProgram, in.EnvVars) {
		env[k] = v
	}
	payload, err := json.Marshal(map[string]any{
		"disableAllHooks": false,
		"env":             env,
		"hooks": map[string]any{"PreToolUse": []any{map[string]any{
			"hooks": []any{map[string]any{"type": "command", "command": target.command(), "timeout": pinnedHookTimeoutSeconds}},
		}}},
	})
	return string(payload), err
}

// appendPinnedSettings puts the pinned --settings after every other flag (the last one
// wins) and before "--", past which claude reads only positional text.
func (s *State) appendPinnedSettings(in Input, cmd launchcmd.ExecCommand) launchcmd.ExecCommand {
	target := localHookTarget
	if s.hookTarget != nil {
		target = s.hookTarget
	}
	payload, err := pinnedSettings(in, target())
	if err != nil { // unreachable: only strings, bools and ints
		log.Error("hook pinning: cannot encode settings", "session", in.Title, "err", err)
		return cmd
	}
	end := slices.Index(cmd.Argv, launchcmd.Arg(flagEndOfOptions))
	if end < 0 {
		end = len(cmd.Argv)
	}
	if slices.ContainsFunc(cmd.Argv[:end], isSettingsFlag) {
		log.Warn("hook pinning: the session's own --settings flag is overridden by the pinned one", "session", in.Title)
	}
	cmd.Argv = slices.Insert(slices.Clone(cmd.Argv), end,
		launchcmd.Arg(launchcmd.MustFlag("--settings")), launchcmd.Arg(launchcmd.Literal(payload)))
	return cmd
}

func isSettingsFlag(a launchcmd.Arg) bool {
	switch v := a.(type) {
	case launchcmd.Flag:
		return v.Name() == "--settings"
	case launchcmd.Literal:
		return v == "--settings" || strings.HasPrefix(string(v), "--settings=")
	}
	return false
}
