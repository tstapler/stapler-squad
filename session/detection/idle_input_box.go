package detection

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	// inputBoxScanAbove is how far above the input box a spinner or dialog still counts.
	inputBoxScanAbove = 15
	// inputBoxMaxFooterLines bounds the status lines Claude draws under the box.
	inputBoxMaxFooterLines = 5
)

var (
	inputBoxFooter = regexp.MustCompile(`\? for shortcuts|shift\+tab to cycle|for agents|(accept edits|plan mode|auto mode|bypass permissions) on`)
	// shellPromptLine catches a shell left below a stale box.
	shellPromptLine = regexp.MustCompile(`^\s*[$%#❯>]|[$%#❯>]\s*$`)
	busyScreenLine  = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\besc to \w+`),
		regexp.MustCompile(`^\s*[✢✳✶✻✽∗]\s.*…`),
		regexp.MustCompile(`^\s*[·*]\s+\p{Lu}[\p{L}-]*…`),
		regexp.MustCompile(`^\s*[❯›]\s*\d+\.\s`),
		regexp.MustCompile(`(?i)enter to select|allow this command|0: dismiss|\(y/n\)|\[y/n\]`),
	}
)

type screenRune struct {
	r            rune
	dim, inverse bool
}

// IsIdleClaudeInputBox reports whether a rendered screen (captured with ANSI
// codes) ends in Claude Code's input box holding nothing but an empty prompt or
// its dim placeholder, with no spinner or dialog in sight. It fails closed: any
// layout it does not recognise is not idle.
func IsIdleClaudeInputBox(screen string) bool {
	lines := strings.Split(screen, "\n")
	runes := make([][]screenRune, 0, len(lines))
	plain := make([]string, 0, len(lines))
	for _, line := range lines {
		cells := parseSGRLine(line)
		var sb strings.Builder
		for _, c := range cells {
			sb.WriteRune(c.r)
		}
		runes = append(runes, cells)
		plain = append(plain, strings.TrimRightFunc(sb.String(), unicode.IsSpace))
	}
	for len(plain) > 0 && plain[len(plain)-1] == "" {
		plain = plain[:len(plain)-1]
	}
	bottom := len(plain) - 1
	for bottom >= 0 && !isBoxSeparator(plain[bottom]) {
		bottom--
	}
	// The plan pane leaves the box empty, but Enter there answers the review.
	if DetectPlanPane(plain) != PlanPaneNone {
		return false
	}
	if bottom < 2 || !isBoxSeparator(plain[bottom-2]) || !isEmptyPrompt(runes[bottom-1]) {
		return false
	}
	return isClaudeFooter(plain[bottom+1:]) && !hasBusyLine(plain[max(0, bottom-2-inputBoxScanAbove):])
}

func isBoxSeparator(line string) bool { return strings.HasPrefix(line, "────") }

func isClaudeFooter(below []string) bool {
	found, n := false, 0
	for _, line := range below {
		if line == "" {
			continue
		}
		n++
		if shellPromptLine.MatchString(line) {
			return false
		}
		found = found || inputBoxFooter.MatchString(line)
	}
	return found && n <= inputBoxMaxFooterLines
}

func hasBusyLine(lines []string) bool {
	for _, line := range lines {
		for _, re := range busyScreenLine {
			if re.MatchString(line) {
				return true
			}
		}
	}
	return false
}

// isEmptyPrompt accepts "❯" or ">" followed only by blanks or dim text. The
// cursor may draw the placeholder's first character in inverse video.
func isEmptyPrompt(cells []screenRune) bool {
	if len(cells) == 0 || (cells[0].r != '❯' && cells[0].r != '>') {
		return false
	}
	rest := cells[1:]
	if len(rest) > 0 && !unicode.IsSpace(rest[0].r) {
		return false
	}
	cursorOnText, dimText := false, false
	for _, c := range rest {
		switch {
		case unicode.IsSpace(c.r):
		case c.dim:
			dimText = true
		case c.inverse && !cursorOnText && !dimText:
			cursorOnText = true
		default:
			return false
		}
	}
	return !cursorOnText || dimText
}

// parseSGRLine strips escape sequences, keeping each rune's dim and inverse state.
func parseSGRLine(line string) []screenRune {
	var out []screenRune
	var dim, inverse bool
	in := []rune(line)
	for i := 0; i < len(in); i++ {
		if in[i] != 0x1b {
			if !unicode.IsControl(in[i]) {
				out = append(out, screenRune{in[i], dim, inverse})
			}
			continue
		}
		if i+1 >= len(in) {
			break
		}
		switch in[i+1] {
		case '[':
			end := i + 2
			for end < len(in) && (in[end] < 0x40 || in[end] > 0x7e) {
				end++
			}
			if end < len(in) && in[end] == 'm' {
				applySGR(string(in[i+2:end]), &dim, &inverse)
			}
			i = end
		case ']': // OSC (hyperlinks): ends at BEL or ESC \
			end := i + 2
			for end < len(in) && in[end] != 0x07 && in[end] != 0x1b {
				end++
			}
			if end < len(in) && in[end] == 0x1b {
				end++
			}
			i = end
		case '(', ')':
			i += 2
		default:
			i++
		}
	}
	return out
}

func applySGR(params string, dim, inverse *bool) {
	fields := strings.Split(params, ";")
	for i := 0; i < len(fields); i++ {
		n, _ := strconv.Atoi(fields[i]) // empty means 0, a reset
		switch n {
		case 0:
			*dim, *inverse = false, false
		case 2:
			*dim = true
		case 22:
			*dim = false
		case 7:
			*inverse = true
		case 27:
			*inverse = false
		case 38, 48, 58: // extended colour: skip its arguments so 5;2 is not read as dim
			if i+1 < len(fields) && fields[i+1] == "5" {
				i += 2
			} else {
				i += 4
			}
		}
	}
}
