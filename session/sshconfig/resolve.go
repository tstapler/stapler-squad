package sshconfig

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

// ResolveTimeout bounds one `ssh -G` spawn.
const ResolveTimeout = 5 * time.Second

// ConfigPathEnv names the one global override for the ssh config file. It is deliberately not a
// per-remote field and not a request field (ADR-005 item 2).
const ConfigPathEnv = "STAPLER_SQUAD_SSH_CONFIG"

// Runner executes argv (argv[0] is "ssh") with env and returns its stdout. Tests inject a fake.
type Runner func(ctx context.Context, argv, env []string) ([]byte, error)

// Clock supplies the timeout timer so tests need no real sleeps.
type Clock interface {
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Resolver resolves aliases against one ssh config. Build it with New.
type Resolver struct {
	// ConfigPath, when non-empty, is passed to ssh as -F; empty means the user's ~/.ssh/config.
	ConfigPath string
	// ScanRoot, when set, replaces the file the pre-scan reads without changing ssh's arguments. For
	// tests that need the default (no -F) argv against a fixture config.
	ScanRoot string
	// Run spawns ssh; Clock bounds it. Both default to the real implementations.
	Run   Runner
	Clock Clock
	// Env builds the child environment; it defaults to PATH, HOME, USER and LANG from this process.
	Env func() []string

	home string
	scan scanner

	mu    sync.Mutex
	cache map[remotespec.SSHConfigAlias]cacheEntry
}

type cacheEntry struct {
	cfg    ResolvedSSHConfig
	stamps []fileStamp
}

// New returns a Resolver for the config at path ("" means ~/.ssh/config).
func New(path string) *Resolver {
	home := homeDir()
	return &Resolver{
		ConfigPath: path,
		Run:        runSSH,
		Clock:      realClock{},
		Env:        baseEnv,
		home:       home,
		scan:       scanner{home: home, stat: os.Stat, open: os.Open, glob: filepath.Glob},
		cache:      map[remotespec.SSHConfigAlias]cacheEntry{},
	}
}

// ConfigPathFromEnv reads the global ssh config override.
func ConfigPathFromEnv(getenv func(string) string) string { return getenv(ConfigPathEnv) }

func homeDir() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	if u, err := user.Current(); err == nil {
		return u.HomeDir
	}
	return ""
}

func baseEnv() []string {
	var env []string
	for _, n := range []string{"PATH", "HOME", "USER", "LANG"} {
		if v, ok := os.LookupEnv(n); ok {
			env = append(env, n+"="+v)
		}
	}
	return env
}

func (r *Resolver) rootConfig() string {
	if r.ScanRoot != "" {
		return r.ScanRoot
	}
	if r.ConfigPath != "" {
		return expandTilde(r.ConfigPath, r.home)
	}
	return filepath.Join(r.home, ".ssh", "config")
}

// ConfigArgs are the ssh arguments that select the configured config file; empty for the default.
func (r *Resolver) ConfigArgs() []string {
	if r.ConfigPath == "" {
		return nil
	}
	return []string{"-F", expandTilde(r.ConfigPath, r.home)}
}

// Aliases lists the concrete Host names in the config (no wildcards), after the Match exec pre-scan.
// A *BlockedError means the config cannot be used at all.
func (r *Resolver) Aliases() ([]string, error) {
	res, err := r.scan.scan(r.rootConfig())
	if err != nil {
		return nil, fmt.Errorf("read ssh config: %w", err)
	}
	if res.matchExec {
		return nil, &BlockedError{Directive: "Match exec"}
	}
	return concreteAliases(res.hostPatterns), nil
}

// Resolve runs `ssh -G -- <alias>` and parses the result. Nothing is spawned unless the pre-scan finds
// no Match exec and the alias matches a Host entry; a cached result is reused while no scanned file changed.
func (r *Resolver) Resolve(ctx context.Context, alias remotespec.SSHConfigAlias) (ResolvedSSHConfig, error) {
	res, err := r.scan.scan(r.rootConfig())
	if err != nil {
		return ResolvedSSHConfig{}, fmt.Errorf("read ssh config: %w", err)
	}
	if res.matchExec {
		return ResolvedSSHConfig{}, &BlockedError{Directive: "Match exec"}
	}
	if !aliasKnown(res.hostPatterns, alias.String()) {
		return ResolvedSSHConfig{}, ErrAliasNotInConfig
	}
	if cfg, ok := r.cached(alias, res.files); ok {
		return cfg, nil
	}
	argv := append(append([]string{"ssh"}, r.ConfigArgs()...), "-G", "--", alias.String())
	out, err := r.spawn(ctx, argv)
	if err != nil {
		return ResolvedSSHConfig{}, err
	}
	cfg, err := parseG(out)
	if err != nil {
		return ResolvedSSHConfig{}, err
	}
	r.mu.Lock()
	r.cache[alias] = cacheEntry{cfg: cfg, stamps: res.files}
	r.mu.Unlock()
	return cfg, nil
}

func aliasKnown(hostPatterns [][]string, alias string) bool {
	for _, line := range hostPatterns {
		if hasLiteralMatch(line, alias) {
			return true
		}
	}
	return false
}

func (r *Resolver) cached(alias remotespec.SSHConfigAlias, now []fileStamp) (ResolvedSSHConfig, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.cache[alias]
	if !ok || len(e.stamps) != len(now) {
		return ResolvedSSHConfig{}, false
	}
	for i := range now {
		if e.stamps[i] != now[i] {
			return ResolvedSSHConfig{}, false
		}
	}
	return e.cfg, true
}

type spawnResult struct {
	out []byte
	err error
}

// spawn runs argv under the timeout. The runner gets a context cancelled on return so a well-behaved
// runner stops; a blocked one is abandoned and the timeout error returned regardless.
func (r *Resolver) spawn(ctx context.Context, argv []string) ([]byte, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan spawnResult, 1)
	go func() {
		out, err := r.Run(runCtx, argv, r.Env())
		done <- spawnResult{out, err}
	}()
	select {
	case res := <-done:
		return res.out, res.err
	case <-r.Clock.After(ResolveTimeout):
		return nil, ErrTimeout
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func runSSH(ctx context.Context, argv, env []string) ([]byte, error) {
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return nil, ErrSSHNotFound
	}
	cmd := safeexec.CommandContext(ctx, path, argv[1:]...)
	cmd.Env = env
	cmd.Dir = os.TempDir()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil, fmt.Errorf("ssh -G failed: %s", strings.TrimSpace(stderr.String()))
		}
		return nil, fmt.Errorf("ssh -G: %w", err)
	}
	return stdout.Bytes(), nil
}
