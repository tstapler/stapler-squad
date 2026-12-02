package driver

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/instance"
)

var (
	directoryAccessLine = regexp.MustCompile(`(?i)allow (?:reading|writing|executing)\b`)
	promptQuestionLine  = regexp.MustCompile(`(?i)do you want to\b`)
)

// directoryDialogTailLines is how far from the bottom of the screen the dialog's own
// line may sit; older text is scrollback.
const directoryDialogTailLines = 12

// shouldApprovePrompt reports whether the screen's current dialog is a directory-access
// dialog ("Allow reading/writing/executing ...") for paths inside allowedPath. Only the
// dialog's own line counts, not scrollback, and each path is cleaned, symlink-resolved
// and compared on a segment boundary. A prompt that merely asks to proceed is not one.
func shouldApprovePrompt(output, allowedPath string) bool {
	if strings.TrimSpace(allowedPath) == "" {
		return false
	}
	var lines []string
	for _, line := range strings.Split(output, "\n") {
		if text := strings.TrimSpace(line); text != "" {
			lines = append(lines, text)
		}
	}
	dialog := -1
	for i, line := range lines {
		if directoryAccessLine.MatchString(line) {
			dialog = i
		}
	}
	if dialog < 0 || len(lines)-dialog > directoryDialogTailLines {
		return false
	}
	for _, later := range lines[dialog+1:] {
		if promptQuestionLine.MatchString(later) {
			return false // a different prompt has replaced it
		}
	}
	paths := absolutePaths(lines[dialog])
	if len(paths) == 0 {
		return false
	}
	root := resolvePath(allowedPath)
	for _, p := range paths {
		if !pathWithin(resolvePath(p), root) {
			return false
		}
	}
	return true
}

// absolutePaths returns the absolute path words of a line, without trailing punctuation.
func absolutePaths(line string) []string {
	var paths []string
	for _, w := range strings.Fields(line) {
		if w = strings.TrimRight(w, "?.,:;)\"'`"); strings.HasPrefix(strings.TrimLeft(w, "(\"'`"), "/") {
			paths = append(paths, strings.TrimLeft(w, "(\"'`"))
		}
	}
	return paths
}

// resolvePath cleans p and resolves symlinks in its longest existing prefix.
func resolvePath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; cur = filepath.Dir(cur) {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(resolved, rest)
		}
		if cur == filepath.Dir(cur) {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
	}
}

// pathWithin reports whether path is dir or below it, on a path-segment boundary.
func pathWithin(path, dir string) bool {
	dir = strings.TrimRight(dir, "/")
	return path == dir || strings.HasPrefix(path, dir+"/")
}

// mayAnswerDialogs reports whether the driver may answer a dialog now: always for a session that
// runs unattended, and for any other session only during its first minutes, while an
// operator is unlikely to be at the keyboard.
func mayAnswerDialogs(inst *instance.Instance, deadline, now time.Time) bool {
	return inst.RunsUnattended() || now.Before(deadline)
}
