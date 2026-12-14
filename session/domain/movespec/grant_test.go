package movespec

import (
	"crypto/ed25519"
	"crypto/rand"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	srcHost   = HostID("host_01JEXAMPLESRC")
	tgtHost   = HostID("host_01JEXAMPLETGT")
	otherHost = HostID("host_01JEXAMPLEOTHER")
	testMove  = MoveID("01J5ZZZZZZZZZZZZZZZZZZZZZZ")
)

type mapKeys map[HostID]ed25519.PublicKey

func (m mapKeys) PublicKey(h HostID) (ed25519.PublicKey, bool) { k, ok := m[h]; return k, ok }

func grantFixture(t *testing.T) (ActivationGrant, ed25519.PrivateKey, mapKeys) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	exp := time.Date(2026, 12, 10, 10, 15, 0, 0, time.UTC)
	return ActivationGrant{
		MoveID: testMove, SessionUUID: goodUUID, From: srcHost, To: tgtHost, Epoch: 3,
		BundleSHA256: strings.Repeat("aa", 32), NotBefore: exp.Add(-DefaultGrantTTL), Expires: exp,
	}, priv, mapKeys{srcHost: pub}
}

func TestVerify_should_ReturnToken_When_GrantIsValidForThisHost(t *testing.T) {
	t.Parallel()
	g, priv, keys := grantFixture(t)
	tok, err := SignGrant(g, priv).Verify(tgtHost, g.Expires.Add(-time.Minute), 0, keys)
	require.NoError(t, err)
	require.True(t, tok.Valid())
	require.NoError(t, tok.Require())
	require.Equal(t, g, tok.Grant())
}

func TestVerify_should_RejectAudienceExpiryAndTamper_When_GrantIsAbused(t *testing.T) {
	t.Parallel()
	g, priv, keys := grantFixture(t)
	signed := SignGrant(g, priv)
	inWindow := g.Expires.Add(-time.Minute)

	_, err := signed.Verify(otherHost, inWindow, 0, keys)
	require.ErrorIs(t, err, ErrAudienceMismatch)

	_, err = signed.Verify(tgtHost, g.Expires.Add(time.Second), 0, keys)
	require.ErrorIs(t, err, ErrGrantExpired)

	_, err = signed.Verify(tgtHost, g.NotBefore.Add(-time.Second), 0, keys)
	require.ErrorIs(t, err, ErrGrantNotYetValid)

	tampered := signed
	tampered.Grant.Epoch = 4
	_, err = tampered.Verify(tgtHost, inWindow, 0, keys)
	require.ErrorIs(t, err, ErrBadSignature)

	_, err = signed.Verify(tgtHost, inWindow, 0, mapKeys{})
	require.ErrorIs(t, err, ErrUnknownSigner)

	wrongPub, _, genErr := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, genErr)
	_, err = signed.Verify(tgtHost, inWindow, 0, mapKeys{srcHost: wrongPub})
	require.ErrorIs(t, err, ErrBadSignature)
}

func TestVerify_should_ToleratePastExpiryWithinSkew_When_SkewAllowanceGiven(t *testing.T) {
	t.Parallel()
	g, priv, keys := grantFixture(t)
	_, err := SignGrant(g, priv).Verify(tgtHost, g.Expires.Add(5*time.Second), 10*time.Second, keys)
	require.NoError(t, err)
}

func TestActivationToken_should_FailRequire_When_NilOrZero(t *testing.T) {
	t.Parallel()
	var nilTok *ActivationToken
	require.ErrorIs(t, nilTok.Require(), ErrNoToken)
	require.ErrorIs(t, (&ActivationToken{}).Require(), ErrNoToken)
	require.False(t, nilTok.Valid())
	require.Equal(t, ActivationGrant{}, (&ActivationToken{}).Grant())
}

func TestUnmarshalSignedGrant_should_RoundTripAndRejectGarbage(t *testing.T) {
	t.Parallel()
	g, priv, keys := grantFixture(t)
	raw, err := SignGrant(g, priv).Marshal()
	require.NoError(t, err)
	got, err := UnmarshalSignedGrant(raw)
	require.NoError(t, err)
	_, err = got.Verify(tgtHost, g.Expires.Add(-time.Minute), 0, keys)
	require.NoError(t, err)

	_, err = UnmarshalSignedGrant([]byte(`{"grant":{"move_id":"bad"},"signature":""}`))
	require.Error(t, err)
	_, err = UnmarshalSignedGrant(append(raw, ' ', '{', '}'))
	require.Error(t, err)
	_, err = UnmarshalSignedGrant(make([]byte, maxGrantBytes+1))
	require.Error(t, err)
}

func TestCanonical_should_DifferWhenFieldBoundaryMoves(t *testing.T) {
	t.Parallel()
	a := ActivationGrant{From: "ab", To: "c"}
	b := ActivationGrant{From: "a", To: "bc"}
	require.NotEqual(t, a.canonical(), b.canonical())
}

func TestMovespec_should_ImportOnlyStandardLibrary(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		require.NoError(t, err)
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			require.Falsef(t, strings.Contains(strings.SplitN(path, "/", 2)[0], "."), "%s imports non-stdlib package %s", name, path)
		}
	}
}
