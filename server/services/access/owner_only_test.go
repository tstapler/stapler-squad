package access

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/server/middleware"
)

func TestHumanTypedWrite_should_TrustOnlyASignedInOwner(t *testing.T) {
	t.Parallel()
	noSignIn := context.WithValue(context.Background(), requestRecordKey{}, RequestRecord{AuthMode: AuthModeNone})

	assert.True(t, HumanTypedWrite(middleware.ContextWithOwnerSession(context.Background())))
	assert.False(t, HumanTypedWrite(noSignIn), "a listener without sign-in cannot tell an agent from a person")
	assert.False(t, HumanTypedWrite(context.Background()), "in-process callers are not a person typing")
}
