package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// Environment for the rsync transport. Both are operator-controlled local settings, never read
// from a peer.
const (
	moveRsyncTargetEnv = "STAPLER_SQUAD_MOVE_RSYNC_TARGET" // on the target: how the source reaches this host over ssh, e.g. "devws"
	moveRsyncRshEnv    = "STAPLER_SQUAD_MOVE_RSYNC_RSH"    // on the source: the remote shell for rsync -e, e.g. "ssh -p 2222"
)

const (
	rsyncPackName = "git.pack"
	// rsyncIOTimeout makes rsync give up on a stalled connection instead of hanging the move.
	rsyncIOTimeout = 60 * time.Second
	// defaultRsyncBudget bounds the whole copy; STAPLER_SQUAD_MOVE_REMOTE_TIMEOUT raises it.
	defaultRsyncBudget = 10 * time.Minute
	maxRsyncDestLen    = 4096
)

// rsyncDestPattern admits host:path forms and nothing a shell or rsync option parser could read
// as anything else. A leading "-" is rejected separately.
var rsyncDestPattern = regexp.MustCompile(`^[A-Za-z0-9._@:/\[\]%+,=~-]+/$`)

// ErrRsyncMissing means no rsync binary is on PATH.
var ErrRsyncMissing = errors.New("rsync is not installed")

// rsyncTransport copies the same git pack the peer-bundle transport builds with rsync, into an
// inbox directory the target computed. It is optional: each side checks for the binary and the
// target for its reachability setting, and a missing prerequisite is reported, never assumed.
type rsyncTransport struct {
	packSides
	TargetSpec string // target side
	Rsh        string // source side
	Budget     time.Duration
	// MaxBytes caps the pack that may be landed from the inbox; zero means movegit.DefaultMaxPackBytes.
	MaxBytes int64
	LookPath func(string) (string, error)
	// Run executes rsync; nil runs it through safeexec.CommandContextPG.
	Run func(ctx context.Context, bin string, args []string) error
}

func (rsyncTransport) Name() string { return sessionmove.TransportRsync }

func (t rsyncTransport) lookPath() (string, error) {
	look := t.LookPath
	if look == nil {
		look = exec.LookPath
	}
	bin, err := look("rsync")
	if err != nil {
		return "", ErrRsyncMissing
	}
	return bin, nil
}

func (t rsyncTransport) Offer(ctx context.Context, in sessionmove.OfferInput) sessionmove.TransportOffer {
	if _, err := t.lookPath(); err != nil {
		return sessionmove.TransportOffer{Reason: "rsync is not installed on the target"}
	}
	if t.TargetSpec == "" {
		return sessionmove.TransportOffer{Reason: moveRsyncTargetEnv + " is not set on the target (it names how the source reaches this host over ssh)"}
	}
	offer := sessionmove.TransportOffer{Available: true, Haves: t.advertiseHaves(ctx, in.Request)}
	if in.InboxDir == "" {
		return offer // a dry run creates nothing
	}
	if err := os.MkdirAll(in.InboxDir, 0o700); err != nil {
		return sessionmove.TransportOffer{Reason: "cannot create the inbox directory: " + err.Error()}
	}
	spec := strings.TrimSuffix(t.TargetSpec, ":")
	offer.Dest = spec + ":" + filepath.ToSlash(in.InboxDir) + "/"
	return offer
}

func (t rsyncTransport) Usable(_ context.Context, offer sessionmove.TransportOffer) error {
	if _, err := t.lookPath(); err != nil {
		return errors.New("rsync is not installed on the source")
	}
	if offer.Dest != "" {
		return validateRsyncDest(offer.Dest)
	}
	return nil
}

// validateRsyncDest admits only the ssh form "[user@]host:/absolute/dir/". The rsync daemon
// forms ("rsync://", "host::module") and a local path are refused: the daemon would be a
// different trust boundary than the ssh login the operator configured.
func validateRsyncDest(dest string) error {
	bad := errors.New("the target's rsync destination is malformed")
	if len(dest) > maxRsyncDestLen || strings.HasPrefix(dest, "-") || !rsyncDestPattern.MatchString(dest) {
		return bad
	}
	rest := dest
	if at := strings.Index(dest, "@"); at >= 0 {
		if strings.ContainsAny(dest[:at], ":/[") {
			return bad
		}
		rest = dest[at+1:]
	}
	var host, path string
	if strings.HasPrefix(rest, "[") {
		end := strings.Index(rest, "]:")
		if end < 0 {
			return bad
		}
		host, path = rest[:end+1], rest[end+2:]
	} else {
		i := strings.Index(rest, ":")
		if i < 0 {
			return bad
		}
		host, path = rest[:i], rest[i+1:]
	}
	if host == "" || strings.Contains(host, "/") || strings.HasPrefix(host, "-") ||
		!strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return bad
	}
	return nil
}

func (t rsyncTransport) Stage(ctx context.Context, in sessionmove.StageInput) (sessionmove.StageResult, error) {
	bin, err := t.lookPath()
	if err != nil {
		return sessionmove.StageResult{}, err
	}
	if err := validateRsyncDest(in.Offer.Dest); err != nil {
		return sessionmove.StageResult{}, err
	}
	if err := t.writePack(ctx, in); err != nil {
		return sessionmove.StageResult{}, err
	}
	budget := t.Budget
	if budget <= 0 {
		budget = defaultRsyncBudget
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if err := t.run(ctx, bin, t.args(in)); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return sessionmove.StageResult{}, fmt.Errorf("rsync exceeded %s: %w", budget, err)
		}
		return sessionmove.StageResult{}, fmt.Errorf("rsync: %w", err)
	}
	return sessionmove.StageResult{}, nil
}

// args resumes an interrupted copy: --partial keeps the half-sent file, and the next run uses it
// as the delta basis (this works on rsync 2.6.9-compatible clients, which lack --append-verify).
// "--" ends option parsing before the operands, so no operand is read as a flag.
func (t rsyncTransport) args(in sessionmove.StageInput) []string {
	args := []string{"--partial", "--timeout=" + fmt.Sprint(int(rsyncIOTimeout.Seconds()))}
	if t.Rsh != "" {
		args = append(args, "-e", t.Rsh)
	}
	return append(args, "--", in.PackOut, in.Offer.Dest+rsyncPackName)
}

func (t rsyncTransport) run(ctx context.Context, bin string, args []string) error {
	if t.Run != nil {
		return t.Run(ctx, bin, args)
	}
	out, err := safeexec.CommandContextPG(ctx, bin, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(tail(string(out), 400)))
	}
	return nil
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

func (rsyncTransport) Unstage(context.Context, movespec.MoveID) error { return nil }

// PackPath is the one fixed name inside the inbox the target created. The inbox may hold only a
// regular file there; movegit re-checks that when it opens the pack.
func (t rsyncTransport) PackPath(in sessionmove.LandInput) (string, error) {
	p := filepath.Join(in.InboxDir, rsyncPackName)
	st, err := os.Lstat(p)
	if err != nil {
		return "", fmt.Errorf("no pack arrived in the rsync inbox: %w", err)
	}
	if !st.Mode().IsRegular() {
		return "", errors.New("the rsync inbox entry is not a regular file")
	}
	max := t.MaxBytes
	if max <= 0 {
		max = movegit.DefaultMaxPackBytes
	}
	if st.Size() > max {
		return "", fmt.Errorf("the rsync inbox pack is %d bytes, over the %d byte cap", st.Size(), max)
	}
	return p, nil
}

var _ sessionmove.CodeTransport = rsyncTransport{}
