package movegit

import (
	"context"
	"fmt"
	"strings"

	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

// CheckResult is a preflight outcome.
type CheckResult string

// Results.
const (
	ResultPass CheckResult = "pass"
	ResultWarn CheckResult = "warn"
	ResultFail CheckResult = "fail"
)

// Preflight check names (closed; UI and CLI key their copy on them).
const (
	CheckDefaultBranch   = "refuse_default_branch"
	CheckSecretInCommit  = "secret_in_commit_set"
	CheckIgnoredFiles    = "ignored_files"
	CheckSubmodule       = "submodule_unpushed"
	CheckCreateMoveRef   = "cannot_create_move_ref"
	maxListedNames       = 20
	moveRefFixHint       = "Allow this host to create refs under refs/ssq/moves/ on origin, then Re-run"
	secretFixHint        = "Remove or ignore the listed files, or allow secrets in the commit for this move"
	defaultBranchFixHint = "Move a session that works on its own branch, not the default branch"
)

// Check is one preflight line.
type Check struct {
	Name     string
	Result   CheckResult
	Blocking bool
	FixHint  string
	Names    []string // file names only, capped; never contents
}

// PreflightReport is the ordered list of checks.
type PreflightReport struct {
	Checks []Check
	// AllowSecretsOverride is true when the per-move override downgraded the secret check.
	AllowSecretsOverride bool
}

// Blocked reports whether any check is a blocking failure.
func (r PreflightReport) Blocked() bool {
	for _, c := range r.Checks {
		if c.Blocking && c.Result == ResultFail {
			return true
		}
	}
	return false
}

// Find returns the named check.
func (r PreflightReport) Find(name string) (Check, bool) {
	for _, c := range r.Checks {
		if c.Name == name {
			return c, true
		}
	}
	return Check{}, false
}

// PreflightInput identifies what to check.
type PreflightInput struct {
	Dir     string
	Branch  string
	ProbeID string // unique per call; names the throwaway probe ref
	// AllowSecrets is the explicit per-move override.
	AllowSecrets bool
}

var defaultBranches = map[string]bool{"main": true, "master": true}

// Preflight runs every git check without changing the working tree and without
// leaving a probe ref behind. It never stops at the first failure.
func (g *Git) Preflight(ctx context.Context, in PreflightInput) (PreflightReport, error) {
	var rep PreflightReport
	rep.Checks = append(rep.Checks, g.checkDefaultBranch(in.Branch))

	secret, err := g.checkSecrets(ctx, in)
	if err != nil {
		return rep, err
	}
	rep.Checks = append(rep.Checks, secret)
	rep.AllowSecretsOverride = in.AllowSecrets && secret.Result == ResultWarn

	if g.Ignored != nil {
		names, err := g.Ignored(ctx, in.Dir)
		if err != nil {
			return rep, fmt.Errorf("movegit: list ignored files: %w", err)
		}
		if len(names) > 0 {
			rep.Checks = append(rep.Checks, Check{Name: CheckIgnoredFiles, Result: ResultWarn, Names: capNames(names),
				FixHint: "Ignored files are not carried; copy them by hand if needed"})
		}
	}
	if g.Submodules != nil {
		present, unpushed, err := g.Submodules(ctx, in.Dir)
		if err != nil {
			return rep, fmt.Errorf("movegit: probe submodules: %w", err)
		}
		if present && unpushed {
			rep.Checks = append(rep.Checks, Check{Name: CheckSubmodule, Result: ResultFail, Blocking: true,
				FixHint: "Push the submodule commits first, then Re-run"})
		}
	}
	rep.Checks = append(rep.Checks, g.checkCreateMoveRef(ctx, in))
	return rep, nil
}

func (g *Git) checkDefaultBranch(branch string) Check {
	if defaultBranches[branch] {
		return Check{Name: CheckDefaultBranch, Result: ResultFail, Blocking: true, FixHint: defaultBranchFixHint}
	}
	return Check{Name: CheckDefaultBranch, Result: ResultPass}
}

func (g *Git) checkSecrets(ctx context.Context, in PreflightInput) (Check, error) {
	flagged, err := g.scanCommitSet(ctx, in.Dir)
	if err != nil {
		return Check{}, err
	}
	switch {
	case len(flagged) == 0:
		return Check{Name: CheckSecretInCommit, Result: ResultPass}, nil
	case in.AllowSecrets:
		return Check{Name: CheckSecretInCommit, Result: ResultWarn, Names: capNames(flagged)}, nil
	}
	return Check{Name: CheckSecretInCommit, Result: ResultFail, Blocking: true, Names: capNames(flagged), FixHint: secretFixHint}, nil
}

// checkCreateMoveRef proves the remote accepts a ref in the move namespace by
// creating a probe ref, seeing it in ls-remote, and deleting it again.
func (g *Git) checkCreateMoveRef(ctx context.Context, in PreflightInput) Check {
	fail := Check{Name: CheckCreateMoveRef, Result: ResultFail, Blocking: true, FixHint: moveRefFixHint}
	parent := ctx
	ctx, cancel := g.remoteCtx(parent)
	defer cancel()
	loc := localLoc(in.Dir)
	tip, err := g.Backend.ResolveRef(ctx, loc, "HEAD")
	if err != nil {
		return fail
	}
	probe := backend.RefName(git.MoveRefPrefix + "preflight-" + in.ProbeID)
	// Registered before the push: a push killed by the timeout may already have landed. The
	// cleanup gets a fresh budget because the probe's own may be spent.
	cleanupBudget := max(g.remoteTimeout(), probeCleanupFloor)
	defer func() {
		cleanCtx, cleanCancel := context.WithTimeout(parent, cleanupBudget)
		defer cleanCancel()
		_ = git.DeleteRemoteRef(cleanCtx, g.Backend, loc, g.remote(), probe)
	}()
	if err := git.PushRef(ctx, g.Backend, loc, g.remote(), probe, tip); err != nil {
		// A remote that just failed to answer would stall the cleanup a second full budget.
		cleanupBudget = min(g.remoteTimeout(), failedProbeCleanupBudget)
		return fail
	}
	refs, err := git.ListRemoteRef(ctx, g.Backend, loc, g.remote(), probe)
	if err != nil || len(refs) != 1 || refs[0].SHA != tip {
		return fail
	}
	return Check{Name: CheckCreateMoveRef, Result: ResultPass}
}

func capNames(names []string) []string {
	if len(names) > maxListedNames {
		names = names[:maxListedNames]
	}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strings.TrimSpace(n)
	}
	return out
}
