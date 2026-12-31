package writelease

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrEnterWithheld means the text is typed but Enter was held back for a dialog. It matches
// ErrSubmitNotConfirmed. Callers press Enter later with SubmitPendingEnter, never retype.
var ErrEnterWithheld error = enterWithheldError{}

type enterWithheldError struct{}

func (enterWithheldError) Error() string {
	return "the text is typed, but Enter was held back because a dialog needs a person"
}

func (enterWithheldError) Is(target error) bool { return target == ErrSubmitNotConfirmed }

// ErrNothingPending means the composer no longer holds the typed text, so a person has dealt with it.
var ErrNothingPending = errors.New("the composer no longer holds the typed text")

// SubmitPendingEnter presses Enter for text an earlier submit left in the composer.
// It owns and releases lease.
func SubmitPendingEnter(ctx context.Context, inst PaneSubmitter, lease *HeldLease, typed string) error {
	defer lease.Release()
	if err := lease.Check(inst); err != nil {
		return err
	}
	if v, ok := inst.(PaneOwnerVerifier); ok {
		if err := v.VerifyPaneOwner(ctx); err != nil {
			return fmt.Errorf("pane owner not verified, Enter not sent: %w", err)
		}
	}
	if gate := dialogGate(inst, lease, typed); gate != nil {
		if err := gate.CheckSubmit(typed); err != nil {
			return err
		}
	}
	capture, ok := capturePaneBaseline(inst)
	if !ok || !composerHolds(capture, typed) {
		return ErrNothingPending
	}
	return inst.SendKeys(EnterKeySequence)
}

// composerHolds reports whether the last prompt line shows the start of typed, or the
// placeholder Claude Code draws for a long paste.
func composerHolds(capture, typed string) bool {
	first, _, _ := strings.Cut(strings.TrimSpace(typed), "\n")
	lines := strings.Split(capture, "\n")
	for n := len(lines) - 1; n >= 0; n-- {
		line := strings.TrimSpace(strings.ReplaceAll(lines[n], "\u00a0", " "))
		rest, ok := strings.CutPrefix(line, "❯")
		if !ok {
			rest, ok = strings.CutPrefix(line, ">")
		}
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		return rest != "" && (strings.HasPrefix(first, rest) || strings.HasPrefix(rest, first) || strings.HasPrefix(rest, "[Pasted text"))
	}
	return false
}
