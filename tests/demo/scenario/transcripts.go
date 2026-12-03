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

// ensureFixtureRepo creates and commits the named fixture repo once, returning its directory.
func ensureFixtureRepo(workdir, name string) (string, error) {
	files, ok := fixtureRepos()[name]
	if !ok {
		return "", fmt.Errorf("unknown fixture repo %q", name)
	}
	dir := filepath.Join(workdir, "demo", "shop", name)
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return dir, nil
	}
	return dir, fixtures.InitRepo(dir, files, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
}
