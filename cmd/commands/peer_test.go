package commands

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/session/peertrust"
)

type peerFlagOn struct{}

func (peerFlagOn) PeerWriteChannelEnabled() bool { return true }

func testEnv(t *testing.T, stdin string, terminal bool) *peerEnv {
	t.Helper()
	return &peerEnv{
		Dir: t.TempDir(), Now: time.Now, Stdin: strings.NewReader(stdin),
		IsTerminal:  func() bool { return terminal },
		ReadSecret:  func() (string, error) { return "", errors.New("no tty") },
		OwnPin:      "pin-S",
		ObservedPin: func(context.Context, string) (string, error) { return "pin-T", nil },
	}
}

func runPeer(t *testing.T, env *peerEnv, args ...string) (string, error) {
	t.Helper()
	cmd := newPeerCmd(env)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return out.String(), err
}

// startTarget runs a peer host (advertisement + pairing routes) over TLS and returns its env.
func startTarget(t *testing.T) (*peerEnv, string) {
	t.Helper()
	env := testEnv(t, "", false)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	id, reg, err := env.identityAndRegistry()
	require.NoError(t, err)
	trust, err := env.trust()
	require.NoError(t, err)
	offers, err := env.offers()
	require.NoError(t, err)
	mux := http.NewServeMux()
	serverauth.RegisterHostAdvertisementRoute(mux, id, reg, nil, []string{"192.0.2.10:8444"})
	serverauth.RegisterPeerPairRoute(mux, serverauth.PeerPairDeps{
		Identity: id, Registry: reg, Trust: trust, Offers: offers, Flags: peerFlagOn{},
		TLSPin: func() string { return "pin-T" }, ProcessStart: time.Now().Add(-time.Hour), Now: time.Now,
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = ln
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return env, addr
}

func pendingPeer(t *testing.T, env *peerEnv) (string, peertrust.Fingerprint) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	trust, err := env.trust()
	require.NoError(t, err)
	_, err = trust.Observe(peertrust.ObserveInput{HostID: "host_01JEXAMPLETGT", PublicKey: pub}, time.Now())
	require.NoError(t, err)
	return "host_01JEXAMPLETGT", peertrust.FingerprintOf(pub)
}

func TestApprove_should_RequireTerminal_When_StdinIsNotATTY(t *testing.T) {
	t.Parallel()
	env := testEnv(t, "anything\n", false)
	id, fp := pendingPeer(t, env)

	_, err := runPeer(t, env, "approve", id)

	require.ErrorContains(t, err, "approval requires an interactive terminal")
	p, _, _ := mustTrust(t, env).Get(id)
	assert.Equal(t, peertrust.StatePending, p.State)
	_ = fp
}

func mustTrust(t *testing.T, env *peerEnv) *peertrust.Store {
	t.Helper()
	s, err := env.trust()
	require.NoError(t, err)
	return s
}

func TestApprove_should_ApproveAndPrintFingerprint_When_TypedValueMatches(t *testing.T) {
	t.Parallel()
	env := testEnv(t, "", true)
	id, fp := pendingPeer(t, env)
	env.Stdin = strings.NewReader(fp.Display() + "\n")

	out, err := runPeer(t, env, "approve", id)

	require.NoError(t, err)
	p, _, _ := mustTrust(t, env).Get(id)
	assert.Equal(t, peertrust.StateApproved, p.State)
	assert.True(t, p.MayMoveToPeer && p.MayAcceptFromPeer)
	assert.Contains(t, out, fp.Display())
	assert.Less(t, strings.Index(out, "Type the fingerprint"), strings.Index(out, fp.Display()), "fingerprint is printed only after the comparison")
}

func TestApprove_should_RejectMismatchedFingerprint_When_KeyGroundToCollidingPrefix(t *testing.T) {
	t.Parallel()
	env := testEnv(t, "", true)
	id, fp := pendingPeer(t, env)
	real := fp.Hex()[:24] + strings.Repeat("0", 40)
	env.Stdin = strings.NewReader(real + "\n")
	var denied []string
	env.OnDenied = func(r string) { denied = append(denied, r) }

	_, err := runPeer(t, env, "approve", id)

	require.ErrorContains(t, err, "fingerprint_mismatch")
	p, _, _ := mustTrust(t, env).Get(id)
	assert.Equal(t, peertrust.StatePending, p.State)
	assert.Equal(t, []string{"fingerprint_mismatch"}, denied)
}

func TestApprove_should_NarrowDirection_When_FlagGiven(t *testing.T) {
	t.Parallel()
	env := testEnv(t, "", true)
	id, fp := pendingPeer(t, env)
	env.Stdin = strings.NewReader(fp.Hex() + "\n")

	_, err := runPeer(t, env, "approve", id, "--direction", "send")

	require.NoError(t, err)
	p, _, _ := mustTrust(t, env).Get(id)
	assert.True(t, p.MayMoveToPeer)
	assert.False(t, p.MayAcceptFromPeer)
}

func TestApprove_should_ComparePendingFingerprintOnlyAgainstTypedValue_When_ListOutputPrintedEarlier(t *testing.T) {
	t.Parallel()
	env := testEnv(t, "", true)
	id, fp := pendingPeer(t, env)
	listed, err := runPeer(t, env, "list")
	require.NoError(t, err)
	require.Contains(t, listed, fp.Display())
	// An attacker-controlled value the list showed earlier is the pending key's own; typing a
	// different value (from another console) must not be satisfied by it.
	env.Stdin = strings.NewReader(strings.Repeat("ab", 32) + "\n")

	_, err = runPeer(t, env, "approve", id)

	require.ErrorContains(t, err, "fingerprint_mismatch")
}

func TestList_should_LabelFingerprintsDisplayOnly_When_TwoPeersPresent(t *testing.T) {
	t.Parallel()
	env := testEnv(t, "", true)
	id, fp := pendingPeer(t, env)
	pub2, _, _ := ed25519.GenerateKey(nil)
	tr := mustTrust(t, env)
	_, err := tr.ApprovePaired(peertrust.ObserveInput{HostID: "host_01OTHER", PublicKey: pub2}, time.Now())
	require.NoError(t, err)

	out, err := runPeer(t, env, "list", "--json")
	require.NoError(t, err)
	var rows []peerListRow
	require.NoError(t, json.Unmarshal([]byte(out), &rows))
	require.Len(t, rows, 2)
	states := map[string]string{}
	for _, r := range rows {
		assert.True(t, r.FingerprintDisplay)
		states[r.HostID] = r.State
	}
	assert.Equal(t, map[string]string{id: "pending", "host_01OTHER": "approved"}, states)
	table, err := runPeer(t, env, "list")
	require.NoError(t, err)
	assert.Contains(t, table, peerListFooter)
	assert.Contains(t, table, fp.Display())
}

func TestRevoke_should_MarkPeerRevoked(t *testing.T) {
	t.Parallel()
	env := testEnv(t, "", true)
	id, _ := pendingPeer(t, env)

	_, err := runPeer(t, env, "revoke", id)

	require.NoError(t, err)
	p, _, _ := mustTrust(t, env).Get(id)
	assert.Equal(t, peertrust.StateRevoked, p.State)
}

func TestPair_should_RejectCodeInArgv(t *testing.T) {
	t.Parallel()
	env := testEnv(t, "", true)

	_, err := runPeer(t, env, "pair", "127.0.0.1:1", "--code", "ABCDE")

	require.ErrorContains(t, err, "--code is not accepted")
}

func TestPeerAdd_should_ListBothHostsPending_When_PeerReachable(t *testing.T) {
	t.Parallel()
	target, addr := startTarget(t)
	src := testEnv(t, "", true)
	src.OwnAddresses = []string{"203.0.113.9:8444"}

	out, err := runPeer(t, src, "add", addr)

	require.NoError(t, err)
	assert.Contains(t, out, "Display only: compare with the other host's console, do not trust this value")
	sp, err := mustTrust(t, src).List()
	require.NoError(t, err)
	require.Len(t, sp, 1)
	assert.Equal(t, peertrust.StatePending, sp[0].State)
	_, reg, _ := target.identityAndRegistry()
	assert.Len(t, reg.Snapshot(), 1, "the target registry lists the source")
}

func TestPair_should_ApproveBothHosts_When_CodeFromPairOffer(t *testing.T) {
	t.Parallel()
	target, addr := startTarget(t)
	offerOut, err := runPeer(t, target, "pair-offer")
	require.NoError(t, err)
	code := strings.TrimSpace(strings.Split(strings.Split(offerOut, "Pairing code: ")[1], "\n")[0])
	src := testEnv(t, code+"\n", true)
	src.OwnAddresses = []string{"203.0.113.9:8444"}

	out, err := runPeer(t, src, "pair", addr, "--code-stdin")

	require.NoError(t, err, out)
	sp, _ := mustTrust(t, src).List()
	require.Len(t, sp, 1)
	assert.Equal(t, peertrust.StateApproved, sp[0].State)
	assert.Equal(t, "pin-T", sp[0].ApprovedPin)
	tp, _ := mustTrust(t, target).List()
	require.Len(t, tp, 1)
	assert.Equal(t, peertrust.StateApproved, tp[0].State)
	assert.NotContains(t, out, code)
}

func TestPair_should_ApproveNothing_When_WireCertificateDiffersFromPeerPin(t *testing.T) {
	t.Parallel()
	target, addr := startTarget(t)
	offerOut, _ := runPeer(t, target, "pair-offer")
	code := strings.TrimSpace(strings.Split(strings.Split(offerOut, "Pairing code: ")[1], "\n")[0])
	src := testEnv(t, code+"\n", true)
	src.OwnAddresses = []string{"203.0.113.9:8444"}
	src.ObservedPin = func(context.Context, string) (string, error) { return "relay-pin", nil }

	_, err := runPeer(t, src, "pair", addr, "--code-stdin")

	require.ErrorContains(t, err, "pairing_transcript_mismatch")
	sp, _ := mustTrust(t, src).List()
	for _, p := range sp {
		assert.NotEqual(t, peertrust.StateApproved, p.State)
	}
	tp, _ := mustTrust(t, target).List()
	assert.Empty(t, tp, "the target approved nobody")
}

func TestVerifyPeerProof_should_RejectForgedProof_When_MACDoesNotMatchTranscript(t *testing.T) {
	t.Parallel()
	key, err := peertrust.MACKey("ABCDEFGHJKMNPQRSTVWXYZ0123")
	require.NoError(t, err)
	tr := peertrust.Transcript{SID: "a", TID: "b", NS: []byte{1}, NT: []byte{2}}

	require.NoError(t, verifyPeerProof(key, tr, peertrust.ProofT(key, tr)))
	require.ErrorContains(t, verifyPeerProof(key, tr, []byte("forged")), "pairing_transcript_mismatch")
	other := tr
	other.TPin = "relay"
	require.Error(t, verifyPeerProof(key, other, peertrust.ProofT(key, tr)))
}

// A bare CLI invocation has no listener of its own to advertise; it must still send an address the
// peer's registry accepts, or every `peer add`/`pair` from a default env is a 400.
func TestPeerAdd_should_BeAccepted_When_NoOwnAddressesConfigured(t *testing.T) {
	t.Parallel()
	target, addr := startTarget(t)
	src := testEnv(t, "", true)
	src.Hostname = func() (string, error) { return "laptop.example.test", nil }

	_, err := runPeer(t, src, "add", addr)

	require.NoError(t, err)
	_, reg, _ := target.identityAndRegistry()
	require.Len(t, reg.Snapshot(), 1)
	assert.Equal(t, []string{"laptop.example.test:8444"}, reg.Snapshot()[0].AdvertisedAddress)
}
