package gitwt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/repopath"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// ProvisionInput is what a session's first-time worktree setup reads. It is a value copy:
// Provision holds no lock and touches no session state.
type ProvisionInput struct {
	SessionType      domain.SessionType
	Title            string
	Path             string
	Branch           string
	ExistingWorktree string
	CreateIfMissing  bool
	// Remote is true when the session runs on a remote execution target, whose paths must not
	// be resolved against this process's own disk.
	Remote   bool
	Runner   tmux.CommandRunner
	Backend  backend.Backend
	Location func(path string) backend.RepoLocation
}

// ProvisionResult is what the owner applies under its own lock. Worktree is nil for a
// session without one. Branch always replaces the session's branch. CreationWarning is
// empty unless the new worktree's base diverged from the checked-out HEAD, and it replaces the
// session's warning only when SetsCreationWarning is true: a remote attach and the other types
// never evaluate divergence, and CreateSession may already have recorded a warning for them.
type ProvisionResult struct {
	Worktree            *git.GitWorktree
	Branch              string
	CreationWarning     string
	SetsCreationWarning bool
}

// Provision creates or attaches the git worktree for a session's first start according to
// in.SessionType. A remote target only supports existing_worktree, directory and new_project:
// CreateSession has already resolved the remote path, so local discovery must not run.
func Provision(in ProvisionInput) (ProvisionResult, error) {
	if in.Remote && in.SessionType != domain.SessionTypeExistingWorktree &&
		in.SessionType != domain.SessionTypeDirectory && in.SessionType != domain.SessionTypeNewProject {
		return ProvisionResult{}, fmt.Errorf("remote execution target only supports session_type=existing_worktree, session_type=directory, "+
			"or session_type=new_project (worktree/path must be pre-resolved by CreateSession's mode-specific block); got %v", in.SessionType)
	}

	switch in.SessionType {
	case domain.SessionTypeNewWorktree:
		return provisionNewWorktree(in)
	case domain.SessionTypeExistingWorktree:
		return provisionExistingWorktree(in)
	case domain.SessionTypeNewProject:
		return provisionNewProject(in)
	case domain.SessionTypeDirectory:
		return provisionDirectory(in)
	default:
		return ProvisionResult{}, fmt.Errorf("setupFirstTimeWorktree: unrecognized session type %q for session %q", in.SessionType, in.Title)
	}
}

// provisionNewWorktree's contract is strict: in.Path must already be a repo, never bootstrapped
// (see findGitRepoRoot in session/git for why). A new project that wants an isolated worktree
// goes through SessionTypeNewProject with a branch set instead.
func provisionNewWorktree(in ProvisionInput) (ProvisionResult, error) {
	log.Info("creating git worktree for instance", "session", in.Title, "path", in.Path)
	wt, branch, warning, err := newWorktreeFromResolvedBase(in)
	if err != nil {
		return ProvisionResult{}, fmt.Errorf("failed to create git worktree: %w", err)
	}
	log.Info("git worktree created", "session", in.Title, "branch", branch)
	return ProvisionResult{Worktree: wt, Branch: branch, CreationWarning: warning, SetsCreationWarning: true}, nil
}

func provisionExistingWorktree(in ProvisionInput) (ProvisionResult, error) {
	if in.ExistingWorktree == "" {
		return ProvisionResult{}, fmt.Errorf("existing worktree path required for SessionTypeExistingWorktree")
	}
	if in.Remote {
		return attachRemoteWorktree(in), nil
	}
	log.Info("connecting to existing worktree", "session", in.Title, "path", in.ExistingWorktree)
	wt, err := git.NewGitWorktreeFromExisting(in.ExistingWorktree, in.Title, git.WithCommandRunner(in.Runner))
	if err != nil {
		return ProvisionResult{}, fmt.Errorf("failed to connect to existing worktree: %w", err)
	}
	log.Info("connected to existing worktree", "session", in.Title, "branch", wt.GetBranchName())
	return ProvisionResult{Worktree: wt, Branch: wt.GetBranchName()}, nil
}

// attachRemoteWorktree attaches to a worktree CreateSession already created on the remote host.
// It uses the field-setting constructor, not NewGitWorktreeFromExisting, whose discovery reads
// this process's own disk. The base commit and the branch are resolved with remote git calls,
// best-effort: the ent schema's base_commit_sha and branch_name are NotEmpty, so a blank value
// would fail the first save. A detached HEAD keeps "unknown" without a warning.
func attachRemoteWorktree(in ProvisionInput) ProvisionResult {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	baseCommitSHA := "unknown"
	loc := in.Location(in.ExistingWorktree)
	if sha, err := in.Backend.ResolveRef(ctx, loc, "HEAD"); err == nil {
		if sha != "" {
			baseCommitSHA = string(sha)
		}
	} else {
		log.Warn("failed to resolve remote worktree base commit SHA", "session", in.Title, "path", in.ExistingWorktree, "err", err)
	}
	branch := in.Branch
	if branch == "" {
		branch = "unknown"
		if br, err := in.Backend.CurrentBranch(ctx, loc); err == nil {
			if br != "" {
				branch = string(br)
			}
		} else if !errors.Is(err, backend.ErrDetachedHead) {
			log.Warn("failed to resolve remote worktree branch name", "session", in.Title, "path", in.ExistingWorktree, "err", err)
		}
	}
	wt := git.NewGitWorktreeFromStorage(in.Path, in.ExistingWorktree, in.Title, branch, baseCommitSHA, git.WithCommandRunner(in.Runner))
	log.Info("attached to remote git worktree", "session", in.Title, "path", in.ExistingWorktree, "branch", branch)
	return ProvisionResult{Worktree: wt, Branch: branch}
}

// provisionNewProject bootstraps the repo (local targets only: a remote project directory was
// already initialized by CreateSession). With a branch set it also creates a worktree on the
// fresh repo; without one the session is a plain directory. A remote target ignores the branch.
func provisionNewProject(in ProvisionInput) (ProvisionResult, error) {
	log.Info("new project session, initializing git repo", "session", in.Title, "path", in.Path)
	if !in.Remote {
		if err := git.InitializeProjectDirectory(in.Path); err != nil {
			return ProvisionResult{}, fmt.Errorf("new_project initialization failed: %w", err)
		}
	}
	if in.Branch != "" && !in.Remote {
		wt, branch, err := git.NewGitWorktreeWithBranch(in.Path, in.Title, in.Branch, git.WithCommandRunner(in.Runner))
		if err != nil {
			return ProvisionResult{}, fmt.Errorf("new_project worktree creation failed: %w", err)
		}
		log.Info("new project initialized with worktree", "path", in.Path, "branch", branch)
		return ProvisionResult{Worktree: wt, Branch: branch}, nil
	}
	log.Info("new project initialized", "path", in.Path)
	return ProvisionResult{}, nil
}

// provisionDirectory never creates a worktree. create_if_missing runs only for a local target:
// a remote path names a directory on another host that EnsureDirectorySessionPath cannot resolve.
func provisionDirectory(in ProvisionInput) (ProvisionResult, error) {
	log.Info("directory session, no git worktree", "session", in.Title, "path", in.Path)
	if in.CreateIfMissing && !in.Remote {
		if err := EnsureDirectorySessionPath(in.Path); err != nil {
			return ProvisionResult{}, fmt.Errorf("failed to create directory for session: %w", err)
		}
	}
	return ProvisionResult{}, nil
}

// newWorktreeFromResolvedBase constructs the worktree for a new_worktree session, branching
// from the repo's resolved default branch instead of the ambient checked-out HEAD, and returns
// a divergence warning when they differ.
func newWorktreeFromResolvedBase(in ProvisionInput) (*git.GitWorktree, string, string, error) {
	branchName := git.ResolveBranchName(in.Branch, in.Title)

	resolvedRepo, err := repopath.ResolveMainRepoRoot(in.Path)
	if err != nil {
		resolvedRepo = in.Path
	}

	defaultBranch, baseSHA, resolveErr := git.ResolveWorktreeBaseCommit(resolvedRepo)
	if resolveErr != nil {
		return nil, "", "", fmt.Errorf("resolve default branch: %w", resolveErr)
	}
	if baseSHA == "" {
		// Unborn repo: no commits anywhere, so ambient HEAD cannot be an unrelated branch.
		wt, branch, err := git.NewGitWorktreeWithBranch(in.Path, in.Title, branchName, git.WithCommandRunner(in.Runner))
		return wt, branch, "", err
	}
	warning := ""
	if diverged, ambientBranch := git.AmbientHEADDivergesFromBase(resolvedRepo, baseSHA); diverged {
		warning = git.FormatAmbientDivergenceWarning(resolvedRepo, defaultBranch, ambientBranch)
		log.Warn("new_worktree: ambient HEAD diverges from resolved default branch", "repoPath", resolvedRepo, "defaultBranch", defaultBranch, "ambientBranch", ambientBranch)
	}
	wt, branch, err := git.NewGitWorktreeFromCommitSHA(in.Path, in.Title, branchName, baseSHA, git.WithCommandRunner(in.Runner))
	return wt, branch, warning, err
}

// EnsureDirectorySessionPath creates and git-inits path if it does not already exist, the
// directory-creation step a directory session takes when CreateIfMissing is set. Callers that
// write files into the path before the session starts call it first so the spawn finds the
// directory already git-initialized.
func EnsureDirectorySessionPath(path string) error {
	_, err := os.Stat(path)
	switch {
	case os.IsNotExist(err):
		return git.InitializeProjectDirectory(path)
	case err != nil:
		return fmt.Errorf("failed to stat session path %q: %w", path, err)
	default:
		return nil
	}
}
