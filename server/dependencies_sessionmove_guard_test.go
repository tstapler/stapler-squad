package server

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

type stubInFlight struct {
	held bool
	err  error
}

func (s stubInFlight) HasInFlightMove(context.Context, string) (bool, error) { return s.held, s.err }

func TestMoveHoldsSession_should_FollowTheStore_And_FailClosed(t *testing.T) {
	t.Parallel()
	assert.True(t, moveHoldsSession(stubInFlight{held: true})("u"))
	assert.False(t, moveHoldsSession(stubInFlight{})("u"))
	assert.True(t, moveHoldsSession(stubInFlight{err: errors.New("db down")})("u"), "unknown must read as held")
	assert.False(t, moveHoldsSession(stubInFlight{held: true})(""), "no uuid, nothing to hold")
}
