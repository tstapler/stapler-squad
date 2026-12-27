package tlscert

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
)

// LeafSPKIPin returns the lowercase hex SHA-256 of the leaf certificate's SubjectPublicKeyInfo,
// the same value a peer measures on the wire (cmd/commands dialObservedPin) and the pairing
// transcript binds. Pin the key, not the certificate, so a reissue under the same key keeps it.
func LeafSPKIPin(cert tls.Certificate) (string, error) {
	leaf := cert.Leaf
	if leaf == nil {
		if len(cert.Certificate) == 0 {
			return "", errors.New("tlscert: certificate has no leaf")
		}
		parsed, err := x509.ParseCertificate(cert.Certificate[0])
		if err != nil {
			return "", err
		}
		leaf = parsed
	}
	sum := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:]), nil
}
