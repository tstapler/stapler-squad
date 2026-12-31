package detection

import (
	"regexp"
	"strings"
)

// PlanReviewContext is the status context of a session waiting on Claude Code's plan pane.
const PlanReviewContext = "Waiting for plan review"

// PlanPane is what a rendered screen shows about Claude Code's plan sidebar.
type PlanPane int

const (
	PlanPaneNone    PlanPane = iota // no plan pane above the input box
	PlanPaneWaiting                 // pane open, turn finished: waiting on the user
	PlanPaneWorking                 // pane open while Claude is still working
)

const (
	planRulePrefix = "────"
	// planInputMaxLines bounds a multi-line draft between the input box's two rules.
	planInputMaxLines = 10
	// planBoxMaxLines bounds the boxed pane Claude draws on narrow terminals.
	planBoxMaxLines = 60
	// planSpinnerScanLines is how far above the pane bottom a live spinner is looked for.
	planSpinnerScanLines = 25
	// planDividerMinRows is how many rows above the footer must carry the pane divider.
	planDividerMinRows = 5
)

var (
	planPaneFooter     = regexp.MustCompile(`^(?:\[ Start \]\s+)?(?:(?:enter to start · )?→ to comment(?: · esc to close|(?: ·[a-z ]*)?…)?|type to comment · ↑/↓ to move(?: · esc to go back)?)$`)
	planBackgroundWait = regexp.MustCompile(`^\S\s+Waiting for \d+ background agent`)
)

// DetectPlanPane reports the plan pane state of a rendered screen (capture-pane lines).
// It matches the frame shape, not the footer wording alone, so quoted text does not count.
// A raw PTY byte stream never matches: cursor positioning does not preserve rows.
func DetectPlanPane(lines []string) PlanPane {
	if !mayShowPlanPane(lines) {
		return PlanPaneNone
	}
	clean := make([]string, len(lines))
	for i, l := range lines {
		clean[i] = strings.TrimRight(stripANSI(l), " \t\r")
	}
	top, bottom, ok := findInputBox(clean)
	if !ok {
		return PlanPaneNone
	}
	footer, spinnerEnd, ok := findPlanPane(clean[:top])
	if !ok || !isPlanFooter(footer, clean[:top]) {
		return PlanPaneNone
	}
	if planPaneBusy(clean[max(0, spinnerEnd-planSpinnerScanLines):spinnerEnd], clean[bottom+1:]) {
		return PlanPaneWorking
	}
	return PlanPaneWaiting
}

// OverlayPlanPane replaces a status derived from text with what the plan pane shows: the
// pane's own text ("Error:", "Do you want to proceed?") otherwise decides it.
func OverlayPlanPane(pane PlanPane, status DetectedStatus, desc string) (DetectedStatus, string) {
	switch pane {
	case PlanPaneWaiting:
		return StatusInputRequired, PlanReviewContext
	case PlanPaneWorking:
		if status != StatusCompacting && status != StatusWaitingForAgent {
			return StatusExecuting, "Working with the plan pane open"
		}
	case PlanPaneNone:
	}
	return status, desc
}

func applyPlanPaneOverride(lines []string, status DetectedStatus, desc string, count int) (DetectedStatus, string, int) {
	newStatus, newDesc := OverlayPlanPane(DetectPlanPane(lines), status, desc)
	if newStatus != status || newDesc != desc {
		count = 0
	}
	return newStatus, newDesc, count
}

// mayShowPlanPane is the cheap precheck that spares ordinary screens the ANSI stripping.
func mayShowPlanPane(lines []string) bool {
	for _, l := range lines {
		if strings.Contains(l, "comment") || strings.Contains(l, "⏎") {
			return true
		}
	}
	return false
}

// findInputBox returns the indices of the two rules around the bottom-most input prompt.
func findInputBox(lines []string) (top, bottom int, ok bool) {
	footer := 0
	bottom = -1
	for i := len(lines) - 1; i >= 0 && footer <= inputBoxMaxFooterLines; i-- {
		if strings.HasPrefix(lines[i], planRulePrefix) {
			bottom = i
			break
		}
		if lines[i] != "" {
			footer++
		}
	}
	for i := bottom - 1; i >= 0 && i >= bottom-planInputMaxLines-1; i-- {
		if strings.HasPrefix(lines[i], planRulePrefix) {
			return i, bottom, strings.HasPrefix(lines[i+1], "❯")
		}
	}
	return 0, 0, false
}

// findPlanPane reads the pane that ends right above the input box. footer is the pane's
// last row; spinnerEnd bounds the transcript rows a live spinner could be on.
func findPlanPane(above []string) (footer string, spinnerEnd int, ok bool) {
	end := len(above) - 1
	for end >= 0 && above[end] == "" {
		end--
	}
	if end < 0 {
		return "", 0, false
	}
	if strings.HasPrefix(above[end], "╰") && strings.HasSuffix(above[end], "╯") {
		return findBoxedPlanPane(above[:end])
	}
	return findDividerPlanPane(above[:end+1])
}

// findBoxedPlanPane handles narrow terminals: a full-width box between transcript and input.
func findBoxedPlanPane(rows []string) (footer string, spinnerEnd int, ok bool) {
	for i := len(rows) - 1; i >= 0 && i >= len(rows)-planBoxMaxLines; i-- {
		if strings.HasPrefix(rows[i], "╭") {
			return footer, i, footer != ""
		}
		if !strings.HasPrefix(rows[i], "│") || !strings.HasSuffix(rows[i], "│") {
			break
		}
		if footer == "" {
			footer = strings.TrimSpace(strings.Trim(rows[i], "│"))
		}
	}
	return "", 0, false
}

// findDividerPlanPane handles wide terminals: a sidebar right of a vertical divider.
func findDividerPlanPane(rows []string) (footer string, spinnerEnd int, ok bool) {
	for i := len(rows) - 1; i >= 0; i-- {
		cut := strings.LastIndex(rows[i], "│")
		if cut < 0 {
			break
		}
		footer = strings.TrimSpace(rows[i][cut+len("│"):])
		if footer == "" {
			continue
		}
		if i < planDividerMinRows {
			break
		}
		for _, row := range rows[i-planDividerMinRows : i] {
			if !strings.Contains(row, "│") {
				return "", 0, false
			}
		}
		return footer, len(rows), true
	}
	return "", 0, false
}

// isPlanFooter accepts the unfocused and focused footers, and the comment editor, whose
// generic "esc to cancel" footer only counts alongside the editor's "⏎ send" row.
func isPlanFooter(footer string, above []string) bool {
	if planPaneFooter.MatchString(footer) {
		return true
	}
	if footer != "esc to cancel" {
		return false
	}
	for _, row := range above {
		if strings.Contains(row, "│") && strings.Contains(row, "⏎ send") {
			return true
		}
	}
	return false
}

// planPaneBusy checks the status bar under the input box and, because narrow panes truncate
// it, the transcript's spinner line. Pane text right of the divider is not Claude's activity.
func planPaneBusy(transcript, statusBar []string) bool {
	for _, l := range statusBar {
		if strings.Contains(l, "esc to int") {
			return true
		}
	}
	for _, row := range transcript {
		l, _, _ := strings.Cut(row, "│")
		if l == "" || l[0] == ' ' {
			continue
		}
		if planBackgroundWait.MatchString(l) {
			return true
		}
		for _, re := range busyScreenLine[1:3] {
			if re.MatchString(l) {
				return true
			}
		}
	}
	return false
}
