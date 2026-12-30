package access

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/server/middleware"
)

func TestHumanTypedWrite_should_TrustOnlyTheOwner_When_OwnerOnlyIsOn(t *testing.T) {
	t.Parallel()
	owner := middleware.ContextWithOwnerSession(context.Background())
	noSignIn := context.WithValue(context.Background(), requestRecordKey{}, RequestRecord{AuthMode: AuthModeNone})

	assert.True(t, humanTypedWrite(owner, true))
	assert.True(t, humanTypedWrite(noSignIn, false))
	assert.False(t, humanTypedWrite(noSignIn, true))
	assert.False(t, humanTypedWrite(context.Background(), false), "in-process callers are not a person typing")
}
