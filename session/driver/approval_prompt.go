package driver

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/instance"
)

// dialogLine is the whole of a directory-access dialog's line: one clean absolute path
// and nothing else. The wording comes from the "Allow reading in /home/user/myrepo" shapes
// in session_driver_test.go and the "Yes, allow reading/writing" options recorded in
// session/detection/input_required_test.go; no complete capture of the real dialog is in
// the repo, so the match is as narrow as those shapes allow.
var dialogLine = regexp.MustCompile(`^(?:Allow|Yes, allow) (?:reading|writing|executing)(?: (?:from|to|in|of))? (/[A-Za-z0-9._+@%-]+(?:/[A-Za-z0-9._+@%-]+)*)/?\??$`)

var (
	mentionsAllow = regexp.MustCompile(`(?i)allow (?:reading|writing|executing)\b`)
	otherPrompt   = regexp.MustCompile(`(?i)do you want to\b|^(?:bash command|fetch|webfetch|edit file|write file|create file)\b`)
)

// directoryDialogTailLines is how far from the bottom of the screen the dialog's own
// line may sit; older text is scrollback.
const directoryDialogTailLines = 12

// shouldApprovePrompt reports whether the screen shows a directory-access dialog for a
// path inside allowedPath. It is strict and fails closed: after terminal escapes are
// removed, the screen's tail must hold exactly one line that mentions allowing
// reading, writing or executing, that line (or it joined with the next, where the
// terminal wrapped the path) must be the whole dialog line (see dialogLine), and no other
// question or command prompt may appear in the tail. The path is cleaned, symlink-resolved
// and compared on a segment boundary; the filesystem root is never allowed.
func shouldApprovePrompt(output, allowedPath string) bool {
	root := resolvePath(allowedPath)
	if !filepath.IsAbs(allowedPath) || root == "/" {
		return false
	}
	var lines []string
	for _, line := range strings.Split(ansiSequence.ReplaceAllString(output, ""), "\n") {
		if text := strings.TrimSpace(line); text != "" {
			lines = append(lines, text)
		}
	}
	lines = lines[max(0, len(lines)-directoryDialogTailLines):]
	mentions := -1
	for i, line := range lines {
		if otherPrompt.MatchString(line) {
			return false
		}
		if mentionsAllow.MatchString(line) {
			if mentions >= 0 {
				return false
			}
			mentions = i
		}
	}
	if mentions < 0 {
		return false
	}
	path, ok := dialogPath(lines, mentions)
	if !ok || path != filepath.Clean(path) {
		return false
	}
	return pathWithin(resolvePath(path), root)
}

// dialogPath returns the path of the dialog line at lines[i], reading a path the terminal
// wrapped onto the next line as one.
func dialogPath(lines []string, i int) (string, bool) {
	if i+1 < len(lines) && !strings.HasSuffix(lines[i], "?") {
		if m := dialogLine.FindStringSubmatch(lines[i] + lines[i+1]); m != nil {
			return m[1], true // the first line alone would be a shorter, wrong path
		}
	}
	if m := dialogLine.FindStringSubmatch(lines[i]); m != nil {
		return m[1], true
	}
	return "", false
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
