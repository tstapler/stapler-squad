package hostclaim

import (
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBodyVerifier_should_PassBytesThrough_When_HashMatches(t *testing.T) {
	t.Parallel()
	v := NewBodyVerifier(strings.NewReader("hello"), HashBody([]byte("hello")))

	got, err := io.ReadAll(v)

	require.NoError(t, err)
	assert.Equal(t, "hello", string(got))
}

func TestBodyVerifier_should_FailAtEOF_When_BytesHashDifferently(t *testing.T) {
	t.Parallel()
	v := NewBodyVerifier(strings.NewReader("hellp"), HashBody([]byte("hello")))

	got, err := io.ReadAll(v)

	var perr *PeerAuthError
	require.ErrorAs(t, err, &perr)
	assert.Equal(t, ReasonBodyMismatch, perr.Reason)
	assert.Equal(t, "hellp", string(got), "bytes are delivered as read; the caller must commit nothing until EOF succeeds")
}

func TestBodyVerifier_should_ConsumeNothing_When_Constructed(t *testing.T) {
	t.Parallel()
	src := &countingReader{r: strings.NewReader("hello")}

	_ = NewBodyVerifier(src, HashBody([]byte("hello")))

	assert.Zero(t, src.n)
}

func TestBodyVerifier_should_FailAtEOF_When_BodyShorterThanClaimed(t *testing.T) {
	t.Parallel()
	v := NewBodyVerifier(strings.NewReader("hel"), HashBody([]byte("hello")))

	_, err := io.ReadAll(v)

	require.Error(t, err)
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}
