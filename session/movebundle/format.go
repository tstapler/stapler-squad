// Package movebundle builds and extracts the session-move bundle: a framed,
// length-prefixed container of closed-kind members. Extraction never maps a name
// from the bundle to a path the sender chose; the receiver computes every
// destination inside a temp directory it created. The package is pure: no network,
// tmux, clock or git.
//
// Wire layout:
//
//	magic "SSQMOVE1"
//	uint32 manifest length, manifest JSON
//	per manifest member, in order: zstd stream of the member bytes, cut into
//	  chunks of [uint32 length][bytes], ended by a zero-length chunk
package movebundle

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
)

const (
	magic = "SSQMOVE1"
	// FormatVersion is the only manifest version this package reads or writes.
	FormatVersion   = 1
	chunkSize       = 64 << 10
	maxSidecarDepth = 4
	maxNameBytes    = 200
)

// MemberKind is the closed set of member kinds. The receiver, never the sender,
// decides where each kind lands.
type MemberKind string

// Member kinds.
const (
	KindInstance       MemberKind = "instance"
	KindHandoffSummary MemberKind = "handoff_summary"
	KindTranscript     MemberKind = "transcript"
	KindSidecarFile    MemberKind = "sidecar_file"
	KindPRTombstone    MemberKind = "pr_tombstone"
	// KindGitPack carries a git packfile of the move tip (the peer-bundle code transport). The
	// package treats it as opaque bytes; the target parses it with git, never this package.
	KindGitPack MemberKind = "git_pack"
)

// Valid reports whether k is a known kind.
func (k MemberKind) Valid() bool {
	switch k {
	case KindInstance, KindHandoffSummary, KindTranscript, KindSidecarFile, KindPRTombstone, KindGitPack:
		return true
	}
	return false
}

// singleton reports whether at most one member of the kind may appear.
func (k MemberKind) singleton() bool { return k != KindSidecarFile }

// fileName is the receiver-computed relative path of a non-sidecar kind.
func (k MemberKind) fileName() string {
	switch k {
	case KindInstance:
		return "instance.json"
	case KindHandoffSummary:
		return "handoff_summary.txt"
	case KindTranscript:
		return "transcript.jsonl"
	case KindPRTombstone:
		return "pr_tombstone.json"
	case KindGitPack:
		return "git.pack"
	case KindSidecarFile:
		return ""
	}
	return ""
}

// SidecarDir is the extraction subdirectory holding sidecar_file members.
const SidecarDir = "sidecar"

// Limits are the receiver's caps; the manifest cannot raise them.
type Limits struct {
	MaxManifestBytes   int64
	MaxMembers         int
	MaxMemberBytes     int64
	MaxDecodedTotal    int64
	MaxCompressedTotal int64
}

// DefaultLimits returns the ADR-004 defaults: 256 MiB compressed, 1 GiB decoded.
func DefaultLimits() Limits {
	return Limits{
		MaxManifestBytes:   1 << 20,
		MaxMembers:         256,
		MaxMemberBytes:     1 << 30,
		MaxDecodedTotal:    1 << 30,
		MaxCompressedTotal: 256 << 20,
	}
}

// Header is the caller-supplied identity part of a manifest.
type Header struct {
	MoveID      string `json:"move_id"`
	SessionUUID string `json:"session_uuid"`
	SourceHost  string `json:"source_host"`
	TargetHost  string `json:"target_host"`
	EpochNext   uint64 `json:"epoch_next"`
	CLIVersion  string `json:"cli_version,omitempty"`
	TipSHA      string `json:"tip_sha,omitempty"`
}

// MemberEntry describes one member in the manifest.
type MemberEntry struct {
	Kind   MemberKind `json:"kind"`
	Name   string     `json:"name,omitempty"` // sidecar_file only: relative name
	Size   int64      `json:"size"`           // decoded bytes
	SHA256 string     `json:"sha256"`         // hex of decoded bytes
}

// Manifest is the first frame of a bundle.
type Manifest struct {
	Version int           `json:"version"`
	Header  Header        `json:"header"`
	Members []MemberEntry `json:"members"`
}

// Sentinel errors. Each malicious-bundle class maps to one.
var (
	ErrBadMagic           = errors.New("movebundle: bad magic")
	ErrUnsupportedVersion = errors.New("movebundle: unsupported manifest version")
	ErrManifestTooLarge   = errors.New("movebundle: manifest too large")
	ErrBadManifest        = errors.New("movebundle: malformed manifest")
	ErrUnknownMemberKind  = errors.New("movebundle: unknown member kind")
	ErrBadMemberName      = errors.New("movebundle: bad member name")
	ErrDuplicateMember    = errors.New("movebundle: duplicate member")
	ErrNameCollision      = errors.New("movebundle: member names collide")
	ErrTooManyMembers     = errors.New("movebundle: too many members")
	ErrDecodedTooLarge    = errors.New("movebundle: decoded size over cap")
	ErrCompressedTooLarge = errors.New("movebundle: compressed size over cap")
	ErrSizeMismatch       = errors.New("movebundle: member size mismatch")
	ErrHashMismatch       = errors.New("movebundle: member hash mismatch")
	ErrTrailingData       = errors.New("movebundle: trailing data")
	ErrUnsafePath         = errors.New("movebundle: destination escapes root")
	ErrDestExists         = errors.New("movebundle: destination exists")
	ErrSourceChanged      = errors.New("movebundle: member source changed while building")
)

// validateManifest checks structure against lim without touching any member bytes.
func validateManifest(m *Manifest, lim Limits) error {
	if m.Version != FormatVersion {
		return fmt.Errorf("%w: %d", ErrUnsupportedVersion, m.Version)
	}
	if len(m.Members) > lim.MaxMembers {
		return fmt.Errorf("%w: %d", ErrTooManyMembers, len(m.Members))
	}
	seenKind := map[MemberKind]bool{}
	var names []string
	var total int64
	for i := range m.Members {
		e := &m.Members[i]
		if !e.Kind.Valid() {
			return fmt.Errorf("%w: %q", ErrUnknownMemberKind, e.Kind)
		}
		if e.Size < 0 || e.Size > lim.MaxMemberBytes {
			return fmt.Errorf("%w: member %d", ErrDecodedTooLarge, i)
		}
		total += e.Size
		if total > lim.MaxDecodedTotal || total < 0 {
			return fmt.Errorf("%w: total", ErrDecodedTooLarge)
		}
		if !validHexSHA256(e.SHA256) {
			return fmt.Errorf("%w: member %d sha256", ErrBadManifest, i)
		}
		if e.Kind.singleton() {
			if e.Name != "" {
				return fmt.Errorf("%w: %s must not carry a name", ErrBadMemberName, e.Kind)
			}
			if seenKind[e.Kind] {
				return fmt.Errorf("%w: kind %s", ErrDuplicateMember, e.Kind)
			}
			seenKind[e.Kind] = true
			continue
		}
		if err := validateSidecarName(e.Name); err != nil {
			return err
		}
		names = append(names, e.Name)
	}
	return checkSidecarCollisions(names)
}

func validHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// validateSidecarName accepts only clean, local, forward-slash relative names.
func validateSidecarName(n string) error {
	switch {
	case n == "" || len(n) > maxNameBytes:
		return fmt.Errorf("%w: length", ErrBadMemberName)
	case strings.ContainsRune(n, '\\') || strings.ContainsRune(n, 0):
		return fmt.Errorf("%w: backslash or NUL", ErrBadMemberName)
	case strings.HasPrefix(n, "/") || !filepath.IsLocal(n):
		return fmt.Errorf("%w: not local", ErrBadMemberName)
	case path.Clean(n) != n:
		return fmt.Errorf("%w: not clean", ErrBadMemberName)
	case strings.Count(n, "/") >= maxSidecarDepth:
		return fmt.Errorf("%w: too deep", ErrBadMemberName)
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: control character", ErrBadMemberName)
		}
	}
	return nil
}

// checkSidecarCollisions rejects duplicates, case-fold duplicates and a name that
// is a directory prefix of another (file-then-directory confusion).
func checkSidecarCollisions(names []string) error {
	exact := map[string]bool{}
	for _, n := range names {
		if exact[n] {
			return fmt.Errorf("%w: %q", ErrDuplicateMember, n)
		}
		exact[n] = true
	}
	folded := make([]string, len(names))
	seen := map[string]bool{}
	for i, n := range names {
		f := strings.ToLower(n)
		if seen[f] {
			return fmt.Errorf("%w: %q", ErrNameCollision, n)
		}
		seen[f] = true
		folded[i] = f
	}
	for i, a := range folded {
		for j, b := range folded {
			if i != j && strings.HasPrefix(b, a+"/") {
				return fmt.Errorf("%w: %q is a prefix of %q", ErrNameCollision, names[i], names[j])
			}
		}
	}
	return nil
}

// encodeManifest writes the magic, length and manifest JSON.
func encodeManifest(w io.Writer, m *Manifest) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("movebundle: marshal manifest: %w", err)
	}
	var hdr bytes.Buffer
	hdr.WriteString(magic)
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(raw)))
	hdr.Write(n[:])
	hdr.Write(raw)
	_, err = w.Write(hdr.Bytes())
	return err
}

// readManifest reads and strictly decodes the manifest. The version is checked on
// a lenient pre-decode so a future format reports ErrUnsupportedVersion rather
// than an unknown-field error.
func readManifest(r io.Reader, lim Limits) (*Manifest, error) {
	var head [len(magic) + 4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadMagic, err)
	}
	if string(head[:len(magic)]) != magic {
		return nil, ErrBadMagic
	}
	size := int64(binary.BigEndian.Uint32(head[len(magic):]))
	if size > lim.MaxManifestBytes {
		return nil, fmt.Errorf("%w: %d bytes", ErrManifestTooLarge, size)
	}
	raw := make([]byte, size)
	if _, err := io.ReadFull(r, raw); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadManifest, err)
	}
	var probe struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadManifest, err)
	}
	if probe.Version != FormatVersion {
		return nil, fmt.Errorf("%w: %d", ErrUnsupportedVersion, probe.Version)
	}
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadManifest, err)
	}
	if err := validateManifest(&m, lim); err != nil {
		return nil, err
	}
	return &m, nil
}
