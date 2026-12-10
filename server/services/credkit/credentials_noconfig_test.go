package credkit

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

type noCredStubSource struct {
	cred Credential
	ok   bool
	err  error
}

func (s noCredStubSource) Name() string { return "stub" }
func (s noCredStubSource) Resolve(context.Context, string) (Credential, bool, error) {
	return s.cred, s.ok, s.err
}

func TestCredentialChain_should_WrapErrNoCredential_When_NoSourceHasOne(t *testing.T) {
	t.Parallel()
	_, err := NewChain(noCredStubSource{}).Resolve(context.Background(), "google")
	assert.True(t, errors.Is(err, ErrNoCredential))
}

func TestCredentialChain_should_NotWrapErrNoCredential_When_ASourceErrored(t *testing.T) {
	t.Parallel()
	_, err := NewChain(noCredStubSource{err: errors.New("keyring locked")}).Resolve(context.Background(), "google")
	assert.Error(t, err)
	assert.False(t, errors.Is(err, ErrNoCredential))
}
