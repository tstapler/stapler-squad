package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubServer stands in for ./stapler-squad: it saves its environment, then leaves behind a
// tmux pane and a detached "browser" that each write into the demo dir two seconds later.
const stubServer = `#!/bin/sh
dir=""; prev=""
for a; do [ "$prev" = --test-dir ] && dir=$a; prev=$a; done
tmux -L "$STAPLER_SQUAD_TMUX_SOCKET" new-session -d "trap '' HUP; sleep 2; mkdir -p '$dir/pane' && : > '%[1]s/pane.done'"
sh -c 'sleep 2; mkdir -p "${0%%/*}/browser" && : > "%[1]s/browser.done"' "$dir/profile" >/dev/null 2>&1 &
env > '%[1]s/server.env.tmp' && mv '%[1]s/server.env.tmp' '%[1]s/server.env'
exec sleep 60
`

// runRecordScript runs the real script with a stub server, seeder, curl and playwright.
func runRecordScript(t *testing.T, developerEnv []string) (work, output string) {
	t.Helper()
	for _, tool := range []string{"bash", "tmux", "jq", "python3", "ps", "awk"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	work = t.TempDir()
	// tmux socket paths are limited to about 100 bytes, which t.TempDir can exceed.
	sockets, err := os.MkdirTemp("/tmp", "ssqt")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(sockets) })
	stubs := filepath.Join(work, "bin")
	require.NoError(t, os.MkdirAll(stubs, 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(work, "tmp"), 0o750))
	for name, body := range map[string]string{
		"server": fmt.Sprintf(stubServer, work),
		"seed":   "#!/bin/sh\nexit 0\n",
		"curl":   fmt.Sprintf("#!/bin/sh\ni=0; while [ ! -f '%s/server.env' ] && [ $i -lt 100 ]; do sleep 0.1; i=$((i+1)); done\n", work),
		"npx":    "#!/bin/sh\nexit 1\n",
	} {
		// #nosec G306 -- test stubs must be executable.
		require.NoError(t, os.WriteFile(filepath.Join(stubs, name), []byte(body), 0o700))
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "scripts", "record-website-demos.sh"))
	require.NoError(t, err)
	cmd := exec.CommandContext(t.Context(), "bash", script, "--out", filepath.Join(work, "out")) //nolint:norawexec // WaitDelay is set below; safeexec would pull telemetry into this tool
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = append([]string{
		"PATH=" + stubs + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + work, "TMPDIR=" + filepath.Join(work, "tmp"), "TMUX_TMPDIR=" + sockets,
		"SSQ_BIN=" + filepath.Join(stubs, "server"), "SSQ_SEED_BIN=" + filepath.Join(stubs, "seed"),
		"GITHUB_SHA=abc",
	}, developerEnv...)
	out, err := cmd.CombinedOutput()
	require.Error(t, err, "the stub playwright records nothing")
	require.Contains(t, string(out), "no clips were recorded", string(out))
	return work, string(out)
}

func TestRecordScriptGivesTheServerOnlyAllowListedEnvironment(t *testing.T) {
	t.Parallel()
	leaked := []string{"GH_TOKEN", "GITHUB_TOKEN", "ANTHROPIC_API_KEY", "SSH_AUTH_SOCK", "OTEL_EXPORTER_OTLP_ENDPOINT", "DD_API_KEY", "DEVELOPER_ONLY"}
	developer := make([]string, 0, len(leaked)+1)
	for _, name := range leaked {
		developer = append(developer, name+"=secret-value")
	}
	work, _ := runRecordScript(t, append(developer, "OTEL_ENABLED=true"))

	data, err := os.ReadFile(filepath.Join(work, "server.env"))
	require.NoError(t, err)
	env := string(data)
	for _, name := range leaked {
		assert.NotContains(t, env, name+"=")
	}
	assert.NotContains(t, env, "secret-value")
	for _, want := range []string{"OTEL_ENABLED=false", "OTEL_SDK_DISABLED=true", "STAPLER_SQUAD_TMUX_SOCKET=ssq-website-demos-", "HOME=" + work + "/tmp/ssq-home-"} {
		assert.Contains(t, env, want)
	}
	var path string
	for _, line := range strings.Split(env, "\n") {
		if v, ok := strings.CutPrefix(line, "PATH="); ok {
			path = v
		}
	}
	assert.True(t, strings.HasPrefix(path, work+"/tmp/ssq-demo-"), "the stand-ins come first on PATH: %s", path)
}

// A pane process or a headless browser that outlives tmux would recreate the demo dir after rm.
func TestRecordScriptWaitsForItsOwnProcessesBeforeRemovingTheDemoDir(t *testing.T) {
	t.Parallel()
	work, output := runRecordScript(t, nil)
	assert.FileExists(t, filepath.Join(work, "pane.done"), output)
	assert.FileExists(t, filepath.Join(work, "browser.done"), output)
	left, err := filepath.Glob(filepath.Join(work, "tmp", "ssq-*"))
	require.NoError(t, err)
	assert.Empty(t, left, output)
}
