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
	separatorLine = regexp.MustCompile(`^─{10,}$`)
	readToolLine  = regexp.MustCompile(`^Read\((/[A-Za-z0-9._+@%/-]+)\)$`)
	firstOption   = regexp.MustCompile(`^(?:❯\s*)?1\.\s*Yes$`)
	optionLine    = regexp.MustCompile(`^(?:❯\s*)?\d+\.\s*\S`)
	cancelFooter  = regexp.MustCompile(`^Esc to cancel(?: · .*)?$`)
	// cursorControl is a control that makes the stripped text differ from what is displayed:
	// a carriage return not part of a line ending, a backspace, or a CSI other than colours.
	cursorControl = regexp.MustCompile("\r|\x08|\x1b\\[[0-9;?]*[@-ln-~]")
)

const (
	proceedQuestion = "Do you want to proceed?"
	readHeader      = "Read file"
	// dialogWindowLines bounds how much of the screen's end is read.
	dialogWindowLines = 24
)

// shouldApprovePrompt reports whether the screen's last dialog is the file-read permission
// screen for a path inside allowedPath, and nothing else. It answers no other tool's
// prompt (Bash command, Fetch, Edit, Write, Create) and no "allow all edits" variant.
// The screen must end with that dialog: separator line, "Read file" header, one
// "Read(<absolute path>)" line, the question, numbered options starting with "1. Yes", and
// the "Esc to cancel" footer as the last line. Text anywhere else on screen, an earlier
// dialog, or a dialog followed by more output is not approved, and neither is a region
// holding cursor controls, so what was checked is what is displayed. The path is cleaned,
// symlink-resolved and compared on a segment boundary; the filesystem root is never allowed.
// It cannot tell a dialog the agent printed to look identical from the real one: the caller
// also requires the pane to be in the needs-approval state.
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
	var lines []string
	for _, line := range raw {
		if text := strings.TrimSpace(ansiSequence.ReplaceAllString(line, "")); text != "" {
			lines = append(lines, text)
		}
	}
	question := -1
	for i, line := range lines {
		if line == proceedQuestion {
			question = i
		}
	}
	if question < 3 || !cancelFooter.MatchString(lines[len(lines)-1]) {
		return false
	}
	m := readToolLine.FindStringSubmatch(lines[question-1])
	if m == nil || lines[question-2] != readHeader || !separatorLine.MatchString(lines[question-3]) {
		return false
	}
	options := lines[question+1 : len(lines)-1]
	if len(options) == 0 || !firstOption.MatchString(options[0]) {
		return false
	}
	for _, o := range options {
		if !optionLine.MatchString(o) { // a wrapped option line is refused too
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
