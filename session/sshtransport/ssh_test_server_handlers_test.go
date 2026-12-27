package sshtransport

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestNewTestGliderServer_should_HaveSessionHandler_BeforeServeRuns(t *testing.T) {
	t.Parallel()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromSigner(priv)
	if err != nil {
		t.Fatal(err)
	}
	srv := newTestGliderServer(signer)
	if srv.ChannelHandlers["session"] == nil {
		t.Fatal("session channel handler is unset before Serve runs: an early HandleConn would reject every session")
	}
}
