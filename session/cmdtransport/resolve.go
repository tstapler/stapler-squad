// Package cmdtransport starts operator-supplied wrapper processes safely:
// binary resolution, an allow-listed environment, process-group lifetime with
// a single reaper, a bounded stderr tail and a net.Conn over process stdio.
// It never imports sshtransport, sshremote, session or server.
package cmdtransport

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

// ErrBinaryNotFound is wrapped by Resolve when argv0 names no file on PATH, as opposed to a file
// that exists but fails vetting.
var ErrBinaryNotFound = errors.New("command binary not found")

// Resolver looks up and stats binaries; tests inject fakes so no real PATH is mutated.
// The optional fields default to "skip that check" when nil, so a fake needs only the first two.
type Resolver struct {
	LookPath func(file string) (string, error)
	Stat     func(name string) (fs.FileInfo, error)
	// EvalSymlinks resolves every symlink in a path; the resolved target is what gets vetted and exec'd.
	EvalSymlinks func(path string) (string, error)
	// Owner reports the uid owning info; ok is false where the platform has no uid.
	Owner func(info fs.FileInfo) (uid uint32, ok bool)
	// Uid is the uid allowed to own the binary and its directory besides root.
	Uid func() int
}

// DefaultResolver uses the real PATH and filesystem.
var DefaultResolver = Resolver{
	LookPath: exec.LookPath, Stat: os.Stat, EvalSymlinks: filepath.EvalSymlinks,
	Owner: unixOwner, Uid: os.Geteuid,
}

func unixOwner(info fs.FileInfo) (uint32, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return st.Uid, true
}

// ResolveBinary resolves argv0 to an absolute, symlink-free path using the real PATH and verifies
// the file is regular, executable, owned by the current user or root and not group/other
// writable, and that its directory is not group/other writable.
func ResolveBinary(argv0 string) (string, error) { return DefaultResolver.Resolve(argv0) }

// Resolve is ResolveBinary with injected lookup and stat. A relative result
// (including exec.ErrDot) is rejected: the wrapper must be an absolute path.
func (r Resolver) Resolve(argv0 string) (string, error) {
	if argv0 == "" {
		return "", errors.New("command binary is empty")
	}
	path := argv0
	if !filepath.IsAbs(argv0) {
		found, err := r.LookPath(argv0)
		if err != nil {
			if errors.Is(err, exec.ErrDot) {
				return "", fmt.Errorf("command binary %q resolves relative to the working directory; use an absolute path", argv0)
			}
			return "", fmt.Errorf("command binary %q not found: %w: %w", argv0, ErrBinaryNotFound, err)
		}
		path = found
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("command binary %q resolved to relative path %q; use an absolute path", argv0, path)
	}
	// A symlink can be repointed by whoever owns its directory, so vet the link's directory too,
	// then the real file and its directory.
	if err := r.vetDir(filepath.Dir(path)); err != nil {
		return "", err
	}
	if r.EvalSymlinks != nil {
		real, err := r.EvalSymlinks(path)
		if err != nil {
			return "", fmt.Errorf("command binary %q: %w", path, notFoundIfMissing(err))
		}
		path = real
	}
	info, err := r.Stat(path)
	if err != nil {
		return "", fmt.Errorf("command binary %q: %w", path, notFoundIfMissing(err))
	}
	mode := info.Mode()
	switch {
	case !mode.IsRegular():
		return "", fmt.Errorf("command binary %q is not a regular file", path)
	case mode.Perm()&0o111 == 0:
		return "", fmt.Errorf("command binary %q is not executable", path)
	case mode.Perm()&0o022 != 0:
		return "", fmt.Errorf("command binary %q is group- or other-writable", path)
	}
	if err := r.vetOwner(path, info); err != nil {
		return "", err
	}
	if err := r.vetDir(filepath.Dir(path)); err != nil {
		return "", err
	}
	return path, nil
}

// notFoundIfMissing marks a missing file as ErrBinaryNotFound so a wrapper that is not installed
// yet is told apart from one that fails vetting.
func notFoundIfMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %w", ErrBinaryNotFound, err)
	}
	return err
}

// vetOwner requires info to be owned by root or the current user.
func (r Resolver) vetOwner(path string, info fs.FileInfo) error {
	if r.Owner == nil || r.Uid == nil {
		return nil
	}
	uid, ok := r.Owner(info)
	if !ok || uid == 0 || uid == uint32(r.Uid()) {
		return nil
	}
	return fmt.Errorf("%q is owned by uid %d, not by you or root", path, uid)
}

// vetDir requires dir to be owned by root or the current user and not world-writable (a sticky
// directory such as /tmp still counts as writable: it would let a peer plant a sibling). A
// group-writable directory is accepted because Homebrew's bin is user:admin 775; the owner check
// still bounds who controls it.
func (r Resolver) vetDir(dir string) error {
	info, err := r.Stat(dir)
	if err != nil {
		return fmt.Errorf("command binary directory %q: %w", dir, notFoundIfMissing(err))
	}
	if info.Mode().Perm()&0o002 != 0 {
		return fmt.Errorf("command binary directory %q is other-writable", dir)
	}
	return r.vetOwner(dir, info)
}

// EnvOptions selects the extra variables an allow-listed child environment carries.
type EnvOptions struct {
	// Passthrough names variables copied from the parent process (names only; values never stored).
	Passthrough []string
	// IncludeTerm adds TERM; set it only for a PTY spawn.
	IncludeTerm bool
}

var baseEnvNames = []string{"PATH", "HOME", "USER", "LANG"}

// AllowedEnv builds the child environment as KEY=VALUE pairs: PATH, HOME, USER,
// LANG, TERM (only if opts.IncludeTerm) and the named passthrough variables.
// Variables unset in the parent are omitted. getenv is os.LookupEnv in production.
func AllowedEnv(getenv func(string) (string, bool), opts EnvOptions) ([]string, error) {
	if err := remotespec.ValidateEnvPassthrough(opts.Passthrough); err != nil {
		return nil, err
	}
	names := append([]string(nil), baseEnvNames...)
	if opts.IncludeTerm {
		names = append(names, "TERM")
	}
	names = append(names, opts.Passthrough...)
	seen := make(map[string]bool, len(names))
	env := make([]string, 0, len(names))
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		if v, ok := getenv(n); ok {
			env = append(env, n+"="+v)
		}
	}
	return env, nil
}
