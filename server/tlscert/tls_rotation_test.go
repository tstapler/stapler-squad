package tlscert

import (
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
)

// A network absent from the call that rotated the CA must not keep serving a
// leaf signed by the old CA when it reappears.
func TestEnsureNetworkTLSCerts_should_ReissueLeaf_When_CARotatedWhileNetworkAbsent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STAPLER_SQUAD_TEST_DIR", dir)

	networks := map[string][]string{"10.0.0.1": {"10.0.0.1"}}
	if _, _, err := EnsureNetworkTLSCerts(networks); err != nil {
		t.Fatalf("first ensure: %v", err)
	}

	// Rotate the CA in a call that does not include 10.0.0.1.
	if err := os.Remove(filepath.Join(dir, caFileName)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := EnsureNetworkTLSCerts(map[string][]string{"192.168.0.2": {"192.168.0.2"}}); err != nil {
		t.Fatalf("rotating ensure: %v", err)
	}

	caFile, certs, err := EnsureNetworkTLSCerts(networks)
	if err != nil {
		t.Fatalf("third ensure: %v", err)
	}
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("CA PEM did not parse")
	}
	leaf, err := x509.ParseCertificate(certs["10.0.0.1"].Cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		t.Fatalf("leaf for the returning network is not signed by the current CA: %v", err)
	}
}
