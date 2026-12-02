package pane

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/streamhub"
)

type fakeHost struct {
	Host      // unimplemented methods panic, so a test names what it reads
	pm        proccontract.ProcessManager
	gate      domain.Status
	snap      domain.InstanceSnapshot
	tail      string
	hasTail   bool
	unstarted bool
	recorded  []string
	altSets   []bool
}

func (h *fakeHost) Manager() proccontract.ProcessManager      { return h.pm }
func (h *fakeHost) WiredManager() proccontract.ProcessManager { return h.pm }
func (h *fakeHost) Started() bool                             { return !h.unstarted }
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
	sent       *[]string
}

func (p fakePM) SendKeys(keys string) (int, error) {
	*p.sent = append(*p.sent, "SendKeys")
	return len(keys), nil
}

func (p fakePM) SendInputViaControlMode(context.Context, []byte) error {
	*p.sent = append(*p.sent, "SendInputViaControlMode")
	return nil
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

func TestInputPrimitives_should_RefuseBeforeTouchingThePane_When_PausedOrNotStarted(t *testing.T) {
	t.Parallel()
	inputs := map[string]func(Terminal) error{
		"SendKeys":  func(tm Terminal) error { return tm.SendKeys("x") },
		"SendKeysN": func(tm Terminal) error { _, err := tm.SendKeysN("x"); return err },
		"SendInputViaControlMode": func(tm Terminal) error {
			return tm.SendInputViaControlMode(context.Background(), []byte("x"))
		},
	}
	for name, send := range inputs {
		for state, host := range map[string]func(sent *[]string) *fakeHost{
			"paused":      func(sent *[]string) *fakeHost { return &fakeHost{pm: fakePM{sent: sent}, gate: domain.Paused} },
			"not started": func(sent *[]string) *fakeHost { return &fakeHost{pm: fakePM{sent: sent}, unstarted: true} },
		} {
			t.Run(name+"/"+state, func(t *testing.T) {
				t.Parallel()
				var sent []string
				assert.Error(t, send(New(host(&sent))))
				assert.Empty(t, sent, "a refused input must not reach the pane")
			})
		}
		t.Run(name+"/active", func(t *testing.T) {
			t.Parallel()
			var sent []string
			require.NoError(t, send(New(&fakeHost{pm: fakePM{sent: &sent}, gate: domain.Active})))
			assert.Len(t, sent, 1)
		})
	}
}

func TestWriteToPTY_should_Refuse_When_NotStarted(t *testing.T) {
	t.Parallel()
	var sent []string
	_, err := New(&fakeHost{pm: fakePM{sent: &sent}, unstarted: true}).WriteToPTY([]byte("x"))
	assert.Error(t, err)
	assert.Empty(t, sent)

	n, err := New(&fakeHost{pm: fakePM{sent: &sent}}).WriteToPTY([]byte("xy"))
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Equal(t, []string{"SendKeys"}, sent)
}

type adoptingPM struct {
	fakePM
	err error
}

func (p adoptingPM) AdoptForViewing(context.Context) error { return p.err }

func TestPrepareRetainedTerminalView_should_NeverEnterTheRestorePath_ForAnArchivedView(t *testing.T) {
	t.Parallel()
	archivedAt := time.Now()
	adoptErr := errors.New("adopt failed")
	cases := map[string]struct {
		pm          proccontract.ProcessManager
		status      domain.Status
		archived    bool
		wantHandled bool
		wantErr     error
	}{
		"archived, backend cannot adopt":     {fakePM{}, domain.Active, true, true, nil},
		"stopped, backend cannot adopt":      {fakePM{}, domain.Stopped, false, false, nil},
		"active and live":                    {adoptingPM{err: adoptErr}, domain.Active, false, false, nil},
		"archived, adopted":                  {adoptingPM{}, domain.Active, true, true, nil},
		"stopped, adopt failure is returned": {adoptingPM{err: adoptErr}, domain.Stopped, false, true, adoptErr},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host := &fakeHost{pm: tc.pm}
			host.snap.Status = tc.status
			if tc.archived {
				host.snap.ArchivedAt = &archivedAt
			}

			handled, err := New(host).PrepareRetainedTerminalView(context.Background())

			assert.Equal(t, tc.wantHandled, handled)
			assert.ErrorIs(t, err, tc.wantErr)
		})
	}
}
