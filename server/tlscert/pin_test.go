package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "pin-test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestLeafSPKIPin_should_MatchWhatAPeerMeasuresOnTheWire(t *testing.T) {
	t.Parallel()
	cert := selfSigned(t)
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	conn, err := tls.Dial("tcp", srv.Listener.Addr().String(), &tls.Config{InsecureSkipVerify: true}) // #nosec G402 -- the pin is what is being measured
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	wire := sha256.Sum256(conn.ConnectionState().PeerCertificates[0].RawSubjectPublicKeyInfo)

	got, err := LeafSPKIPin(cert)

	require.NoError(t, err)
	assert.Equal(t, hex.EncodeToString(wire[:]), got)
}

func TestLeafPinForRequest_should_ReportTheLeafServedOnThatConnection_When_DialedOverLoopback(t *testing.T) {
	t.Parallel()
	loopback, lan := selfSigned(t), selfSigned(t)
	store := NewNetworkCertStore(map[string]*NetworkCert{
		"127.0.0.1":   {Key: "127.0.0.1", Cert: loopback},
		"192.168.9.9": {Key: "192.168.9.9", Cert: lan},
	})
	reported := make(chan string, 1)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	// httptest's StartTLS would add its own certificate; a plain server exercises GetCertificate.
	srv := &http.Server{Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		reported <- LeafPinForRequest(store)(r)
	}), ReadHeaderTimeout: time.Second}
	go func() {
		_ = srv.Serve(tls.NewListener(ln, &tls.Config{GetCertificate: GetCertificateByLocalAddr(store), MinVersion: tls.VersionTLS12}))
	}()
	t.Cleanup(func() { _ = srv.Close() })

	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} // #nosec G402 -- the pin is what is being measured
	resp, err := client.Get("https://" + ln.Addr().String())
	require.NoError(t, err)
	_ = resp.Body.Close()
	conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true}) // #nosec G402 -- as above
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	wire := sha256.Sum256(conn.ConnectionState().PeerCertificates[0].RawSubjectPublicKeyInfo)

	lanPin, err := LeafSPKIPin(lan)
	require.NoError(t, err)
	got := <-reported
	assert.Equal(t, hex.EncodeToString(wire[:]), got, "the reported pin is the one on the wire")
	assert.NotEqual(t, lanPin, got, "a loopback connection must not report the other network's leaf")
}

func TestLeafPinForRequest_should_BeEmpty_When_NoCertificateIsKnown(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	assert.Equal(t, "", LeafPinForRequest(NewNetworkCertStore(nil))(r))
}

func TestSelectNetworkCert_should_FallBackToTheSameCertEveryTime_When_HostUnknown(t *testing.T) {
	t.Parallel()
	certs := map[string]*NetworkCert{"b": {Key: "b"}, "a": {Key: "a"}, "c": {Key: "c"}}
	for i := 0; i < 20; i++ {
		nc, ok := selectNetworkCert(certs, "zzz")
		require.True(t, ok)
		assert.Equal(t, "a", nc.Key)
	}
}

func TestLeafSPKIPin_should_Fail_When_CertificateHasNoLeaf(t *testing.T) {
	t.Parallel()
	_, err := LeafSPKIPin(tls.Certificate{})
	require.Error(t, err)
}
