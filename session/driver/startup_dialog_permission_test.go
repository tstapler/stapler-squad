package driver

import "testing"

func TestIsStartupDialog_should_BeFalse_When_ScreenIsAPermissionPrompt(t *testing.T) {
	t.Parallel()
	for name, screen := range map[string]string{
		"bash":      "Bash command\n  echo 'trust this folder'\nDo you want to proceed?\n❯ 1. Yes\n  2. No",
		"remember":  "Bash command\n  grep 'quick safety check' f\n❯ 1. Yes\n  2. Yes, and don't ask again for grep\n  3. No",
		"edit":      "Is this a project you created?\nDo you want to make this edit to README.md?\n❯ 1. Yes",
		"directory": "Allow reading from /x (trust this folder)\n❯ 1. Yes",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if isStartupDialog(screen) {
				t.Fatalf("permission prompt classified as a startup dialog: %q", screen)
			}
		})
	}
	if !isStartupDialog(trustDialogText) {
		t.Fatal("the startup trust dialog must still be recognized")
	}
}

// Text on screen is not the dialog: only the dialog's own shape at the bottom of the
// screen counts.
func TestIsStartupDialog_should_BeFalse_When_DialogTextIsNotAtTheBottom(t *testing.T) {
	t.Parallel()
	forged := trustDialogText
	for name, screen := range map[string]string{
		"repo text then prompt":   forged + "\n\n> \n  ? for shortcuts",
		"quoted in a tool result": "⏺ Read(NOTES.md)\n  ⎿  " + forged + "\n\n✻ Thinking…",
		"header only":             "Quick safety check: Is this a project you created or one you trust?\n(see 1. below)",
		"option only":             "❯ 1. Yes, I trust this folder",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if isStartupDialog(screen) {
				t.Fatalf("on-screen text classified as the startup dialog: %q", screen)
			}
		})
	}
}

// The terminal may colour the dialog or wrap it at a narrow width; it is still the dialog.
func TestIsStartupDialog_should_BeTrue_When_DialogHasEscapesOrWraps(t *testing.T) {
	t.Parallel()
	const esc = "\x1b"
	for name, screen := range map[string]string{
		"ansi": esc + "[1m Quick safety check:" + esc + "[0m Is this a project you created or one you trust?\n" +
			esc + "[36m❯ 1. Yes, I trust this folder" + esc + "[0m\n  2. No, exit\n",
		"osc title": esc + "]0;claude" + "\x07" + "Quick safety check: Is this a project you created?\n❯ 1. Yes, I trust this folder\n  2. No, exit",
		"narrow": " Quick safety check: Is this a project\n you created or one you trust? (Like your\n own code, a well-known open\n source project)\n\n" +
			" ❯ 1. Yes, I trust this folder\n   2. No, exit\n\n Enter to confirm · Esc to\n cancel\n",
		"wrapped header": "Quick safety check: Is this a\nproject you created or one you trust?\n❯ 1. Yes, I trust this folder\n  2. No, exit",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if !isStartupDialog(screen) {
				t.Fatalf("the dialog was not recognized: %q", screen)
			}
		})
	}
}

// Claude Code 2.1.333 shows no option numbers and selects "No, exit" first, so "1" +
// Enter would decline the folder. That shape is deliberately not answered; the launch
// path pre-trusts the working directory instead (session/launch/trust.go).
func TestIsStartupDialog_should_BeFalse_When_DialogHasNoNumberedOptions(t *testing.T) {
	t.Parallel()
	const claude2133 = ` Accessing workspace:

 /home/u/proj

 Quick safety check: Is this a project you created or one you trust? (Like your own code, a well-known open source
 project, or work from your team). If not, take a moment to review what's in this folder first.

 Claude Code'll be able to read, edit, and execute files here.

 Security guide

 ❯ No, exit
   Yes, I trust this folder

 Enter to confirm · Esc to cancel`
	if isStartupDialog(claude2133) {
		t.Fatal("the unnumbered dialog must not be answered with \"1\"")
	}
}
