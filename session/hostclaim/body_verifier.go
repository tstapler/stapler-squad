package hostclaim

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
)

// BodyVerifier hashes a request body as the handler reads it and fails at EOF with
// body_mismatch when the digest differs from the signed one. Bytes are delivered as read,
// so a handler must commit no effect until it has drained the reader without error. The
// source should already be bounded (http.MaxBytesReader).
type BodyVerifier struct {
	src      io.Reader
	want     string
	h        hash.Hash
	finished bool
	err      error
}

// NewBodyVerifier wraps src; constructing it reads nothing.
func NewBodyVerifier(src io.Reader, wantSHA256Hex string) *BodyVerifier {
	return &BodyVerifier{src: src, want: wantSHA256Hex, h: sha256.New()}
}

// Read implements io.Reader.
func (v *BodyVerifier) Read(p []byte) (int, error) {
	if v.err != nil {
		return 0, v.err
	}
	n, err := v.src.Read(p)
	if n > 0 {
		_, _ = v.h.Write(p[:n])
	}
	if err == io.EOF && !v.finished {
		v.finished = true
		if hex.EncodeToString(v.h.Sum(nil)) != v.want {
			v.err = newPeerAuthError(ReasonBodyMismatch, statusForReason(ReasonBodyMismatch), "body does not match the signed hash")
			return n, v.err
		}
	}
	return n, err
}
