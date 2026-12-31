package instance

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/dialogpresence"
	"github.com/tstapler/stapler-squad/session/programkind"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// SetDialogGate overrides the pane_write_gate reader; for tests. Call before the instance is shared.
func (i *Instance) SetDialogGate(on func() bool) { i.dialogGateOn = on }

func (i *Instance) dialogGateEnabled() bool {
	if i.dialogGateOn != nil {
		return i.dialogGateOn()
	}
	return config.FlagOn(config.FlagPaneWriteGate)
}

// HasPendingApproval reports whether a hook approval of this session is waiting. It and the
// dialog checks below answer "nothing is waiting" while pane_write_gate is off.
func (i *Instance) HasPendingApproval() bool {
	mgr := i.GetStatusManager()
	if mgr == nil || !i.dialogGateEnabled() {
		return false
	}
	snap := i.Snapshot()
	return mgr.HasPendingApproval(i.GetStableID(), snap.UUID, snap.Title)
}

// errPlanReview matches writelease.ErrDialogPending, so callers retry later.
var errPlanReview = fmt.Errorf("a plan is under review: %w", writelease.ErrDialogPending)

// planUnderReview reports an idle plan pane. Its input box looks free, but text submitted
// there answers the review. Unlike the dialog checks it does not depend on pane_write_gate.
func planUnderReview(capture string, err error) bool {
	return err == nil && detection.DetectPlanPane(strings.Split(capture, "\n")) == detection.PlanPaneWaiting
}

// WaitingOnPerson is positive evidence that a person must answer: a plan under review, a
// pending approval, or a recognised dialog, on a pane that is still running. Liveness decisions (wait, restart,
// respawn) use it; CheckFreeformWrite also refuses on doubt and must not decide them.
func (i *Instance) WaitingOnPerson() bool {
	if dead, _, _ := i.Terminal().PaneExitInfoIgnoringStatus(); dead {
		return false
	}
	if i.HasPendingApproval() {
		return true
	}
	capture, err := i.CapturePaneContent()
	if planUnderReview(capture, err) {
		return true
	}
	return err == nil && i.dialogGateEnabled() &&
		dialogpresence.PaneShowsDialog(withoutBoxedDraft(capture)) == dialogpresence.DialogShowing
}

// withoutBoxedDraft blanks a prompt closed in by two composer rules: automated text left
// there can start "1." and would read as a selected dialog row. A dialog has its question,
// not a rule, above the selection.
func withoutBoxedDraft(capture string) string {
	lines := strings.Split(capture, "\n")
	prompt, afterRule := -1, false
	for n, line := range lines {
		plain := strings.TrimRight(dialogpresence.PlainLine(line), " \t\r")
		switch {
		case plain == "":
			continue
		case isRule(plain):
			if prompt >= 0 {
				lines[prompt] = "❯"
			}
			prompt, afterRule = -1, true
			continue
		case afterRule && strings.HasPrefix(plain, "❯ "):
			prompt = n
		case !strings.HasPrefix(plain, "  "):
			prompt = -1
		}
		afterRule = false
	}
	return strings.Join(lines, "\n")
}

// CheckFreeformWrite implements writelease.DialogGate. It refuses while a plan is under
// review and, under pane_write_gate, while an approval is pending or a dialog is on screen; for Claude, also when the bottom of the pane shows
// neither a composer nor a working footer, because an unrecognised layout may be a dialog.
func (i *Instance) CheckFreeformWrite() error {
	if i.HasPendingApproval() {
		return writelease.ErrDialogPending
	}
	capture, err := i.CapturePaneContent()
	if planUnderReview(capture, err) {
		return errPlanReview
	}
	if !i.dialogGateEnabled() {
		return nil
	}
	switch dialogpresence.DialogPresenceFromCapture(capture, err) {
	case dialogpresence.DialogShowing:
		return writelease.ErrDialogPending
	case dialogpresence.DialogIndeterminate:
		if programkind.IsClaude(i.Snapshot().Program) && (err != nil || !claudeComposerAtBottom(capture)) {
			return writelease.ErrDialogPending
		}
	}
	return nil
}

// composerEvidence matches the lines Claude Code draws only while its composer is up,
// for the layouts dialogpresence does not know (a bare ">" prompt, footer hints).
var composerEvidence = regexp.MustCompile(`^[>❯]\s*▌?$|\? for shortcuts|(?i:esc to interrupt)|shift\+tab to cycle`)

// composerEvidenceLines is how far from the bottom the evidence may sit.
const composerEvidenceLines = 3

func claudeComposerAtBottom(capture string) bool {
	lines := strings.Split(capture, "\n")
	if wrappedDraftAtBottom(lines) {
		return true
	}
	for n, seen := len(lines)-1, 0; n >= 0 && seen < composerEvidenceLines; n-- {
		line := strings.TrimSpace(dialogpresence.ANSIEscape.ReplaceAllString(lines[n], ""))
		if line == "" {
			continue
		}
		if composerEvidence.MatchString(line) {
			return true
		}
		seen++
	}
	return false
}

// draftPrompt starts a composer holding text; a numbered row is a dialog's selection.
var draftPrompt = regexp.MustCompile(`^[>❯] `)
var numberedRow = regexp.MustCompile(`^[>❯] \d+\.`)

// wrappedDraftAtBottom reports rule, prompt, indented continuation rows, rule, then at most
// composerEvidenceLines status lines: a long draft under a status line of any wording.
func wrappedDraftAtBottom(raw []string) bool {
	var lines []string
	for _, l := range raw {
		if l = strings.TrimRight(dialogpresence.PlainLine(l), " \t\r"); l != "" {
			lines = append(lines, l)
		}
	}
	end := len(lines) - 1
	for status := 0; end >= 0 && !isRule(lines[end]); end, status = end-1, status+1 {
		if status == composerEvidenceLines {
			return false
		}
	}
	for n := end - 1; n > 0; n-- {
		if isRule(lines[n-1]) {
			return draftPrompt.MatchString(lines[n]) && !numberedRow.MatchString(lines[n])
		}
		if !strings.HasPrefix(lines[n], "  ") {
			return false
		}
	}
	return false
}

func isRule(line string) bool {
	line = strings.TrimSpace(line)
	return len([]rune(line)) >= 10 && strings.Trim(line, "─") == ""
}

// CheckSubmit implements writelease.DialogGate. Typed text can make the composer
// unreadable, so only a plan review, a pending approval or a positively visible dialog
// withholds Enter.
func (i *Instance) CheckSubmit(typed string) error {
	if i.HasPendingApproval() {
		return writelease.ErrDialogPending
	}
	capture, err := i.CapturePaneContent()
	if planUnderReview(capture, err) {
		return errPlanReview
	}
	if err == nil && i.dialogGateEnabled() && dialogpresence.PaneShowsDialog(withoutComposerEcho(capture, typed)) == dialogpresence.DialogShowing {
		return writelease.ErrDialogPending
	}
	return nil
}

// withoutComposerEcho drops the composer line holding typed: text starting "1." otherwise
// reads as a selected dialog row. Only a prompt directly under the composer's rule counts.
func withoutComposerEcho(capture, typed string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(typed), "\n")
	lines := strings.Split(capture, "\n")
	afterRule := false
	for n, line := range lines {
		plain := strings.TrimSpace(dialogpresence.PlainLine(line))
		if echo, ok := strings.CutPrefix(plain, "❯ "); ok && afterRule && echo != "" && strings.HasPrefix(first, strings.TrimSpace(echo)) {
			lines[n] = "❯"
		}
		if plain != "" {
			afterRule = strings.Trim(plain, "─") == ""
		}
	}
	return strings.Join(lines, "\n")
}
