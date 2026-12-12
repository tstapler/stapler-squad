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

	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

// Resolver looks up and stats binaries; tests inject fakes so no real PATH is mutated.
type Resolver struct {
	LookPath func(file string) (string, error)
	Stat     func(name string) (fs.FileInfo, error)
}

// DefaultResolver uses the real PATH and filesystem.
var DefaultResolver = Resolver{LookPath: exec.LookPath, Stat: os.Stat}

// ResolveBinary resolves argv0 to an absolute path using the real PATH and
// verifies it is a regular, executable file that is not group/other writable.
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
			return "", fmt.Errorf("command binary %q not found: %w", argv0, err)
		}
		path = found
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("command binary %q resolved to relative path %q; use an absolute path", argv0, path)
	}
	info, err := r.Stat(path)
	if err != nil {
		return "", fmt.Errorf("command binary %q: %w", path, err)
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
	return path, nil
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
