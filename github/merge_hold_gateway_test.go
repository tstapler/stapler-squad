package github

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installScriptedGHForTest puts a `gh` on PATH that logs its arguments and runs
// the given shell case arms against them.
func installScriptedGHForTest(t *testing.T, arms string) (calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$1 $2 $3 $4 $5 $6 $7 $8\" >> '" + log + "'\ncase \"$*\" in\n" + arms + "\nesac\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	stubGHAuthForTest(t)
	return func() []string {
		data, err := os.ReadFile(log)
		require.NoError(t, err)
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		return lines
	}
}

func TestGetMainHealth_should_JoinRequiredChecksWithHistory(t *testing.T) {
	const history = `{"data":{"repository":{"defaultBranchRef":{"name":"main","target":{"history":{"nodes":[` +
		`{"oid":"a","parents":{"nodes":[]},"statusCheckRollup":{"contexts":{"nodes":[` +
		`{"name":"bazel","status":"COMPLETED","conclusion":"FAILURE"},{"context":"lint","state":"SUCCESS"}]}}}]}}}}}}`
	installScriptedGHForTest(t, `"api graphql"*) echo '`+history+`' ;;
*rules/branches/main*) echo '["lint","bazel"]' ;;
*branches/main*) echo '["bazel"]' ;;`)

	got, err := GetMainHealth(context.Background(), tstaplerSquadRef())
	require.NoError(t, err)
	assert.Equal(t, MainHealth{Branch: "main", Required: map[string]CheckResult{"bazel": CheckFailing, "lint": CheckPassing}}, got)
}

func TestListOpenPRs_should_ReportArmedMethod(t *testing.T) {
	installScriptedGHForTest(t, `"pr list"*) echo '[{"number":1,"autoMergeRequest":{"mergeMethod":"REBASE"}},{"number":2,"autoMergeRequest":null}]' ;;`)

	got, err := ListOpenPRs(context.Background(), tstaplerSquadRef())
	require.NoError(t, err)
	assert.Equal(t, []OpenPR{{Number: 1, AutoMergeMethod: "REBASE"}, {Number: 2}}, got)
}

func TestAutoMergeToggles_should_PassTheMethodFlag(t *testing.T) {
	calls := installScriptedGHForTest(t, `*) ;;`)
	ctx, ref := context.Background(), tstaplerSquadRef()

	require.NoError(t, DisableAutoMerge(ctx, ref, 7))
	for _, method := range []string{"MERGE", "SQUASH", "REBASE"} {
		require.NoError(t, EnableAutoMerge(ctx, ref, 7, method))
	}
	const base = "pr merge 7 --repo tstapler/stapler-squad "
	assert.Equal(t, []string{base + "--disable-auto", base + "--auto --merge", base + "--auto --squash", base + "--auto --rebase"}, calls())
}

func TestListOpenPRs_should_ReturnStderr_When_GHFails(t *testing.T) {
	installScriptedGHForTest(t, `*) echo 'no permission' >&2; exit 1 ;;`)

	_, err := ListOpenPRs(context.Background(), tstaplerSquadRef())
	assert.ErrorContains(t, err, "no permission")
}
