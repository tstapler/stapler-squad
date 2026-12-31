package writelease

// CtrlC can only cancel or deny, so it is never held back by a dialog.
const CtrlC = "\x03"

// ErrEnterWithheld means the text is typed but Enter was held back for a dialog. It matches
// ErrSubmitNotConfirmed. Nothing presses Enter later or retypes: callers report it.
var ErrEnterWithheld error = enterWithheldError{}

type enterWithheldError struct{}

func (enterWithheldError) Error() string {
	return "the text is typed, but Enter was held back because a dialog needs a person"
}

func (enterWithheldError) Is(target error) bool { return target == ErrSubmitNotConfirmed }

// ErrDialogPending means nothing was typed because a permission or question dialog may be
// waiting for a person. It matches ErrLeaseBusy, so callers retry later without counting
// an attempt.
var ErrDialogPending error = dialogPendingError{}

type dialogPendingError struct{}

func (dialogPendingError) Error() string {
	return "a permission or question dialog may be waiting for a person, so nothing was typed"
}

func (dialogPendingError) Is(target error) bool { return target == ErrLeaseBusy }

// DialogGate is optionally implemented by PaneSubmitters; *instance.Instance does. The
// submit primitives consult it unless the lease is marked AllowHumanTyped, so a new
// automated writer is covered without doing anything.
type DialogGate interface {
	// CheckFreeformWrite returns ErrDialogPending when free text must not be typed now.
	CheckFreeformWrite() error
	// CheckSubmit is the recheck before Enter, with typed already in the composer.
	CheckSubmit(typed string) error
}

// AllowHumanTyped exempts this lease's writes from the dialog gate: a person typed the
// text and sees the pane. Only request handlers that identified that person may call it.
func (l *HeldLease) AllowHumanTyped() {
	if l != nil {
		l.humanTyped = true
	}
}

// HumanTyped reports whether AllowHumanTyped was called.
func (l *HeldLease) HumanTyped() bool { return l != nil && l.humanTyped }

// dialogGate is the gate that applies to a write of content under lease, or nil.
func dialogGate(target any, lease *HeldLease, content string) DialogGate {
	gate, ok := target.(DialogGate)
	if !ok || lease.HumanTyped() || content == CtrlC {
		return nil
	}
	return gate
}
