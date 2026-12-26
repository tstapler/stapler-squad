package github

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func commit(nodes ...mainCheckNode) mainHistoryCommit {
	var c mainHistoryCommit
	c.StatusCheckRollup = &struct {
		Contexts struct {
			Nodes []mainCheckNode `json:"nodes"`
		} `json:"contexts"`
	}{}
	c.StatusCheckRollup.Contexts.Nodes = nodes
	return c
}

func run(name, conclusion string) mainCheckNode {
	return mainCheckNode{Name: name, Status: "COMPLETED", Conclusion: conclusion}
}

func TestLatestResults_should_TakeNewestCompletedResult_When_HeadIsUnfinished(t *testing.T) {
	t.Parallel()
	got := latestResults([]string{"bazel", "lint", "legacy", "gone"}, []mainHistoryCommit{
		commit(mainCheckNode{Name: "bazel", Status: "IN_PROGRESS"}, run("lint", "CANCELLED")),
		{},
		commit(run("bazel", "FAILURE"), mainCheckNode{Context: "legacy", State: "PENDING"}, run("unrequired", "FAILURE")),
		commit(run("bazel", "SUCCESS")),
	})
	assert.Equal(t, map[string]CheckResult{"bazel": CheckFailing, "lint": CheckUnknown, "legacy": CheckUnknown}, got)
}

func TestLatestResults_should_Fail_When_AnyRunOfTheNameFailsOnThatCommit(t *testing.T) {
	t.Parallel()
	for _, nodes := range [][]mainCheckNode{
		{run("bazel", "FAILURE"), run("bazel", "SUCCESS")},
		{run("bazel", "SUCCESS"), run("bazel", "TIMED_OUT")},
	} {
		assert.Equal(t, CheckFailing, latestResults([]string{"bazel"}, []mainHistoryCommit{commit(nodes...)})["bazel"])
	}
	passed := latestResults([]string{"s"}, []mainHistoryCommit{commit(mainCheckNode{Context: "s", State: "SUCCESS"}, run("s", "CANCELLED"))})
	assert.Equal(t, CheckPassing, passed["s"])
}

func TestFirstParentChain_should_SkipCommitsAMergeBroughtIn(t *testing.T) {
	t.Parallel()
	node := func(oid string, parents ...string) mainHistoryCommit {
		c := mainHistoryCommit{OID: oid}
		for _, p := range parents {
			c.Parents.Nodes = append(c.Parents.Nodes, struct {
				OID string `json:"oid"`
			}{p})
		}
		return c
	}
	history := []mainHistoryCommit{node("merge", "base", "pr"), node("pr", "base"), node("base", "old"), node("old")}
	got := make([]string, 0, 2)
	for _, c := range firstParentChain(history, 2) {
		got = append(got, c.OID)
	}
	assert.Equal(t, []string{"merge", "base"}, got)
}
