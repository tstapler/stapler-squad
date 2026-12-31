package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/domain"
)

// mainHistoryDepth bounds how far back a required check's latest completed
// result is looked for: a busy default branch's head is usually still pending.
// mainHistoryFetch is larger because history interleaves merged PR commits.
const (
	mainHistoryDepth = 10
	mainHistoryFetch = 100
)

// CheckResult is a required check's latest completed result on the default branch.
type CheckResult int

const (
	// CheckUnknown means the check ran in the history window but has not completed.
	CheckUnknown CheckResult = iota
	CheckPassing
	CheckFailing
)

// MainHealth is the state of a repository's required checks on its default branch.
type MainHealth struct {
	Branch string
	// Required maps each required check to its latest completed result. A check
	// that ran on no commit in the history window is absent.
	Required map[string]CheckResult
}

// OpenPR is an open pull request and, when auto-merge is armed, its merge method.
type OpenPR struct {
	Number int
	// AutoMergeMethod is MERGE, SQUASH or REBASE; "" when auto-merge is off.
	AutoMergeMethod string
}

type mainCheckNode struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Context    string `json:"context"`
	State      string `json:"state"`
}

type mainHistoryCommit struct {
	OID     string `json:"oid"`
	Parents struct {
		Nodes []struct {
			OID string `json:"oid"`
		} `json:"nodes"`
	} `json:"parents"`
	StatusCheckRollup *struct {
		Contexts struct {
			Nodes []mainCheckNode `json:"nodes"`
		} `json:"contexts"`
	} `json:"statusCheckRollup"`
}

const mainHistoryQuery = `query($owner:String!,$repo:String!,$depth:Int!){repository(owner:$owner,name:$repo){defaultBranchRef{name target{... on Commit{history(first:$depth){nodes{oid parents(first:1){nodes{oid}} statusCheckRollup{contexts(first:100){nodes{... on CheckRun{name status conclusion} ... on StatusContext{context state}}}}}}}}}}}`

// GetMainHealth reads the default branch's required checks (branch protection
// and rulesets) and each one's latest completed result.
func GetMainHealth(ctx context.Context, ref RepoRef) (MainHealth, error) {
	out, err := runGHFor(ctx, ref, "merge_hold.history", "api", "graphql",
		"-f", "query="+mainHistoryQuery, "-f", "owner="+ref.Owner(), "-f", "repo="+ref.Repo(),
		"-F", "depth="+strconv.Itoa(mainHistoryFetch))
	if err != nil {
		return MainHealth{}, err
	}
	var body struct {
		Data struct {
			Repository struct {
				DefaultBranchRef struct {
					Name   string `json:"name"`
					Target struct {
						History struct {
							Nodes []mainHistoryCommit `json:"nodes"`
						} `json:"history"`
					} `json:"target"`
				} `json:"defaultBranchRef"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &body); err != nil {
		return MainHealth{}, fmt.Errorf("parse default branch history of %s: %w", ref, err)
	}
	head := body.Data.Repository.DefaultBranchRef
	if head.Name == "" {
		return MainHealth{}, fmt.Errorf("repository %s has no default branch", ref)
	}
	required, err := requiredChecks(ctx, ref, head.Name)
	if err != nil {
		return MainHealth{}, err
	}
	return MainHealth{Branch: head.Name, Required: latestResults(required, firstParentChain(head.Target.History.Nodes, mainHistoryDepth))}, nil
}

// firstParentChain keeps the commits that were the branch's own tip, newest
// first. Commits a merge brought in carry their PR's check results, which say
// nothing about the branch.
func firstParentChain(commits []mainHistoryCommit, depth int) []mainHistoryCommit {
	if len(commits) == 0 {
		return nil
	}
	byOID := make(map[string]mainHistoryCommit, len(commits))
	for _, c := range commits {
		byOID[c.OID] = c
	}
	chain := []mainHistoryCommit{commits[0]}
	for len(chain) < depth {
		parents := chain[len(chain)-1].Parents.Nodes
		if len(parents) == 0 {
			break
		}
		next, ok := byOID[parents[0].OID]
		if !ok {
			break
		}
		chain = append(chain, next)
	}
	return chain
}

func requiredChecks(ctx context.Context, ref RepoRef, branch string) ([]string, error) {
	base := fmt.Sprintf("repos/%s/%s/", ref.Owner(), ref.Repo())
	protected, err := runGHFor(ctx, ref, "merge_hold.protection", "api", base+"branches/"+branch,
		"--jq", ".protection.required_status_checks.contexts // []")
	if err != nil {
		return nil, err
	}
	ruled, err := runGHFor(ctx, ref, "merge_hold.rules", "api", base+"rules/branches/"+branch,
		"--jq", `[.[] | select(.type=="required_status_checks") | .parameters.required_status_checks[].context]`)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, raw := range [][]byte{protected, ruled} {
		var part []string
		if err := json.Unmarshal(raw, &part); err != nil {
			return nil, fmt.Errorf("parse required checks of %s: %w", ref, err)
		}
		names = append(names, part...)
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// latestResults walks commits newest first and takes each required check's
// first completed result. A commit with several runs of one name fails if any fails.
func latestResults(required []string, commits []mainHistoryCommit) map[string]CheckResult {
	results := make(map[string]CheckResult, len(required))
	for _, c := range commits {
		if c.StatusCheckRollup == nil {
			continue
		}
		onCommit := map[string]CheckResult{}
		for _, n := range c.StatusCheckRollup.Contexts.Nodes {
			name, res := n.result()
			if onCommit[name] != CheckFailing && res >= onCommit[name] {
				onCommit[name] = res
			}
		}
		for name, res := range onCommit {
			if slices.Contains(required, name) && results[name] == CheckUnknown {
				results[name] = res
			}
		}
	}
	return results
}

// result classifies one rollup node. Cancelled, stale and unfinished runs say
// nothing about the branch, so they are CheckUnknown.
func (n mainCheckNode) result() (string, CheckResult) {
	name, outcome := n.Name, n.Conclusion
	if n.Context != "" {
		name, outcome = n.Context, n.State
	} else if n.Status != "COMPLETED" {
		return name, CheckUnknown
	}
	switch strings.ToUpper(outcome) {
	case "SUCCESS", "NEUTRAL", "SKIPPED":
		return name, CheckPassing
	case "FAILURE", "ERROR", "TIMED_OUT", "STARTUP_FAILURE", "ACTION_REQUIRED":
		return name, CheckFailing
	}
	return name, CheckUnknown
}

// ListOpenPRs returns ref's open pull requests with their auto-merge state.
func ListOpenPRs(ctx context.Context, ref RepoRef) ([]OpenPR, error) {
	out, err := runGHFor(ctx, ref, "merge_hold.list", "pr", "list", "--repo", ghRepoArg(ref),
		"--state", "open", "--limit", "1000", "--json", "number,autoMergeRequest")
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Number           int `json:"number"`
		AutoMergeRequest *struct {
			MergeMethod string `json:"mergeMethod"`
		} `json:"autoMergeRequest"`
	}
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("parse open PRs of %s: %w", ref, err)
	}
	prs := make([]OpenPR, len(rows))
	for i, r := range rows {
		prs[i] = OpenPR{Number: r.Number}
		if r.AutoMergeRequest != nil {
			prs[i].AutoMergeMethod = r.AutoMergeRequest.MergeMethod
		}
	}
	return prs, nil
}

// DisableAutoMerge disarms GitHub auto-merge on a pull request.
func DisableAutoMerge(ctx context.Context, ref RepoRef, number int) error {
	_, err := runGHFor(ctx, ref, "merge_hold.disable", "pr", "merge", strconv.Itoa(number),
		"--repo", ghRepoArg(ref), "--disable-auto")
	return err
}

// EnableAutoMerge arms GitHub auto-merge with method (MERGE, SQUASH or REBASE).
func EnableAutoMerge(ctx context.Context, ref RepoRef, number int, method string) error {
	flag := "--squash"
	switch method {
	case "MERGE":
		flag = "--merge"
	case "REBASE":
		flag = "--rebase"
	}
	_, err := runGHFor(ctx, ref, "merge_hold.enable", "pr", "merge", strconv.Itoa(number),
		"--repo", ghRepoArg(ref), "--auto", flag)
	return err
}

// runGHFor runs one gh command against ref's host and returns stdout.
func runGHFor(ctx context.Context, ref RepoRef, callSite string, args ...string) ([]byte, error) {
	if err := CheckGHAuthForHost(ctx, ref.Host()); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if ref.Host() != "" && args[0] == "api" {
		args = append(args, "--hostname", domain.NormalizeHost(ref.Host()))
	}
	cmd := safeexec.CommandContext(ctx, "gh", args...)
	setGHHostEnv(cmd, ref.Host())
	out, err := runGHCLICommand(ctx, callSite, cmd.Output)
	if err != nil {
		return nil, fmt.Errorf("gh %s for %s: %w%s", callSite, ref, err, ghStderr(err))
	}
	return out, nil
}

func ghStderr(err error) string {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return ": " + strings.TrimSpace(string(exitErr.Stderr))
	}
	return ""
}
