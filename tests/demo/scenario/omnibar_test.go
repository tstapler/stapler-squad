package scenario

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Every program an alias or workflow starts must be a seeded canned agent, and every
// directory it names must be seeded, or a recording would fall through to a real CLI.
func TestOmnibarAndReusableBundlesStartOnlySeededAgents(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"omnibar", "reusable"} {
		b, err := BuildBundle(name, refA())
		if err != nil {
			t.Fatal(err)
		}
		agents, dirs := map[string]bool{}, map[string]bool{}
		for _, a := range b.Agents {
			agents[a.Name] = true
		}
		for _, r := range b.HomeRepos {
			dirs[r.Dir] = true
		}
		for _, a := range b.Aliases {
			if !agents[a.Program] || !dirs[strings.TrimPrefix(a.Path, "~/")] {
				t.Errorf("alias %s: program %q or path %q is not seeded", a.Name, a.Program, a.Path)
			}
		}
		for _, w := range b.Workflows {
			if !agents[w.Program] || !dirs[w.HomeDir] {
				t.Errorf("workflow %s: program %q or dir %q is not seeded", w.Slug, w.Program, w.HomeDir)
			}
		}
	}
}

func TestSeedFilesWritesAgentsWithAClaudeStandInThatRefusesPrintMode(t *testing.T) {
	t.Parallel()
	c, err := Compose([]string{"omnibar"}, Deps{WriteSessions: func(string, []SessionRecord) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := c.SeedFiles(dir, refA()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{demoAgent, "claude"} {
		info, err := os.Stat(filepath.Join(dir, agentBinDir, name))
		if err != nil || info.Mode()&0o100 == 0 {
			t.Fatalf("%s is not an executable: %v", name, err)
		}
	}
	// The server's own headless calls must fail fast instead of blocking on the canned agent.
	if err := exec.Command(filepath.Join(dir, agentBinDir, "claude"), "-p", "hi").Run(); err == nil { //nolint:norawexec // one-shot Run of a seeded stand-in script that exits at once
		t.Fatal("claude -p succeeded")
	}
}

func TestSeedFilesAlwaysWritesClaudeAndFailingGHStandIns(t *testing.T) {
	t.Parallel()
	c, err := Compose([]string{DefaultName}, Deps{WriteDefault: func(string, int) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := c.SeedFiles(dir, refA()); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, agentBinDir)
	if err := exec.Command(filepath.Join(bin, "claude"), "-p", "hi").Run(); err == nil { //nolint:norawexec // one-shot Run of a seeded stand-in script that exits at once
		t.Error("claude -p succeeded")
	}
	if err := exec.Command(filepath.Join(bin, "gh"), "auth", "token").Run(); err == nil { //nolint:norawexec // one-shot Run of a seeded stand-in script that exits at once
		t.Error("gh succeeded")
	}
}
