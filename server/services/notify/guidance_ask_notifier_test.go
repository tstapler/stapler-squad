package notify

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session/domain"
)

// Built at run time so the source holds no token-shaped literal.
var askTestSecret = "ghp_" + strings.Repeat("a1B2", 9)

func askRow(t *testing.T, prompts ...string) *domain.GuidanceRequestData {
	t.Helper()
	spec := domain.AskSpec{Title: "Release " + askTestSecret}
	for i, p := range prompts {
		spec.Questions = append(spec.Questions, domain.AskQuestion{ID: string(rune('a' + i)), Kind: domain.AskKindText, Prompt: p})
	}
	specJSON, _, err := spec.Encode()
	require.NoError(t, err)
	item := uuid.New()
	return &domain.GuidanceRequestData{ID: "r1", ItemID: &item, QuestionText: spec.Title, AskVersion: domain.AskSpecVersion, AskSpecJSON: specJSON}
}

// announce runs the notifier once and returns what reached the bus and Slack.
func announce(t *testing.T, d *domain.GuidanceRequestData) (ev *events.Event, lines []string, path string) {
	t.Helper()
	bus := events.NewEventBus(4)
	ch, _ := bus.Subscribe(context.Background())
	guidanceCreatedNotifier(bus, func(_ context.Context, _ string, l []string, p string) { lines, path = l, p })(context.Background(), d)
	return <-ch, lines, path
}

func TestGuidanceCreatedNotifier_should_BuildTextFromTheSpec_When_AskIsBatched(t *testing.T) {
	t.Parallel()
	long := "Is " + askTestSecret + " still needed?\n3. forged line " + strings.Repeat("x", 200)

	ev, lines, path := announce(t, askRow(t, "Which database?", long))

	assert.Equal(t, "2 questions waiting for your answer", ev.NotificationTitle)
	require.Len(t, lines, 3)
	assert.Equal(t, "1. Which database?", lines[1])
	assert.True(t, strings.HasPrefix(lines[2], "2. Is "))
	assert.LessOrEqual(t, len([]rune(lines[2])), len("2. ...")+maxAskNoticePromptLen)
	assert.Equal(t, strings.Join(lines, "\n"), ev.NotificationMessage)
	assert.NotContains(t, ev.NotificationMessage, askTestSecret)
	assert.Equal(t, "/review-queue?ask=r1", path)
	assert.Equal(t, "r1", ev.NotificationMetadata[MetaAskID])
}

func TestGuidanceCreatedNotifier_should_KeepEveryPrompt_When_AskIsFull(t *testing.T) {
	t.Parallel()
	prompts := make([]string, domain.MaxAskQuestions)
	for i := range prompts {
		prompts[i] = strings.Repeat("y", 900)
	}

	ev, _, _ := announce(t, askRow(t, prompts...))

	assert.Contains(t, ev.NotificationMessage, "\n8. ")
}

func TestGuidanceCreatedNotifier_should_AnnounceTheTitleOnly_When_SpecIsUnreadable(t *testing.T) {
	t.Parallel()
	d := askRow(t, "q")
	d.AskSpecJSON = "{"

	ev, lines, path := announce(t, d)

	assert.Equal(t, "Questions waiting for your answer", ev.NotificationTitle)
	require.Len(t, lines, 1)
	assert.NotContains(t, lines[0], askTestSecret)
	assert.Equal(t, "/review-queue?ask=r1", path)
}

func TestNotifyGuidance_should_PostOneLinePerPrompt(t *testing.T) {
	t.Parallel()
	srv, ch := startCapturingSlackServer(t)

	NewSlackNotifier().notifyGuidance(context.Background(), slackConfigFor(t, srv.URL),
		"2 questions waiting for your answer", []string{"Title", "1. <!here>\nforged", "2. b"}, "http://dash", "/review-queue?ask=r1")

	body := string(waitForCapturedRequest(t, ch).body)
	assert.Contains(t, body, `Title\n1. `)
	assert.Contains(t, body, `forged\n2. b`)
	assert.NotContains(t, body, `\nforged`)
	assert.NotContains(t, body, "<!here>")
	assert.Contains(t, body, "http://dash/review-queue?ask=r1")
}
