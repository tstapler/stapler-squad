package writelease_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/writelease"
)

// recheckPane never changes, and its gate refuses Enter from the refuseFrom'th recheck.
type recheckPane struct {
	owner              string
	sent               []string
	checks, refuseFrom int
}

func (p *recheckPane) LeaseOwnerUUID() string     { return p.owner }
func (p *recheckPane) SendKeys(keys string) error { p.sent = append(p.sent, keys); return nil }
func (p *recheckPane) HasUpdated() (bool, bool)   { return false, false }
func (p *recheckPane) CheckFreeformWrite() error  { return nil }
func (p *recheckPane) CheckSubmit(string) error {
	p.checks++
	if p.checks >= p.refuseFrom {
		return writelease.ErrDialogPending
	}
	return nil
}

func TestSubmitDriverContent_should_RecheckBeforeEveryEnter(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		refuseFrom int
		sent       []string
		withheld   bool
	}{
		"before the first Enter": {1, []string{"hi"}, true},
		"before the retry":       {2, []string{"hi", "\r"}, false},
	} {
		var slot writelease.Slot
		holder := &fakeHolder{seed: name}
		lease, ok := slot.Try(holder, writelease.LeaseWriterOther)
		require.True(t, ok)
		pane := &recheckPane{owner: slot.Owner(holder), refuseFrom: tc.refuseFrom}

		err := writelease.SubmitDriverContent(context.Background(), pane, lease, "hi", time.Millisecond, 5*time.Millisecond)

		assert.ErrorIs(t, err, writelease.ErrSubmitNotConfirmed, name)
		assert.Equal(t, tc.withheld, errors.Is(err, writelease.ErrEnterWithheld), name)
		assert.Equal(t, tc.sent, pane.sent, name)
	}
}
