package scenario

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tstapler/stapler-squad/tests/demo/scenario/fixtures"
)

//go:embed transcripts/*.txt
var transcripts embed.FS

func writeTranscript(dir string, t Terminal) (string, error) {
	data, err := transcripts.ReadFile("transcripts/" + t.Transcript)
	if err != nil {
		return "", fmt.Errorf("terminal %s: %w", t.ID, err)
	}
	if t.Page != "" {
		return fixtures.WriteBrowserProgram(dir, t.ID, data, t.Page)
	}
	if t.Prompt != "" {
		prompt, err := transcripts.ReadFile("transcripts/" + t.Prompt)
		if err != nil {
			return "", fmt.Errorf("terminal %s: %w", t.ID, err)
		}
		return fixtures.WriteGateProgram(dir, t.ID, data, prompt)
	}
	return fixtures.WriteTerminalProgram(dir, t.ID, data)
}

// agentBinDir is below the server's data dir; record-website-demos.sh puts it first on PATH.
const agentBinDir = "bin"

// writeAgents writes each canned agent, plus a "claude" stand-in so that nothing the server
// starts by that name during a recording reaches a real Claude CLI.
func writeAgents(dir string, agents []Agent) error {
	if len(agents) == 0 {
		return nil
	}
	for _, a := range agents {
		idle, err := transcripts.ReadFile("transcripts/" + a.Idle)
		if err != nil {
			return fmt.Errorf("agent %s: %w", a.Name, err)
		}
		result, err := transcripts.ReadFile("transcripts/" + a.Result)
		if err != nil {
			return fmt.Errorf("agent %s: %w", a.Name, err)
		}
		if err := fixtures.WriteAgentProgram(dir, a.Name, idle, result); err != nil {
			return fmt.Errorf("agent %s: %w", a.Name, err)
		}
	}
	return fixtures.WriteClaudeStandIn(dir, agents[0].Name)
}

// ensureFixtureRepo creates and commits the named fixture repo once, returning its directory.
func ensureFixtureRepo(workdir, name string) (string, error) {
	dir := filepath.Join(workdir, "demo", "shop", name)
	return dir, initFixtureRepo(dir, name)
}

// initFixtureRepo creates and commits the named fixture repo at dir unless it is already there.
func initFixtureRepo(dir, name string) error {
	files, ok := fixtureRepos()[name]
	if !ok {
		return fmt.Errorf("unknown fixture repo %q", name)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return nil
	}
	return fixtures.InitRepo(dir, files, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
}
