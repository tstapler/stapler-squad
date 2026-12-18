package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"

	gogit "github.com/go-git/go-git/v5"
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
	// Negotiated is true when the pack came from the upload-pack exchange rather than BuildMovePack.
	Negotiated bool
	// FallbackReason is why a negotiated build fell back to BuildMovePack; empty otherwise.
	FallbackReason string
}

// ListMoveHaves returns up to max commits at the tips of the branches and remote-tracking
// refs of the repository, newest first. It is what the target advertises as "already here".
// A shallow repository advertises none: a tip there holds no ancestry, so a pack thinned against
// it would omit objects the repository lacks (e.g. the older fork point of a merged branch).
func ListMoveHaves(ctx context.Context, repoDir string, max int) ([]backend.CommitSHA, error) {
	repo, err := OpenRepo(repoDir)
	if err != nil {
		return nil, fmt.Errorf("git: open repo for haves: %w", err)
	}
	if repoIsShallow(repo) {
		return nil, nil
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

// MovePackLimits bounds an incoming pack before and while it is stored. Zero fields take the
// defaults. Delta expansion is not bounded: the declared size of a delta is its output size, not
// the size of the object it rebuilds.
type MovePackLimits struct {
	MaxBytes         int64
	MaxObjects       uint32
	MaxObjectBytes   int64
	MaxInflatedBytes int64
}

// Default move-pack limits other than the byte cap, which the caller owns.
const (
	DefaultMaxPackObjects       uint32 = 2_000_000
	DefaultMaxPackObjectBytes   int64  = 256 << 20
	DefaultMaxPackInflatedBytes int64  = 2 << 30
)

func (l MovePackLimits) withDefaults() MovePackLimits {
	if l.MaxObjects == 0 {
		l.MaxObjects = DefaultMaxPackObjects
	}
	if l.MaxObjectBytes == 0 {
		l.MaxObjectBytes = DefaultMaxPackObjectBytes
	}
	if l.MaxInflatedBytes == 0 {
		l.MaxInflatedBytes = DefaultMaxPackInflatedBytes
	}
	return l
}

// scanMovePack reads only the headers of the pack in r, rejecting it when the object count or
// the declared inflated sizes pass the limits, then rewinds r. A tiny compressed pack that
// declares gigabytes is refused before any of it is stored.
func scanMovePack(ctx context.Context, r io.ReadSeeker, l MovePackLimits) error {
	lr := &io.LimitedReader{R: r, N: l.MaxBytes + 1}
	sc := packfile.NewScanner(&ctxReader{ctx: ctx, r: lr})
	tooBig := func(err error) error {
		if lr.N <= 0 {
			return fmt.Errorf("%w: cap %d bytes", ErrPackTooLarge, l.MaxBytes)
		}
		return err
	}
	_, n, err := sc.Header()
	if err != nil {
		return tooBig(fmt.Errorf("git: read pack header: %w", err))
	}
	if n > l.MaxObjects {
		return fmt.Errorf("%w: %d objects, cap %d", ErrPackTooLarge, n, l.MaxObjects)
	}
	var total int64
	for i := uint32(0); i < n; i++ {
		h, err := sc.NextObjectHeader()
		if err != nil {
			return tooBig(fmt.Errorf("git: scan pack: %w", err))
		}
		if h.Length > l.MaxObjectBytes {
			return fmt.Errorf("%w: object declares %d bytes, cap %d", ErrPackTooLarge, h.Length, l.MaxObjectBytes)
		}
		total += h.Length
		if total > l.MaxInflatedBytes {
			return fmt.Errorf("%w: pack inflates past %d bytes", ErrPackTooLarge, l.MaxInflatedBytes)
		}
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("git: rewind pack: %w", err)
	}
	return nil
}

type packDeleter interface {
	ObjectPacks() ([]plumbing.Hash, error)
	DeleteOldObjectPackAndIndex(plumbing.Hash, time.Time) error
}

// ApplyMovePack stores the packfile in r into the repository's object database and checks the
// tip commit is present and every object reachable from it is present down to the haves. It moves
// no ref. At most limits.MaxBytes are read and the declared sizes are bounded first. The pack's own
// checksum and every object hash are verified by the parser.
//
// The returned discard removes the pack and index files this call added; call it when a later
// step fails so a refused move leaves no orphaned pack. It is a no-op after an error.
func ApplyMovePack(ctx context.Context, repoDir string, r io.ReadSeeker, limits MovePackLimits, tip backend.CommitSHA, haves []backend.CommitSHA) (discard func(), err error) {
	noop := func() {}
	limits = limits.withDefaults()
	repo, err := OpenRepo(repoDir)
	if err != nil {
		return noop, fmt.Errorf("git: open repo for pack: %w", err)
	}
	if err := scanMovePack(ctx, r, limits); err != nil {
		return noop, err
	}
	var before map[plumbing.Hash]bool
	pd, canDiscard := repo.Storer.(packDeleter)
	if canDiscard {
		before = map[plumbing.Hash]bool{}
		packs, perr := pd.ObjectPacks()
		if perr != nil {
			return noop, fmt.Errorf("git: list packs: %w", perr)
		}
		for _, h := range packs {
			before[h] = true
		}
	}
	discardNew := func() {
		if !canDiscard {
			return
		}
		after, perr := pd.ObjectPacks()
		if perr != nil {
			return
		}
		cutoff := time.Now().Add(time.Minute)
		for _, h := range after {
			if !before[h] {
				_ = pd.DeleteOldObjectPackAndIndex(h, cutoff)
			}
		}
	}
	lr := &io.LimitedReader{R: r, N: limits.MaxBytes + 1}
	if err := packfile.UpdateObjectStorage(repo.Storer, &ctxReader{ctx: ctx, r: lr}); err != nil {
		discardNew()
		if lr.N <= 0 {
			return noop, fmt.Errorf("%w: cap %d bytes", ErrPackTooLarge, limits.MaxBytes)
		}
		return noop, fmt.Errorf("git: store pack: %w", err)
	}
	if lr.N <= 0 {
		discardNew()
		return noop, fmt.Errorf("%w: cap %d bytes", ErrPackTooLarge, limits.MaxBytes)
	}
	if err := verifyPackConnected(repo, tip, haves); err != nil {
		discardNew()
		return noop, err
	}
	return discardNew, nil
}

// verifyPackConnected checks the tip commit exists and that every object reachable from it, down
// to the haves this repository has, is stored. revlist alone loads trees and commits but not blobs.
func verifyPackConnected(repo *gogit.Repository, tip backend.CommitSHA, haves []backend.CommitSHA) error {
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
	hashes, err := revlist.Objects(repo.Storer, []plumbing.Hash{tipHash}, ignore)
	if err != nil {
		return notConnected(repo, err)
	}
	for _, h := range hashes {
		if err := repo.Storer.HasEncodedObject(h); err != nil {
			return notConnected(repo, fmt.Errorf("object %s: %w", h, err))
		}
	}
	return nil
}

func notConnected(repo *gogit.Repository, cause error) error {
	if repoIsShallow(repo) {
		return fmt.Errorf("%w: %v (this repository is a shallow clone, which lacks the history the pack was thinned against)", ErrPackNotConnected, cause)
	}
	return fmt.Errorf("%w: %v", ErrPackNotConnected, cause)
}

// MoveCloneUsable reports whether dir is a repository a move can land code in and thin a pack
// against: it opens and is not a shallow clone.
func MoveCloneUsable(dir string) bool {
	repo, err := OpenRepo(dir)
	return err == nil && !repoIsShallow(repo)
}

// MainRepoRoot returns the main repository root of the repository or linked worktree at dir.
func MainRepoRoot(dir string) (string, error) { return findMainRepoPathForWorktree(dir) }

func repoIsShallow(repo *gogit.Repository) bool {
	shallow, err := repo.Storer.Shallow()
	return err == nil && len(shallow) > 0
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
