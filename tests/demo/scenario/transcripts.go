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

// fallbackAgent backs the "claude" stand-in when no scenario brings its own agent.
func fallbackAgent() Agent {
	return Agent{Name: "demo-claude", Idle: "agent-idle.txt", Result: "agent-working.txt"}
}

// writeAgents writes each canned agent, plus "claude" and failing "gh" stand-ins so that
// nothing the server starts by those names during a recording reaches a real CLI.
func writeAgents(dir string, agents []Agent) error {
	if len(agents) == 0 {
		agents = []Agent{fallbackAgent()}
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
	if err := fixtures.WriteClaudeStandIn(dir, agents[0].Name); err != nil {
		return err
	}
	return fixtures.WriteFailingGH(dir)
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
