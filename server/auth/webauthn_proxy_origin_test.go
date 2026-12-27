package auth

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/webauthn"
)

const proxyTestHost = "app.example.test"

// softAuthenticator is a minimal in-memory ES256 authenticator using "none"
// attestation, enough to drive go-webauthn's Finish* checks without a browser.
type softAuthenticator struct {
	key    *ecdsa.PrivateKey
	credID []byte
}

func newSoftAuthenticator(t *testing.T) *softAuthenticator { return newSoftAuthenticatorID(t, 0x42) }

// newSoftAuthenticatorID makes an authenticator whose credential ID is 16 bytes
// of idByte, so one store can hold several distinct credentials.
func newSoftAuthenticatorID(t *testing.T, idByte byte) *softAuthenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return &softAuthenticator{key: key, credID: bytes.Repeat([]byte{idByte}, 16)}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func clientData(t *testing.T, typ, challenge, origin string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": origin})
	if err != nil {
		t.Fatalf("marshal clientData: %v", err)
	}
	return b
}

const (
	flagsUPUV = 0x05 // user present + user verified
	flagsUP   = 0x01 // user present only
)

func (a *softAuthenticator) registrationBody(t *testing.T, rpID, challenge, origin string) *bytes.Reader {
	t.Helper()
	return a.registrationBodyFlags(t, rpID, challenge, origin, flagsUPUV)
}

// registrationBodyFlags builds the attestation with the given UP/UV flag bits (AT is added).
func (a *softAuthenticator) registrationBodyFlags(t *testing.T, rpID, challenge, origin string, flags byte) *bytes.Reader {
	t.Helper()
	pub, err := a.key.PublicKey.Bytes() // 0x04 || X || Y
	if err != nil {
		t.Fatalf("encode public key: %v", err)
	}
	x, y := pub[1:33], pub[33:65]
	cose, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: x, -3: y})
	if err != nil {
		t.Fatalf("marshal COSE key: %v", err)
	}
	rpHash := sha256.Sum256([]byte(rpID))
	authData := append([]byte{}, rpHash[:]...)
	authData = append(authData, flags|0x40) // + AT
	authData = binary.BigEndian.AppendUint32(authData, 0)
	authData = append(authData, make([]byte, 16)...) // AAGUID
	authData = binary.BigEndian.AppendUint16(authData, uint16(len(a.credID)))
	authData = append(authData, a.credID...)
	authData = append(authData, cose...)
	att, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": authData})
	if err != nil {
		t.Fatalf("marshal attestation: %v", err)
	}
	return jsonBody(t, map[string]any{
		"id": b64(a.credID), "rawId": b64(a.credID), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64(clientData(t, "webauthn.create", challenge, origin)),
			"attestationObject": b64(att),
		},
	})
}

func (a *softAuthenticator) loginBody(t *testing.T, rpID, challenge, origin string) *bytes.Reader {
	t.Helper()
	return a.loginBodyFlags(t, rpID, challenge, origin, flagsUPUV)
}

// loginBodyFlags builds the assertion with the given UP/UV flag bits.
func (a *softAuthenticator) loginBodyFlags(t *testing.T, rpID, challenge, origin string, flags byte) *bytes.Reader {
	t.Helper()
	rpHash := sha256.Sum256([]byte(rpID))
	authData := append([]byte{}, rpHash[:]...)
	authData = append(authData, flags)
	authData = binary.BigEndian.AppendUint32(authData, 1)
	cd := clientData(t, "webauthn.get", challenge, origin)
	cdHash := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, authData...), cdHash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return jsonBody(t, map[string]any{
		"id": b64(a.credID), "rawId": b64(a.credID), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64(cd),
			"authenticatorData": b64(authData),
			"signature":         b64(sig),
			"userHandle":        b64([]byte(ownerUserID)),
		},
	})
}

func jsonBody(t *testing.T, v any) *bytes.Reader {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	return bytes.NewReader(b)
}

// newBareProxyHandler is a Handler with one LAN rpID (onyx.local) and no proxy origin.
func newBareProxyHandler(t *testing.T) *Handler {
	t.Helper()
	// A store rooted in t.TempDir() keeps the test parallel; NewCredentialStore
	// would need t.Setenv.
	store := &CredentialStore{filePath: filepath.Join(t.TempDir(), "passkeys.json")}
	sessions := NewSessionManager(filepath.Join(t.TempDir(), "auth-sessions.json"))
	t.Cleanup(sessions.Close)
	h, err := NewHandler([]string{"onyx.local"}, []string{"https://onyx.local"}, store, sessions, nil)
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return h
}

func newProxyOriginHandler(t *testing.T, rpID, origin string) *Handler {
	t.Helper()
	h := newBareProxyHandler(t)
	if err := h.RegisterOrigin(rpID, origin); err != nil {
		t.Fatalf("RegisterOrigin: %v", err)
	}
	return h
}

func proxyReq(host string, body *bytes.Reader) *http.Request {
	var req *http.Request
	if body == nil {
		req = httptest.NewRequest(http.MethodPost, "/", nil)
	} else {
		req = httptest.NewRequest(http.MethodPost, "/", body)
	}
	req.Host = host
	return req
}

func Test_ProxyOrigin_should_VerifyRegistrationAndLogin_When_PortlessHTTPSOriginRegistered(t *testing.T) {
	t.Parallel()
	const origin = "https://" + proxyTestHost
	h := newProxyOriginHandler(t, proxyTestHost, origin)
	auth := newSoftAuthenticator(t)

	sd, _, regKey, err := h.BeginRegistration(proxyReq(proxyTestHost, nil))
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	body := auth.registrationBody(t, proxyTestHost, sd.Challenge, origin)
	if _, _, err := h.FinishRegistration(regKey, proxyReq(proxyTestHost, body), "spike", false); err != nil {
		t.Fatalf("FinishRegistration: %v", err)
	}

	assertion, loginKey, err := h.BeginLogin(proxyReq(proxyTestHost, nil))
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}
	challenge := assertion.(*protocol.CredentialAssertion).Response.Challenge.String()
	body = auth.loginBody(t, proxyTestHost, challenge, origin)
	if _, err := h.FinishLogin(loginKey, proxyReq(proxyTestHost, body)); err != nil {
		t.Fatalf("FinishLogin: %v", err)
	}
}

func Test_ProxyOrigin_should_FailFinish_When_RegisteredOriginHasPort(t *testing.T) {
	t.Parallel()
	// RegisterOrigin refuses a ported origin, so seed the instance directly to
	// document how go-webauthn behaves when a ported origin is configured.
	h := newBareProxyHandler(t)
	wa, err := webauthn.New(&webauthn.Config{RPDisplayName: "x", RPID: proxyTestHost, RPOrigins: []string{"https://" + proxyTestHost + ":8444"}})
	if err != nil {
		t.Fatalf("webauthn.New: %v", err)
	}
	h.webauthn[proxyTestHost] = wa
	h.proxyRPIDs[proxyTestHost] = struct{}{}
	auth := newSoftAuthenticator(t)

	sd, _, regKey, err := h.BeginRegistration(proxyReq(proxyTestHost, nil))
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	// A browser on the proxy origin sends the port-less origin.
	body := auth.registrationBody(t, proxyTestHost, sd.Challenge, "https://"+proxyTestHost)
	_, _, err = h.FinishRegistration(regKey, proxyReq(proxyTestHost, body), "spike", false)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "origin") {
		t.Fatalf("FinishRegistration error = %v, want origin mismatch", err)
	}
}

func Test_ProxyOrigin_should_FailClosed_When_HostIsSubdomainOrUnknown(t *testing.T) {
	t.Parallel()
	h := newProxyOriginHandler(t, proxyTestHost, "https://"+proxyTestHost)
	for _, host := range []string{"x." + proxyTestHost, "other.example.test"} {
		if _, _, _, err := h.BeginRegistration(proxyReq(host, nil)); err == nil {
			t.Errorf("BeginRegistration for Host %q succeeded, want error", host)
		}
	}
}
