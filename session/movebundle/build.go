package movebundle

import (
	"encoding/binary"
	"fmt"
	"io"

	"github.com/klauspost/compress/zstd"
)

// Source is one member to put in a bundle. Open is called twice (once to size and
// hash, once to stream) so large members are never held in memory.
type Source struct {
	Kind MemberKind
	Name string // sidecar_file only
	Open func() (io.ReadCloser, error)
}

// BuildResult describes a finished bundle.
type BuildResult struct {
	Manifest     Manifest
	BundleSHA256 string
	Bytes        int64
}

// Build writes a bundle to w. It validates the member set with the same rules the
// extractor applies, and fails with ErrSourceChanged if a member differs between
// the sizing pass and the streaming pass.
func Build(w io.Writer, hdr Header, sources []Source, lim Limits) (BuildResult, error) {
	m := Manifest{Version: FormatVersion, Header: hdr}
	for i, s := range sources {
		entry, err := measure(s)
		if err != nil {
			return BuildResult{}, fmt.Errorf("movebundle: measure member %d: %w", i, err)
		}
		m.Members = append(m.Members, entry)
	}
	if err := validateManifest(&m, lim); err != nil {
		return BuildResult{}, err
	}
	hw := newHashingWriter(w)
	if err := encodeManifest(hw, &m); err != nil {
		return BuildResult{}, fmt.Errorf("movebundle: write manifest: %w", err)
	}
	for i, s := range sources {
		if err := streamMember(hw, s, m.Members[i]); err != nil {
			return BuildResult{}, fmt.Errorf("movebundle: stream member %d: %w", i, err)
		}
	}
	return BuildResult{Manifest: m, BundleSHA256: hw.sumHex(), Bytes: hw.n}, nil
}

func measure(s Source) (MemberEntry, error) {
	rc, err := s.Open()
	if err != nil {
		return MemberEntry{}, err
	}
	defer rc.Close()
	sr := newSumReader(rc)
	if _, err := io.Copy(io.Discard, sr); err != nil {
		return MemberEntry{}, err
	}
	return MemberEntry{Kind: s.Kind, Name: s.Name, Size: sr.n, SHA256: sr.sumHex()}, nil
}

func streamMember(w io.Writer, s Source, want MemberEntry) error {
	rc, err := s.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	cw := &chunkWriter{w: w}
	enc, err := zstd.NewWriter(cw, zstd.WithEncoderConcurrency(1))
	if err != nil {
		return err
	}
	sr := newSumReader(rc)
	if _, err := io.Copy(enc, sr); err != nil {
		enc.Close()
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	if err := cw.finish(); err != nil {
		return err
	}
	if sr.n != want.Size || sr.sumHex() != want.SHA256 {
		return ErrSourceChanged
	}
	return nil
}

// chunkWriter frames bytes as [uint32 length][bytes] chunks of at most chunkSize.
type chunkWriter struct {
	w io.Writer
}

func (c *chunkWriter) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		n := min(len(p), chunkSize)
		var l [4]byte
		binary.BigEndian.PutUint32(l[:], uint32(n))
		if _, err := c.w.Write(l[:]); err != nil {
			return written, err
		}
		if _, err := c.w.Write(p[:n]); err != nil {
			return written, err
		}
		written += n
		p = p[n:]
	}
	return written, nil
}

// finish writes the zero-length terminator chunk.
func (c *chunkWriter) finish() error {
	_, err := c.w.Write([]byte{0, 0, 0, 0})
	return err
}
