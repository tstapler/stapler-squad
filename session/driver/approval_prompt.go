package driver

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/instance"
)

// The permission screen Claude Code draws for a file read, as captured from real sessions
// (the pane_content of ~/.stapler-squad/logs/debug-snapshot-20260517-012253.json):
//
//	──────────────────────────────────────
//	 Read file
//
//	  Read(/tmp/section_1_visible.png)
//
//	 Do you want to proceed?
//	 ❯ 1. Yes
//	   2. Yes, allow reading from tmp/ during this session
//	   3. No
//
//	 Esc to cancel · Tab to amend
var (
	separatorLine = regexp.MustCompile(`^─{3,}$`)
	readHeader    = regexp.MustCompile(`^ Read file$`)
	readToolLine  = regexp.MustCompile(`^  Read\((/[A-Za-z0-9._+@%/-]+)\)$`)
	questionLine  = regexp.MustCompile(`^ Do you want to proceed\?$`)
	firstOption   = regexp.MustCompile(`^ ❯ 1\. Yes$`)
	otherOption   = regexp.MustCompile(`^   \d\. \S.*$`)
	cancelFooter  = regexp.MustCompile(`^ Esc to cancel(?: · .*)?$`)
	// cursorControl is a control that makes the stripped text differ from what is displayed:
	// a carriage return not part of a line ending, a backspace, or a CSI other than colours.
	cursorControl = regexp.MustCompile("\r|\x08|\x1b\\[[0-9;?]*[@-ln-~]")
)

// dialogWindowLines bounds how much of the screen's end is read.
const dialogWindowLines = 24

// shouldApprovePrompt reports whether the screen's last dialog is the file-read permission
// screen for a path inside allowedPath, and nothing else. It answers no other tool's
// prompt (Bash command, Fetch, Edit, Write, Create) and no "allow all edits" variant.
// The screen must end with exactly the layout Claude Code draws, with its indentation:
//
//	────────────────        separator, column 0
//	 Read file              one space
//	                        blank
//	  Read(/abs/path)       two spaces
//	                        blank
//	 Do you want to proceed?
//	 ❯ 1. Yes               one space; further options indented three
//	   2. ...
//	                        blank
//	 Esc to cancel · ...    last line
//
// A Bash dialog indents its command and description lines by three spaces, so text inside
// one cannot reproduce this layout. Text anywhere else on screen, an earlier dialog, a dialog
// followed by more output, or a region holding cursor controls is not approved. The path is
// cleaned, symlink-resolved and compared on a segment boundary; the filesystem root is
// never allowed. The driver cannot see the pending hook approval, so it cannot also check
// that the tool is Read; the caller requires the pane to be in the needs-approval state.
func shouldApprovePrompt(output, allowedPath string) bool {
	root := resolvePath(allowedPath)
	if !filepath.IsAbs(allowedPath) || root == "/" {
		return false
	}
	raw := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	raw = raw[max(0, len(raw)-dialogWindowLines):]
	if cursorControl.MatchString(strings.Join(raw, "\n")) {
		return false
	}
	lines := make([]string, len(raw))
	for i, line := range raw {
		lines[i] = strings.TrimRight(ansiSequence.ReplaceAllString(line, ""), " \t")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 10 || !cancelFooter.MatchString(lines[len(lines)-1]) {
		return false
	}
	question := -1
	for i, line := range lines {
		if questionLine.MatchString(line) {
			question = i
		}
	}
	if question < 5 || lines[question-1] != "" || lines[question-3] != "" {
		return false
	}
	m := readToolLine.FindStringSubmatch(lines[question-2])
	if m == nil || !readHeader.MatchString(lines[question-4]) || !separatorLine.MatchString(lines[question-5]) {
		return false
	}
	after := lines[question+1:]
	if len(after) < 3 || !firstOption.MatchString(after[0]) || after[len(after)-2] != "" {
		return false
	}
	for _, o := range after[1 : len(after)-2] {
		if !otherOption.MatchString(o) { // a wrapped option line is refused too
			return false
		}
	}
	return pathWithin(resolvePath(m[1]), root)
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
