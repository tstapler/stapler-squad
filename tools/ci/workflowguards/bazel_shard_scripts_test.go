package workflowguards

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/internal/reporoot"
	"gopkg.in/yaml.v3"
)

func coverageStep(t *testing.T, name string) string {
	t.Helper()
	root, err := reporoot.Find()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, ".github/workflows/bazel.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct{ Steps []struct{ Name, Run string } }
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatal(err)
	}
	for _, s := range wf.Jobs["coverage"].Steps {
		if s.Name == name {
			return s.Run
		}
	}
	t.Fatalf("no coverage step %q", name)
	return ""
}

// runStep runs a step script the way Actions does, in a directory holding affected.txt (none for "-").
func runStep(t *testing.T, script, affected, path string, env ...string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if affected != "-" {
		if err := os.WriteFile(filepath.Join(dir, "affected.txt"), []byte(affected), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	output := filepath.Join(dir, "output")
	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
	cmd.Dir = dir
	cmd.Env = append([]string{"PATH=" + path + os.Getenv("PATH"), "GITHUB_OUTPUT=" + output}, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out) + err.Error(), ""
	}
	set, err := os.ReadFile(output)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(out), string(set)
}

func TestShardNeed_should_SkipOnlyWhenEveryGateIsFalse(t *testing.T) {
	t.Parallel()
	script := coverageStep(t, "Anything for this shard?")
	off := []string{"MODE=subset", "GUARDS=false", "ORACLE=false", "SCANNER=false", "MCP=false", "SMOKE=false", "JEST=false"}
	for _, shard := range []string{"race", "guards", "smoke", "jest"} {
		base := []string{"SHARD=" + shard, "GITHUB_EVENT_NAME=pull_request"}
		if _, got := runStep(t, script, "//config:config_test\n", "", append(base, off...)...); got != "run=false\n" {
			t.Errorf("%s with every gate false: %q", shard, got)
		}
		// A selector that failed or did not run leaves the gates unset.
		if _, got := runStep(t, script, "", "", append(base, "MODE=all")...); got != "run=true\n" {
			t.Errorf("%s with unset gates: %q", shard, got)
		}
	}
	env := append([]string{"SHARD=race", "GITHUB_EVENT_NAME=pull_request"}, off...)
	if _, got := runStep(t, script, "//session/git:git_test\n", "", env...); got != "run=true\n" {
		t.Errorf("affected session test must run the race shard: %q", got)
	}
}

func TestRaceStep_should_AlwaysAddServerMCP_When_ItsGateIsOpen(t *testing.T) {
	t.Parallel()
	script := coverageStep(t, "Race on affected targets")
	bin := t.TempDir()
	fake := "#!/bin/sh\nif [ \"$1\" = query ]; then echo //server:server_test; else echo \"bazel $*\"; fi\n"
	if err := os.WriteFile(filepath.Join(bin, "bazel"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		affected, mode, mcp string
		want, not           string
	}{
		"subset":          {"//server:server_test\n", "subset", "false", "//server:server_test", "//server/mcp/..."},
		"subset with mcp": {"//server:server_test\n", "subset", "true", "//server:server_test //server/mcp/...", "nothing"},
		"everything":      {"//...\n", "all", "", "//server/mcp/...", "//server:server_test"},
		"nothing":         {"", "none", "false", "nothing to race", "bazel test"},
		"selector died":   {"-", "all", "", "exit status 1", "bazel test"},
	} {
		out, _ := runStep(t, script, c.affected, bin+string(os.PathListSeparator), "MODE="+c.mode, "MCP="+c.mcp)
		if !strings.Contains(out, c.want) || strings.Contains(out, c.not) {
			t.Errorf("%s: want %q and not %q in:\n%s", name, c.want, c.not, out)
		}
	}
}
