package pane

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/streamhub"
)

type fakeHost struct {
	Host     // unimplemented methods panic, so a test names what it reads
	pm       proccontract.ProcessManager
	gate     domain.Status
	snap     domain.InstanceSnapshot
	tail     string
	hasTail  bool
	recorded []string
	altSets  []bool
}

func (h *fakeHost) Manager() proccontract.ProcessManager      { return h.pm }
func (h *fakeHost) WiredManager() proccontract.ProcessManager { return h.pm }
func (h *fakeHost) Started() bool                             { return true }
func (h *fakeHost) Gate() domain.Status                       { return h.gate }
func (h *fakeHost) Snapshot() *domain.InstanceSnapshot        { return &h.snap }
func (h *fakeHost) RecentOutput(int) ([]byte, bool)           { return []byte(h.tail), h.hasTail }
func (h *fakeHost) RecordOutput(content string)               { h.recorded = append(h.recorded, content) }
func (h *fakeHost) SetAltScreenActiveBootstrap(active bool) {
	h.altSets = append(h.altSets, active)
}

type fakePM struct {
	proccontract.ProcessManager
	updated    bool
	content    string
	captureErr error
	redrawAlt  bool
}

func (p fakePM) IsAlive() bool                       { return true }
func (p fakePM) HasSession() bool                    { return true }
func (p fakePM) HasUpdated() (bool, bool, string)    { return p.updated, false, p.content }
func (p fakePM) CapturePaneContent() (string, error) { return p.content, p.captureErr }
func (p fakePM) CapturePaneRedraw(context.Context) (string, bool, bool, error) {
	return "paint", p.redrawAlt, true, nil
}

func TestHasUpdated_should_RecordOutput_OnlyWhenChangedContentIsReturned(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		pm   fakePM
		want []string
	}{
		"changed":          {fakePM{updated: true, content: "new"}, []string{"new"}},
		"unchanged":        {fakePM{content: "old"}, nil},
		"changed, no text": {fakePM{updated: true}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host := &fakeHost{pm: tc.pm, gate: domain.Active}
			New(host).HasUpdated()
			assert.Equal(t, tc.want, host.recorded)
		})
	}
}

func TestPreview_should_FallBackToTheControllerTail_Then_TheCapture(t *testing.T) {
	t.Parallel()
	withTail := &fakeHost{pm: fakePM{content: "capture"}, gate: domain.Active, tail: "tail", hasTail: true}
	got, err := New(withTail).Preview()
	require.NoError(t, err)
	assert.Equal(t, "tail", got, "a backend without a cached screen prefers the controller")

	noController := &fakeHost{pm: fakePM{content: "capture"}, gate: domain.Active}
	got, err = New(noController).Preview()
	require.NoError(t, err)
	assert.Equal(t, "capture", got)

	failing := &fakeHost{pm: fakePM{captureErr: errors.New("gone")}, gate: domain.Active}
	got, err = New(failing).Preview()
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestCapturePaneRedraw_should_SyncTheAltScreenFlag_OnlyWhenStale(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		bootstrapped, active, daemon bool
		want                         []bool
	}{
		"never bootstrapped": {false, false, false, []bool{false}},
		"disagrees":          {true, false, true, []bool{true}},
		"already in step":    {true, true, true, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host := &fakeHost{pm: fakePM{redrawAlt: tc.daemon}, gate: domain.Active}
			host.snap.AltScreenBootstrapped, host.snap.AltScreenActive = tc.bootstrapped, tc.active

			snap, ok, err := New(host).CapturePaneRedraw(context.Background())

			require.NoError(t, err)
			require.True(t, ok)
			assert.Equal(t, streamhub.FullStateSnapshot{Data: "paint", AltScreen: tc.daemon}, snap)
			assert.Equal(t, tc.want, host.altSets)
		})
	}
}

func TestSendKeys_should_Refuse_When_Paused(t *testing.T) {
	t.Parallel()
	err := New(&fakeHost{gate: domain.Paused}).SendKeys("x")
	assert.ErrorContains(t, err, "paused")
}
