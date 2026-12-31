package peertrust

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/gofrs/flock"
)

const (
	trustFileName = "peer_trust.json"
	lockFileName  = "peer_trust.lock"
	fileVersion   = 1
)

type trustFile struct {
	Version int         `json:"version"`
	Peers   []PeerTrust `json:"peers"`
}

// Store is the file-backed trust table. Every call rereads the file under a file lock, so an
// edit made by the CLI is visible to the server's next gate check and the reverse.
type Store struct {
	dir string
	mu  sync.Mutex // in-process exclusion; the flock excludes other processes

	// OnApprovalDenied is the peer_approval_denied_total{reason} hook; nil is fine.
	OnApprovalDenied func(reason string)

	fingerprintOf func(ed25519.PublicKey) Fingerprint // overridden by tests only
}

// NewStore returns a store rooted at dir, creating it (0700) when missing.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create trust dir: %w", err)
	}
	return &Store{dir: dir, fingerprintOf: func(k ed25519.PublicKey) Fingerprint { return FingerprintOf(k) }}, nil
}

func (s *Store) path() string { return filepath.Join(s.dir, trustFileName) }

// update runs fn over the decoded table under both locks and persists it when fn returns nil.
func (s *Store) update(fn func(peers map[string]*PeerTrust) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	lock := flock.New(filepath.Join(s.dir, lockFileName))
	if err := lock.Lock(); err != nil {
		return fmt.Errorf("lock trust file: %w", err)
	}
	defer func() { _ = lock.Unlock() }()
	peers, err := s.read()
	if err != nil {
		return err
	}
	if err := fn(peers); err != nil {
		return err
	}
	return s.write(peers)
}

func (s *Store) view() (map[string]*PeerTrust, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lock := flock.New(filepath.Join(s.dir, lockFileName))
	if err := lock.RLock(); err != nil {
		return nil, fmt.Errorf("lock trust file: %w", err)
	}
	defer func() { _ = lock.Unlock() }()
	return s.read()
}

func (s *Store) read() (map[string]*PeerTrust, error) {
	raw, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return map[string]*PeerTrust{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read trust file: %w", err)
	}
	var f trustFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse trust file: %w", err)
	}
	out := make(map[string]*PeerTrust, len(f.Peers))
	for i := range f.Peers {
		p := f.Peers[i]
		out[p.HostID] = &p
	}
	return out, nil
}

func (s *Store) write(peers map[string]*PeerTrust) error {
	f := trustFile{Version: fileVersion}
	for _, p := range peers {
		f.Peers = append(f.Peers, *p)
	}
	sort.Slice(f.Peers, func(i, j int) bool { return f.Peers[i].HostID < f.Peers[j].HostID })
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("encode trust file: %w", err)
	}
	tmp, err := os.CreateTemp(s.dir, ".peer_trust-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp trust file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod trust file: %w", err)
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write trust file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync trust file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close trust file: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path()); err != nil {
		return fmt.Errorf("replace trust file: %w", err)
	}
	return nil
}

// Get returns the peer's record.
func (s *Store) Get(hostID string) (PeerTrust, bool, error) {
	peers, err := s.view()
	if err != nil {
		return PeerTrust{}, false, err
	}
	p, ok := peers[hostID]
	if !ok {
		return PeerTrust{}, false, nil
	}
	return *p, true, nil
}

// List returns every record sorted by host id.
func (s *Store) List() ([]PeerTrust, error) {
	peers, err := s.view()
	if err != nil {
		return nil, err
	}
	out := make([]PeerTrust, 0, len(peers))
	for _, p := range peers {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].HostID < out[j].HostID })
	return out, nil
}

// Observe records what a peer presented. A new host is enrolled pending; a known host only has
// its last-seen time and pin refreshed, and a different key or a pin that differs from the
// approved one sets IdentityChanged. It never changes State or the approved directions.
func (s *Store) Observe(in ObserveInput, now time.Time) (PeerTrust, error) {
	var out PeerTrust
	err := s.update(func(peers map[string]*PeerTrust) error {
		p, ok := peers[in.HostID]
		if !ok {
			p = &PeerTrust{HostID: in.HostID, PublicKey: append([]byte(nil), in.PublicKey...), State: StatePending, FirstSeenAt: now}
			peers[in.HostID] = p
		}
		p.LastSeenAt = now
		if in.DisplayName != "" {
			p.DisplayName = in.DisplayName
		}
		if !bytes.Equal(p.PublicKey, in.PublicKey) {
			p.IdentityChanged = true
		}
		if in.TLSPin != "" {
			p.TLSPin = in.TLSPin
			if p.ApprovedPin != "" && p.ApprovedPin != in.TLSPin {
				p.IdentityChanged = true
			}
		}
		out = *p
		return nil
	})
	return out, err
}

func applyDirection(p *PeerTrust, dir Direction) {
	p.MayMoveToPeer = dir == DirectionSend || dir == DirectionBoth
	p.MayAcceptFromPeer = dir == DirectionReceive || dir == DirectionBoth
}

func approve(p *PeerTrust, dir Direction, now time.Time) {
	p.State = StateApproved
	applyDirection(p, dir)
	p.ApprovedAt = now
	p.ApprovedPin = p.TLSPin
	p.IdentityChanged = false
}

// ApprovePeer approves an enrolled peer without a fingerprint check: the caller has already
// established trust (the pairing proof). Operator approval goes through ApproveWithTypedFingerprint.
func (s *Store) ApprovePeer(hostID string, dir Direction, now time.Time) (PeerTrust, error) {
	var out PeerTrust
	err := s.update(func(peers map[string]*PeerTrust) error {
		p, ok := peers[hostID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownPeer, hostID)
		}
		approve(p, dir, now)
		out = *p
		return nil
	})
	return out, err
}

// ApproveWithTypedFingerprint approves hostID only when typed equals the pending entry's
// fingerprint. The comparison is the only input: nothing printed earlier can stand in for it.
func (s *Store) ApproveWithTypedFingerprint(hostID, typed string, dir Direction, now time.Time) (PeerTrust, error) {
	var out PeerTrust
	err := s.update(func(peers map[string]*PeerTrust) error {
		p, ok := peers[hostID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownPeer, hostID)
		}
		want := s.fingerprintOf(p.PublicKey)
		got, err := ParseFingerprint(typed)
		if err != nil || !want.Equal(got) {
			s.denied("fingerprint_mismatch")
			return ErrFingerprintMismatch
		}
		approve(p, dir, now)
		out = *p
		return nil
	})
	return out, err
}

// ApprovePaired enrols (if needed) and approves a peer in both directions after a verified
// pairing, recording the pin it presented as the approved pin.
func (s *Store) ApprovePaired(in ObserveInput, now time.Time) (PeerTrust, error) {
	var out PeerTrust
	err := s.update(func(peers map[string]*PeerTrust) error {
		p, ok := peers[in.HostID]
		if ok && !bytes.Equal(p.PublicKey, in.PublicKey) {
			return fmt.Errorf("%w: %s", ErrKeyConflict, in.HostID)
		}
		if !ok {
			p = &PeerTrust{HostID: in.HostID, PublicKey: append([]byte(nil), in.PublicKey...), FirstSeenAt: now}
			peers[in.HostID] = p
		}
		p.LastSeenAt = now
		if in.DisplayName != "" {
			p.DisplayName = in.DisplayName
		}
		heldPin := p.ApprovedPin
		if in.TLSPin != "" {
			p.TLSPin = in.TLSPin
		}
		approve(p, DirectionBoth, now)
		if in.TLSPin == "" { // a sender with no TLS listener vouches for no pin; keep the one already approved
			p.ApprovedPin = heldPin
			p.IdentityChanged = heldPin != "" && p.TLSPin != "" && p.TLSPin != heldPin // an observed conflicting pin stays flagged
		}
		out = *p
		return nil
	})
	return out, err
}

// Revoke clears a peer's approval in both directions.
func (s *Store) Revoke(hostID string, now time.Time) (PeerTrust, error) {
	var out PeerTrust
	err := s.update(func(peers map[string]*PeerTrust) error {
		p, ok := peers[hostID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownPeer, hostID)
		}
		p.State = StateRevoked
		p.MayMoveToPeer, p.MayAcceptFromPeer = false, false
		p.LastSeenAt = now
		out = *p
		return nil
	})
	return out, err
}

func (s *Store) denied(reason string) {
	if s.OnApprovalDenied != nil {
		s.OnApprovalDenied(reason)
	}
}
