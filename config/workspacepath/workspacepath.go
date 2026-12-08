// Package workspacepath implements the shared cwd/preference-file directory
// resolution used by config.GetConfigDirForDir and log.GetConfigDirForDir
// (Priorities 3-5), kept dependency-free so both can import it without a cycle.
package workspacepath

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// IsTestMode detects if the current process is a go test/benchmark binary, by
// inspecting os.Args the same way config.IsTestMode() does (Priority 3), or a
// Bazel test (its binary is named <pkg>_test, not <pkg>.test, so argv has no ".test").
func IsTestMode() bool {
	if os.Getenv("TEST_TMPDIR") != "" && os.Getenv("TEST_SRCDIR") != "" {
		return true
	}
	// Only the compiled Go test binary: its name ends in .test (.test.exe on Windows)
	// and go test hands it -test.* flags. Looser substring matches let ordinary
	// production arguments (a path or name containing ".test") flip a process into test mode.
	if len(os.Args) > 0 {
		name := filepath.Base(strings.ReplaceAll(os.Args[0], `\`, "/"))
		if strings.HasSuffix(name, ".test") || strings.HasSuffix(name, ".test.exe") {
			return true
		}
	}
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "-test.") {
			return true
		}
	}
	return false
}

// PruneStaleTestDirs removes test-<pid> directories under testBaseDir whose
// owning process is no longer running, so per-process test state dirs (left
// on disk on purpose for post-mortem debugging) don't accumulate forever.
// Shared by config and log's Priority 3 branches so neither leaks these.
func PruneStaleTestDirs(testBaseDir string) {
	entries, err := os.ReadDir(testBaseDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pidStr, ok := strings.CutPrefix(entry.Name(), "test-")
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(pidStr)
		if err != nil || isProcessAlive(pid) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(testBaseDir, entry.Name()))
	}
}

// isProcessAlive reports whether pid is a running process, via the null
// signal (no-op existence check, doesn't actually signal the process).
func isProcessAlive(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

// PreferredWorkspaceFile returns the path to the preferred-workspace
// preference file (written by the SwitchDatabase RPC) under baseDir.
func PreferredWorkspaceFile(baseDir string) string {
	return filepath.Join(baseDir, "preferred_workspace")
}

// PreferredWorkspaceDir reads and validates Priority 4's preference file
// under baseDir. Returns ("", false) when no file is present, its contents
// don't point inside baseDir, or the target directory no longer exists on
// disk — any of which means the caller should fall through to Priority 5/6.
func PreferredWorkspaceDir(baseDir string) (string, bool) {
	data, err := os.ReadFile(PreferredWorkspaceFile(baseDir))
	if err != nil {
		return "", false
	}
	prefDir := strings.TrimSpace(string(data))
	if !filepath.IsAbs(prefDir) {
		return "", false
	}
	// Judged by where it really leads, now, so a link re-pointed since the switch
	// does not move the workspace out of the state directory.
	resolved, err := filepath.EvalSymlinks(prefDir)
	if err != nil {
		return "", false
	}
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil || !IsWithinStateDir(resolved, realBase) {
		return "", false
	}
	if info, statErr := os.Stat(resolved); statErr != nil || !info.IsDir() {
		return "", false
	}
	return resolved, true
}

// IsWithinStateDir reports whether workDir is baseDir itself or a descendant
// of it. A cwd inside stapler-squad's own state directory (e.g. a session
// worktree under ~/.stapler-squad/workspaces/.../worktrees/...) hashes to a
// workspace distinct from the one normally used from the project/home
// directory.
func IsWithinStateDir(workDir, baseDir string) bool {
	if workDir == "" || baseDir == "" {
		return false
	}
	workDir = filepath.Clean(workDir)
	baseDir = filepath.Clean(baseDir)
	return workDir == baseDir || strings.HasPrefix(workDir, baseDir+string(filepath.Separator))
}

// WorkspaceModeEnabled reports whether Priority 5's opt-in per-directory
// isolation is active. Exact string equality to "true" — not case-insensitive
// or truthy-string parsing — matching the scheme every existing
// STAPLER_SQUAD_WORKSPACE_MODE deployment already relies on.
func WorkspaceModeEnabled() bool {
	return os.Getenv("STAPLER_SQUAD_WORKSPACE_MODE") == "true"
}

// HashWorkspaceID hashes workDir into a stable, filesystem-safe identifier.
// The truncation scheme (first 8 bytes of SHA-256, hex-encoded) must stay
// byte-identical to avoid orphaning existing
// ~/.stapler-squad/workspaces/<hash>/ directories on disk.
func HashWorkspaceID(workDir string) string {
	hash := sha256.Sum256([]byte(workDir))
	return fmt.Sprintf("%x", hash[:8])
}

// WorkspaceModeDir returns Priority 5's per-cwd hashed workspace directory
// under baseDir for the given (already-resolved) workDir.
func WorkspaceModeDir(baseDir, workDir string) string {
	return filepath.Join(baseDir, "workspaces", HashWorkspaceID(workDir))
}

// ResolveDefaultDirResult carries Priority 4-6's resolved directory plus
// diagnostics the caller may want to log — kept out of this leaf package so
// it stays free of a log dependency (config already imports log; log is
// where the log package's own equivalent lives).
type ResolveDefaultDirResult struct {
	// Dir is the resolved config directory.
	Dir string
	// WorkDir is the cwd resolved for workspace-mode hashing (Priority 5),
	// set only when that path ran.
	WorkDir string
	// WithinStateDir is true when WorkDir is inside baseDir — the caller
	// should warn, since this usually means the process was started from a
	// worktree instead of the user's normal project/home directory.
	WithinStateDir bool
	// GetwdErr holds an os.Getwd failure hit while resolving workspace mode,
	// if any — the caller should warn, then this result still falls through
	// to Priority 6 (Dir == baseDir).
	GetwdErr error
}

// ResolveDefaultDir implements Priority 4-6 of GetConfigDirForDir: preferred
// workspace file, opt-in per-directory isolation, then shared state. Shared by
// config and log so they can't drift. dir is the caller-supplied cwd override;
// empty uses os.Getwd() internally.
func ResolveDefaultDir(dir, baseDir string) ResolveDefaultDirResult {
	// Priority 4: Preferred workspace from preference file (SwitchDatabase RPC).
	if prefDir, ok := PreferredWorkspaceDir(baseDir); ok {
		return ResolveDefaultDirResult{Dir: prefDir}
	}

	// Priority 5: Per-directory workspace isolation — opt-in only. See
	// STAPLER_SQUAD_WORKSPACE_MODE's env-var check for why this isn't the
	// default: a single shared workspace, with per-cwd auto-isolation as an
	// explicit user action, avoids a process started from an unusual cwd
	// silently landing on an empty, unrelated workspace.
	if WorkspaceModeEnabled() {
		workDir := dir
		var err error
		if workDir == "" {
			workDir, err = os.Getwd()
		}
		if err == nil && workDir != "" {
			return ResolveDefaultDirResult{
				Dir:            WorkspaceModeDir(baseDir, workDir),
				WorkDir:        workDir,
				WithinStateDir: IsWithinStateDir(workDir, baseDir),
			}
		}
		if err != nil {
			return ResolveDefaultDirResult{Dir: baseDir, GetwdErr: err}
		}
	}

	// Priority 6: Global shared state (default)
	return ResolveDefaultDirResult{Dir: baseDir}
}
