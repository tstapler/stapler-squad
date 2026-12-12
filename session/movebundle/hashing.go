package movebundle

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
)

// hashingWriter forwards writes and hashes and counts what passes through, so the
// total bundle hash is computed in the single streaming pass, never from a buffer.
type hashingWriter struct {
	w io.Writer
	h hash.Hash
	n int64
}

func newHashingWriter(w io.Writer) *hashingWriter {
	return &hashingWriter{w: w, h: sha256.New()}
}

func (hw *hashingWriter) Write(p []byte) (int, error) {
	n, err := hw.w.Write(p)
	hw.h.Write(p[:n])
	hw.n += int64(n)
	return n, err
}

func (hw *hashingWriter) sumHex() string { return hex.EncodeToString(hw.h.Sum(nil)) }

// sumReader hashes and counts bytes as they are read.
type sumReader struct {
	r io.Reader
	h hash.Hash
	n int64
}

func newSumReader(r io.Reader) *sumReader { return &sumReader{r: r, h: sha256.New()} }

func (s *sumReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	s.h.Write(p[:n])
	s.n += int64(n)
	return n, err
}

func (s *sumReader) sumHex() string { return hex.EncodeToString(s.h.Sum(nil)) }
