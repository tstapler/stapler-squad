package peertrust

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"
)

const (
	offersFileName = "peer_pair_offers.json"
	// OfferTTL is how long a printed code stays redeemable.
	OfferTTL    = 300 * time.Second
	codeLength  = 26 // 26 base-32 characters = 130 bits
	codeAlpha   = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	pairTagReq  = "ssq-pair-v1\n"
	pairTagResp = "ssq-pair-v1-resp\n"
	macKeyTag   = "ssq-pair-key-v1\n"
)

// ErrPairingExpiredOrUsed is returned for an unknown, expired or already redeemed offer.
var ErrPairingExpiredOrUsed = errors.New("peertrust: pairing offer expired or already used")

// Offer is what pair-offer shows the operator once; only a derived key is stored.
type Offer struct {
	Code      string
	ExpiresAt time.Time
}

// Hello is the target's public side of a pairing round: the nonce n_T the initiator must bind.
type Hello struct {
	NonceT    []byte
	ExpiresAt time.Time
}

type storedOffer struct {
	MACKey    []byte    `json:"mac_key"` // sha256-derived from the code; the code itself is never stored
	NonceT    []byte    `json:"nonce_t"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Used      bool      `json:"used"`
}

type offersFile struct {
	Offers []storedOffer `json:"offers"`
}

// OfferStore persists pairing offers (0600, under a file lock) so the CLI that mints a code
// and the server that redeems it share them.
type OfferStore struct {
	dir string
	mu  sync.Mutex
}

// NewOfferStore returns a store rooted at dir, creating it (0700) when missing.
func NewOfferStore(dir string) (*OfferStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create offers dir: %w", err)
	}
	return &OfferStore{dir: dir}, nil
}

func (o *OfferStore) with(fn func(f *offersFile) (write bool, err error)) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	lock := flock.New(filepath.Join(o.dir, "peer_pair_offers.lock"))
	if err := lock.Lock(); err != nil {
		return fmt.Errorf("lock offers: %w", err)
	}
	defer func() { _ = lock.Unlock() }()
	var f offersFile
	raw, err := os.ReadFile(filepath.Join(o.dir, offersFileName))
	switch {
	case err == nil:
		if err := json.Unmarshal(raw, &f); err != nil {
			return fmt.Errorf("parse offers: %w", err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("read offers: %w", err)
	}
	write, err := fn(&f)
	if err != nil || !write {
		return err
	}
	out, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("encode offers: %w", err)
	}
	tmp, err := os.CreateTemp(o.dir, ".offers-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp offers: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(out); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write offers: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(o.dir, offersFileName))
}

// Create mints a code from entropy (crypto/rand when nil), stores its derived key and a fresh
// n_T, and returns the code for the operator. Earlier live offers stay valid.
func (o *OfferStore) Create(entropy io.Reader, now time.Time) (Offer, error) {
	if entropy == nil {
		entropy = rand.Reader
	}
	raw := make([]byte, codeLength+16)
	if _, err := io.ReadFull(entropy, raw); err != nil {
		return Offer{}, fmt.Errorf("mint pairing code: %w", err)
	}
	code := make([]byte, codeLength)
	for i := range code {
		code[i] = codeAlpha[int(raw[i])&31]
	}
	key, err := MACKey(string(code))
	if err != nil {
		return Offer{}, err
	}
	offer := Offer{Code: string(code), ExpiresAt: now.Add(OfferTTL)}
	err = o.with(func(f *offersFile) (bool, error) {
		f.Offers = prune(f.Offers, now)
		f.Offers = append(f.Offers, storedOffer{MACKey: key, NonceT: raw[codeLength:], CreatedAt: now, ExpiresAt: offer.ExpiresAt})
		return true, nil
	})
	return offer, err
}

func prune(offers []storedOffer, now time.Time) []storedOffer {
	kept := offers[:0]
	for _, of := range offers {
		if !of.Used && now.Before(of.ExpiresAt) {
			kept = append(kept, of)
		}
	}
	return kept
}

// Hello returns n_T of the newest live offer, or ErrPairingExpiredOrUsed.
func (o *OfferStore) Hello(now time.Time) (Hello, error) {
	var out Hello
	err := o.with(func(f *offersFile) (bool, error) {
		for i := len(f.Offers) - 1; i >= 0; i-- {
			of := f.Offers[i]
			if !of.Used && now.Before(of.ExpiresAt) {
				out = Hello{NonceT: of.NonceT, ExpiresAt: of.ExpiresAt}
				return false, nil
			}
		}
		return false, ErrPairingExpiredOrUsed
	})
	return out, err
}

// Redeem marks the offer carrying nonceT used and returns its MAC key. The offer is spent by
// the attempt itself, whether or not the initiator's proof then verifies, so a wrong proof
// cannot be retried against the same code.
func (o *OfferStore) Redeem(nonceT []byte, now time.Time) ([]byte, error) {
	var key []byte
	err := o.with(func(f *offersFile) (bool, error) {
		for i := range f.Offers {
			of := &f.Offers[i]
			if subtle.ConstantTimeCompare(of.NonceT, nonceT) != 1 {
				continue
			}
			if of.Used || !now.Before(of.ExpiresAt) {
				return false, ErrPairingExpiredOrUsed
			}
			of.Used = true
			key = of.MACKey
			return true, nil
		}
		return false, ErrPairingExpiredOrUsed
	})
	return key, err
}

// MACKey derives the HMAC key from a code. The code never leaves the two operators' hands;
// only this key is stored and neither it nor the code is sent on the wire.
func MACKey(code string) ([]byte, error) {
	clean := strings.ToUpper(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, code))
	if len(clean) != codeLength {
		return nil, fmt.Errorf("pairing code must be %d characters", codeLength)
	}
	for _, c := range clean {
		if !strings.ContainsRune(codeAlpha, c) {
			return nil, errors.New("pairing code has an invalid character")
		}
	}
	sum := sha256.Sum256([]byte(macKeyTag + clean))
	return sum[:], nil
}

// Transcript is everything both proofs bind: both identities, both keys, both TLS pins and
// both nonces, so a relay that substitutes any of them breaks the MAC.
type Transcript struct {
	SID, TID   string
	SPub, TPub ed25519.PublicKey
	SPin, TPin string
	NS, NT     []byte
}

func (t Transcript) encode(tag string) []byte {
	buf := []byte(tag)
	for _, f := range [][]byte{[]byte(t.SID), t.SPub, []byte(t.SPin), []byte(t.TID), t.TPub, []byte(t.TPin), t.NS, t.NT} {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(f)))
		buf = append(buf, n[:]...)
		buf = append(buf, f...)
	}
	return buf
}

func proof(key []byte, tag string, t Transcript) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write(t.encode(tag))
	return m.Sum(nil)
}

// ProofS is the initiator's MAC over the transcript.
func ProofS(key []byte, t Transcript) []byte { return proof(key, pairTagReq, t) }

// ProofT is the target's response MAC over the same transcript, under a distinct tag.
func ProofT(key []byte, t Transcript) []byte { return proof(key, pairTagResp, t) }

// VerifyProof compares two MACs in constant time.
func VerifyProof(want, got []byte) bool { return hmac.Equal(want, got) }
