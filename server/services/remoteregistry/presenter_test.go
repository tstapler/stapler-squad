package remoteregistry

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

type presentingTransport struct {
	*fakeTransport
	key      ssh.PublicKey
	inflight func() int
	seen     int
}

func (p *presentingTransport) PresentHostKey(context.Context) (ssh.PublicKey, error) {
	p.seen = p.inflight()
	return p.key, nil
}

func TestLeasedTransport_should_ForwardPresentHostKeyAsInflightWork_When_KindCanPresent(t *testing.T) {
	t.Parallel()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := ssh.NewPublicKey(pub)
	require.NoError(t, err)
	inner := &presentingTransport{fakeTransport: newFakeTransport(), key: key}
	leased := newLeasedTransport(inner)
	inner.inflight = func() int { return inflightOf(leased) }

	var tr Transport = leased
	got, err := tr.(HostKeyPresenter).PresentHostKey(context.Background())

	require.NoError(t, err)
	assert.Equal(t, key.Marshal(), got.Marshal())
	assert.Equal(t, 1, inner.seen, "the wrapper start counts as in-flight work so a drain waits for it")
	assert.Equal(t, 0, inflightOf(leased), "released afterwards")
}

func TestLeasedTransport_should_ReturnErrNoHostKeyPresenter_When_KindCannotPresent(t *testing.T) {
	t.Parallel()
	var tr Transport = newLeasedTransport(newFakeTransport())

	_, err := tr.(HostKeyPresenter).PresentHostKey(context.Background())

	require.ErrorIs(t, err, ErrNoHostKeyPresenter)
}
