package sessionmove

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
)

func hashHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }
