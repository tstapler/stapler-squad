package instance

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/writelease"
)

const (
	permissionScreen = " Bash command\n\n   rm -rf build\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel\n"
	rule             = "────────────────────────────────"
	idleScreen       = "⏺ Done.\n\n" + rule + "\n❯ \n" + rule + "\n  ? for shortcuts\n"
)

func TestClaudeComposerAtBottom_should_RecogniseRealIdleAndWorkingScreens(t *testing.T) {
	t.Parallel()
	for _, screen := range []string{
		"done\n\n>\n? for shortcuts\n",
		"* Moonwalking…\n\n> ▌\nesc to interrupt          10% until auto-compact\n",
		"◉ Baked for 10s\n\n> ▌\nPR #66\n",
		"✻ Working\n  ⏵⏵ accept edits on (shift+tab to cycle)\n",
	} {
		assert.True(t, claudeComposerAtBottom(screen), screen)
	}
	for _, screen := range []string{"", "something unfamiliar\n", "? for shortcuts\nApply this change?\n  Yes\n  No\n"} {
		assert.False(t, claudeComposerAtBottom(screen), screen)
	}
}

func TestClaudeComposerAtBottom_should_RecogniseAWrappedDraft_When_TheStatusLineIsCustom(t *testing.T) {
	t.Parallel()
	const status = "\n  main | 42k tokens | $0.10\n"
	for _, draft := range []string{
		"❯ please rename the file and then\n  run every test in the package",
		"> a draft long enough to wrap onto\n  a second row",
	} {
		assert.True(t, claudeComposerAtBottom(rule+"\n"+draft+"\n"+rule+status), draft)
	}
	for _, screen := range []string{
		rule + "\n❯ 1. Yes\n  2. No\n" + rule + status,
		rule + "\nApply this change?\n  Yes\n" + rule + status,
		rule + "\n❯ draft\nnot a continuation row\n" + rule + status,
		rule + "\n❯ draft\n  more\n" + rule + "\na\nb\nc\nd\n",
	} {
		assert.False(t, claudeComposerAtBottom(screen), screen)
	}
}

// echoCapture is a composer holding typed text that reads like a numbered dialog row.
const echoCapture = rule + "\n❯ 1. rename the file\n  2. run the tests\n" + rule + "\n"

func TestWithoutComposerEcho_should_HideOnlyTheTypedComposerLine(t *testing.T) {
	t.Parallel()
	assert.NotContains(t, withoutComposerEcho(echoCapture, "1. rename the file\n2. run the tests"), "❯ 1.")
	assert.Contains(t, withoutComposerEcho(permissionScreen, "1. Yes"), "❯ 1. Yes", "a dialog row is not under a rule")
}

func TestSubmitPrimitives_should_ConsultTheGate_UnlessAPersonTypedTheText(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		screen, content string
		human, refused  bool
	}{
		"text into a permission dialog":  {screen: permissionScreen, content: "1", refused: true},
		"text into an idle composer":     {screen: idleScreen, content: "1"},
		"text into an unreadable screen": {screen: "something unfamiliar\n", content: "1", refused: true},
		"ctrl+c into a dialog":           {screen: permissionScreen, content: writelease.CtrlC},
		"a person typing into a dialog":  {screen: permissionScreen, content: "1", human: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst, sent := newGatedInstance(t, c.screen)
			lease, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterMCP)
			require.True(t, ok)
			if c.human {
				lease.AllowHumanTyped()
			}

			err := writelease.SendKeysWithTimeout(context.Background(), inst, lease, c.content, writelease.DefaultSendKeysTimeout)

			if c.refused {
				assert.ErrorIs(t, err, writelease.ErrDialogPending)
				assert.ErrorIs(t, err, writelease.ErrLeaseBusy, "callers treat it as retry later")
				assert.Zero(t, sent())
			} else {
				require.NoError(t, err)
				assert.Equal(t, 1, sent())
			}
		})
	}
}

type screenPM struct {
	noopProcessManager
	screen string
	writes atomic.Int32
}

func (m *screenPM) CapturePaneContent() (string, error) { return m.screen, nil }
func (m *screenPM) SendKeys(keys string) (int, error) {
	m.writes.Add(1)
	return len(keys), nil
}

func newGatedInstance(t *testing.T, screen string) (*Instance, func() int) {
	t.Helper()
	pm := &screenPM{screen: screen}
	inst := NewWithData(fields.Data{Title: t.Name(), UUID: "uuid-gate", Program: "claude", Status: domain.Active}).
		WithProcessManagerForTest(pm)
	inst.SetDialogGate(func() bool { return true })
	inst.MarkStarted()
	return inst, func() int { return int(pm.writes.Load()) }
}

func TestSubmitPrimitives_should_TypeAsBefore_When_TheGateIsOff(t *testing.T) {
	t.Parallel()
	inst, sent := newGatedInstance(t, permissionScreen)
	inst.SetDialogGate(func() bool { return false })
	lease, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterMCP)
	require.True(t, ok)

	require.NoError(t, writelease.SendKeysWithTimeout(context.Background(), inst, lease, "1", writelease.DefaultSendKeysTimeout))

	assert.Equal(t, 1, sent())
}

// Claude Code writes a non-breaking space after the prompt glyph
// (session/detection/testdata/claude_compacting.txt).
func TestCheckFreeformWrite_should_AllowARealComposer_When_TheStatusLineIsCustom(t *testing.T) {
	t.Parallel()
	const nbsp, status = "\u00a0", "\n  main | 42k tokens | $0.10\n  2 MCP servers | opus\n"
	for name, composer := range map[string]string{
		"empty":       "❯" + nbsp,
		"placeholder": "❯" + nbsp + `Try "fix lint errors"`,
		"draft":       "❯" + nbsp + "please rename the file and then\n  run every test",
		"coloured":    "\x1b[38;5;244m❯\x1b[0m" + nbsp + "\x1b[2mTry \"fix lint errors\"\x1b[0m",
	} {
		inst, _ := newGatedInstance(t, "⏺ Done.\n\n"+rule+"\n"+composer+"\n"+rule+status)
		assert.NoError(t, inst.CheckFreeformWrite(), name)
		assert.NoError(t, inst.CheckSubmit("please rename the file and then"), name)
	}
	inst, _ := newGatedInstance(t, strings.ReplaceAll(permissionScreen, "❯ ", "❯"+nbsp))
	assert.ErrorIs(t, inst.CheckFreeformWrite(), writelease.ErrDialogPending)
}

func TestWaitingOnPerson_should_NeedPositiveEvidence(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		screen string
		want   bool
	}{
		"dialog":              {" Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel\n", true},
		"dialog under a rule": {rule + "\n Proceed?\n ❯ 1. Yes\n   2. No\n" + rule + "\n", true},
		"numbered draft":      {echoCapture + "  my status\n", false},
		"unrecognised layout": {"Segmentation fault\n", false},
		"empty pane":          {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst, _ := newGatedInstance(t, tc.screen)

			assert.Equal(t, tc.want, inst.WaitingOnPerson())
		})
	}
}
