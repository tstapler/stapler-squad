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
