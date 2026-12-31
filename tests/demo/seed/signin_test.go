package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	serverauth "github.com/tstapler/stapler-squad/server/auth"
)

func TestOwnerClientCarriesASignInSession(t *testing.T) {
	t.Parallel()
	const token = "seed-test-token"
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "auth"), 0o700); err != nil {
		t.Fatal(err)
	}
	header := filepath.Join(dir, "auth", "local-api-token.header")
	if err := os.WriteFile(header, []byte("Authorization: Bearer "+token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	mux := http.NewServeMux()
	serverauth.RegisterLocalLoginRoutes(mux, serverauth.NewLocalLogin(sessions, serverauth.NewLocalValidator(sessions, token)), false)
	mux.HandleFunc("GET /whoami", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(serverauth.AuthCookieName)
		if err != nil || !sessions.ValidateAuthSession(cookie.Value) {
			w.WriteHeader(http.StatusForbidden)
		}
	})
	mux.HandleFunc("GET /", func(http.ResponseWriter, *http.Request) {})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	hc, err := ownerClient(t.Context(), srv.URL, dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := hc.Get(srv.URL + "/whoami")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want a signed-in session", res.StatusCode)
	}
}
