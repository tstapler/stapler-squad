package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/revlist"

	"github.com/tstapler/stapler-squad/session/git/backend"
)

// Errors for the peer-carried move pack.
var (
	ErrPackTooLarge     = errors.New("git: move pack over the size cap")
	ErrPackTipMissing   = errors.New("git: move pack does not contain the tip commit")
	ErrPackNotConnected = errors.New("git: move pack leaves the tip's history incomplete")
	// ErrMoveBranchDiverged means the local branch is neither at the tip nor an ancestor of it.
	ErrMoveBranchDiverged = errors.New("git: local branch is not an ancestor of the incoming tip")
)

// movePackWindow is the delta search window. A small window keeps packing fast; the pack
// is a one-shot carrier, not long-term storage.
const movePackWindow = 10

// MovePackResult describes a built pack.
type MovePackResult struct {
	Objects int
	Bytes   int64
	// Haves is how many advertised tips the source also has, i.e. the delta bases it used.
	// Zero means the pack carries the tip's full history.
	Haves int
}

// ListMoveHaves returns up to max commits at the tips of the branches and remote-tracking
// refs of the repository, newest first. It is what the target advertises as "already here".
func ListMoveHaves(ctx context.Context, repoDir string, max int) ([]backend.CommitSHA, error) {
	repo, err := OpenRepo(repoDir)
	if err != nil {
		return nil, fmt.Errorf("git: open repo for haves: %w", err)
	}
	refs, err := repo.References()
	if err != nil {
		return nil, fmt.Errorf("git: list refs for haves: %w", err)
	}
	defer refs.Close()
	type tip struct {
		sha  plumbing.Hash
		when int64
	}
	seen := map[plumbing.Hash]bool{}
	var tips []tip
	err = refs.ForEach(func(r *plumbing.Reference) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := r.Name()
		if r.Type() != plumbing.HashReference || (!n.IsBranch() && !n.IsRemote()) || seen[r.Hash()] {
			return nil
		}
		c, cerr := repo.CommitObject(r.Hash())
		if cerr != nil {
			return nil // a tag-like or missing object is not a usable base
		}
		seen[r.Hash()] = true
		tips = append(tips, tip{sha: r.Hash(), when: c.Committer.When.Unix()})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("git: walk refs for haves: %w", err)
	}
	sort.Slice(tips, func(i, j int) bool {
		if tips[i].when != tips[j].when {
			return tips[i].when > tips[j].when
		}
		return tips[i].sha.String() < tips[j].sha.String()
	})
	if max > 0 && len(tips) > max {
		tips = tips[:max]
	}
	out := make([]backend.CommitSHA, len(tips))
	for i, t := range tips {
		out[i] = backend.CommitSHA(t.sha.String())
	}
	return out, nil
}

// BuildMovePack writes a packfile of every object reachable from tip and not reachable from
// the haves this repository also has. Haves the repository lacks are ignored, so an empty or
// unrelated list yields the full history. The pack is cut off with ErrPackTooLarge past maxBytes.
func BuildMovePack(ctx context.Context, repoDir string, tip backend.CommitSHA, haves []backend.CommitSHA, w io.Writer, maxBytes int64) (MovePackResult, error) {
	repo, err := OpenRepo(repoDir)
	if err != nil {
		return MovePackResult{}, fmt.Errorf("git: open repo for pack: %w", err)
	}
	tipHash := plumbing.NewHash(string(tip))
	if _, err := repo.CommitObject(tipHash); err != nil {
		return MovePackResult{}, fmt.Errorf("git: tip %s is not a commit here: %w", tip, err)
	}
	var ignore []plumbing.Hash
	for _, h := range haves {
		hash := plumbing.NewHash(string(h))
		if _, err := repo.CommitObject(hash); err == nil {
			ignore = append(ignore, hash)
		}
	}
	if err := ctx.Err(); err != nil {
		return MovePackResult{}, err
	}
	hashes, err := revlist.Objects(repo.Storer, []plumbing.Hash{tipHash}, ignore)
	if err != nil {
		return MovePackResult{}, fmt.Errorf("git: list objects to pack: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return MovePackResult{}, err
	}
	cw := &cappedWriter{w: w, max: maxBytes}
	if _, err := packfile.NewEncoder(cw, repo.Storer, false).Encode(hashes, movePackWindow); err != nil {
		if errors.Is(err, ErrPackTooLarge) {
			return MovePackResult{}, err
		}
		return MovePackResult{}, fmt.Errorf("git: encode pack: %w", err)
	}
	return MovePackResult{Objects: len(hashes), Bytes: cw.n, Haves: len(ignore)}, nil
}

type cappedWriter struct {
	w   io.Writer
	max int64
	n   int64
}

func (c *cappedWriter) Write(p []byte) (int, error) {
	if c.max > 0 && c.n+int64(len(p)) > c.max {
		return 0, fmt.Errorf("%w: cap %d bytes", ErrPackTooLarge, c.max)
	}
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// ApplyMovePack stores the packfile in r into the repository's object database and checks the
// tip commit is present and its history is complete down to the haves. It moves no ref. At most
// maxBytes are read. The pack's own checksum and every object hash are verified by the parser.
func ApplyMovePack(ctx context.Context, repoDir string, r io.Reader, maxBytes int64, tip backend.CommitSHA, haves []backend.CommitSHA) error {
	repo, err := OpenRepo(repoDir)
	if err != nil {
		return fmt.Errorf("git: open repo for pack: %w", err)
	}
	lr := &io.LimitedReader{R: r, N: maxBytes + 1}
	if err := packfile.UpdateObjectStorage(repo.Storer, &ctxReader{ctx: ctx, r: lr}); err != nil {
		if lr.N <= 0 {
			return fmt.Errorf("%w: cap %d bytes", ErrPackTooLarge, maxBytes)
		}
		return fmt.Errorf("git: store pack: %w", err)
	}
	if lr.N <= 0 {
		return fmt.Errorf("%w: cap %d bytes", ErrPackTooLarge, maxBytes)
	}
	tipHash := plumbing.NewHash(string(tip))
	if _, err := repo.CommitObject(tipHash); err != nil {
		return fmt.Errorf("%w: %s", ErrPackTipMissing, tip)
	}
	var ignore []plumbing.Hash
	for _, h := range haves {
		hash := plumbing.NewHash(string(h))
		if _, err := repo.CommitObject(hash); err == nil {
			ignore = append(ignore, hash)
		}
	}
	if _, err := revlist.Objects(repo.Storer, []plumbing.Hash{tipHash}, ignore); err != nil {
		return fmt.Errorf("%w: %v", ErrPackNotConnected, err)
	}
	return nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// SetMoveBranch points refs/heads/<branch> at tip without ever rewinding it: an absent branch
// is created, one already at tip is left alone, one that is a strict ancestor is fast-forwarded,
// and anything else is ErrMoveBranchDiverged. The compare-and-set makes a concurrent writer lose
// instead of being overwritten.
func SetMoveBranch(repoDir, branch string, tip backend.CommitSHA) error {
	repo, err := OpenRepo(repoDir)
	if err != nil {
		return fmt.Errorf("git: open repo to set branch: %w", err)
	}
	tipHash := plumbing.NewHash(string(tip))
	tipCommit, err := repo.CommitObject(tipHash)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrPackTipMissing, tip)
	}
	name := plumbing.NewBranchReferenceName(branch)
	cur, err := repo.Storer.Reference(name)
	switch {
	case errors.Is(err, plumbing.ErrReferenceNotFound):
		return repo.Storer.CheckAndSetReference(plumbing.NewHashReference(name, tipHash), nil)
	case err != nil:
		return fmt.Errorf("git: read branch: %w", err)
	}
	if cur.Hash() == tipHash {
		return nil
	}
	local, err := repo.CommitObject(cur.Hash())
	if err != nil {
		return fmt.Errorf("%w: local tip %s unreadable", ErrMoveBranchDiverged, cur.Hash())
	}
	if ok, err := isAncestor(local, tipCommit); err != nil || !ok {
		return fmt.Errorf("%w: local %s, incoming %s", ErrMoveBranchDiverged, cur.Hash(), tip)
	}
	return repo.Storer.CheckAndSetReference(plumbing.NewHashReference(name, tipHash), cur)
}

func isAncestor(anc, of *object.Commit) (bool, error) { return anc.IsAncestor(of) }
