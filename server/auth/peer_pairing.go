package auth

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/peertrust"
)

// maxPeerPairBody caps a pairing POST; the endpoint is exempt from the passkey wall.
const maxPeerPairBody = 8 << 10

// PairFlagReader is the consumer-side port for the peer_write_channel flag.
type PairFlagReader interface {
	PeerWriteChannelEnabled() bool
}

// PeerPairDeps are the collaborators of the pairing endpoint.
type PeerPairDeps struct {
	Identity hostclaim.HostIdentity
	Registry *hostclaim.HostRegistry
	Trust    *peertrust.Store
	Offers   *peertrust.OfferStore
	Flags    PairFlagReader
	TLSPin   func() string // this host's TLS leaf pin
	// TLSPinFor, when set, wins over TLSPin: it returns the pin of the leaf served on the
	// connection that carried the request (a loopback tunnel is served a different leaf).
	TLSPinFor    func(*http.Request) string
	ProcessStart time.Time
	Now          func() time.Time
	// OnDenied is the peer_approval_denied_total{reason} hook.
	OnDenied func(reason string)
	// OnRejected is the peer_signature_rejected_total{reason} hook.
	OnRejected func(reason string)
}

type pairRequest struct {
	Phase       string `json:"phase"`
	SPub        []byte `json:"s_pub"`
	SPin        string `json:"s_pin"`
	NonceS      []byte `json:"n_s"`
	NonceT      []byte `json:"n_t"`
	DisplayName string `json:"display_name"`
	MACS        []byte `json:"mac_s"`
}

type pairHelloResponse struct {
	HostID    string `json:"host_id"`
	PublicKey []byte `json:"public_key"`
	TLSPin    string `json:"tls_pin"`
	NonceT    []byte `json:"nonce_t"`
}

type pairProveResponse struct {
	MACT []byte `json:"mac_t"`
}

// anyEnrolledHost lets pairing run before approval: enrolment is what makes a sender
// known, and the MAC over the one-time code is what authorises it.
type anyEnrolledHost struct{}

func (anyEnrolledHost) AllowAcceptFrom(hostclaim.HostID) (bool, string) { return true, "" }

// RegisterPeerPairRoute serves POST /internal/peer-pair (ADR-001 pairing). Phase "hello"
// returns this host's key, pin and the one-time nonce n_T; phase "prove" verifies the
// initiator's transcript MAC, approves it in both directions and answers with this host's MAC.
// Requests are v2-signed; with peer_write_channel off the route answers 404.
func RegisterPeerPairRoute(mux *http.ServeMux, d PeerPairDeps) {
	nonces := hostclaim.NewNonceCache(hostclaim.NonceCacheConfig{GlobalCap: 1000, PerHostQuota: 50, TTL: 2 * 30 * time.Second})
	mux.HandleFunc("POST "+hostclaim.PeerPairPath, func(w http.ResponseWriter, r *http.Request) {
		if d.Flags == nil || !d.Flags.PeerWriteChannelEnabled() {
			http.NotFound(w, r)
			return
		}
		now := d.Now()
		body := http.MaxBytesReader(w, r.Body, maxPeerPairBody)
		sender, verifier, err := d.Registry.AuthorizePeerRequestV2(hostclaim.InboundV2{
			Header: r.Header, Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery, Body: body, Now: now,
		}, hostclaim.V2Config{
			Self: d.Identity.ID, Nonces: nonces, Gate: anyEnrolledHost{}, Policy: hostclaim.DefaultSigVersionPolicy(),
			ProcessStart: d.ProcessStart, OnReject: d.OnRejected,
		})
		if err != nil {
			var perr *hostclaim.PeerAuthError
			if errors.As(err, &perr) {
				http.Error(w, perr.Reason+": "+perr.Message, perr.Status)
				return
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		raw, err := io.ReadAll(verifier)
		if err != nil {
			http.Error(w, "body_mismatch", http.StatusBadRequest)
			return
		}
		var req pairRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			http.Error(w, "malformed pairing request", http.StatusBadRequest)
			return
		}
		nonce := r.Header.Get(hostclaim.PeerNonceHeader)
		pin := d.pinFor(r)
		switch req.Phase {
		case "hello":
			d.hello(w, nonce, pin, now)
		case "prove":
			d.prove(w, nonce, pin, sender, req, now)
		default:
			http.Error(w, "unknown pairing phase", http.StatusBadRequest)
		}
	})
}

func (d PeerPairDeps) reply(w http.ResponseWriter, requestNonce string, status int, v any) {
	out, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	hostclaim.SetResponseSignature(w.Header(), d.Identity, requestNonce, status, out)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(out)
}

func (d PeerPairDeps) expired(w http.ResponseWriter) {
	http.Error(w, "pairing_expired_or_used", http.StatusForbidden)
}

func (d PeerPairDeps) pinFor(r *http.Request) string {
	if d.TLSPinFor != nil {
		return d.TLSPinFor(r)
	}
	if d.TLSPin != nil {
		return d.TLSPin()
	}
	return ""
}

func (d PeerPairDeps) hello(w http.ResponseWriter, requestNonce, pin string, now time.Time) {
	h, err := d.Offers.Hello(now)
	if err != nil {
		d.expired(w)
		return
	}
	d.reply(w, requestNonce, http.StatusOK, pairHelloResponse{
		HostID: d.Identity.ID.String(), PublicKey: d.Identity.PublicKey, TLSPin: pin, NonceT: h.NonceT,
	})
}

func (d PeerPairDeps) prove(w http.ResponseWriter, requestNonce, pin string, sender hostclaim.HostID, req pairRequest, now time.Time) {
	mismatch := func() {
		if d.OnDenied != nil {
			d.OnDenied("pairing_transcript_mismatch")
		}
		http.Error(w, "pairing_transcript_mismatch", http.StatusForbidden)
	}
	pinned, ok := d.Registry.Lookup(sender)
	if !ok || !bytes.Equal(pinned.PublicKey, req.SPub) {
		mismatch()
		return
	}
	key, err := d.Offers.Redeem(req.NonceT, now)
	if err != nil {
		d.expired(w)
		return
	}
	tr := peertrust.Transcript{
		SID: sender.String(), SPub: ed25519.PublicKey(req.SPub), SPin: req.SPin,
		TID: d.Identity.ID.String(), TPub: d.Identity.PublicKey, TPin: pin,
		NS: req.NonceS, NT: req.NonceT,
	}
	if !peertrust.VerifyProof(peertrust.ProofS(key, tr), req.MACS) {
		mismatch()
		return
	}
	if _, err := d.Trust.ApprovePaired(peertrust.ObserveInput{
		HostID: sender.String(), PublicKey: req.SPub, TLSPin: req.SPin, DisplayName: req.DisplayName,
	}, now); err != nil {
		log.Warn("peer_pair.approve_failed", "peer", sender.String(), "err", err)
		http.Error(w, "pairing failed", http.StatusConflict)
		return
	}
	d.reply(w, requestNonce, http.StatusOK, pairProveResponse{MACT: peertrust.ProofT(key, tr)})
}
