package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ownerClient returns an HTTP client signed in as the owner of the server whose data dir is
// dataDir, or an anonymous one when that dir holds no local token.
func ownerClient(ctx context.Context, base, dataDir string) (*http.Client, error) {
	header, err := os.ReadFile(filepath.Join(dataDir, "auth", "local-api-token.header"))
	if errors.Is(err, fs.ErrNotExist) {
		return &http.Client{Timeout: 30 * time.Second}, nil
	}
	if err != nil {
		return nil, err
	}
	name, value, ok := strings.Cut(strings.TrimSpace(string(header)), ":")
	if !ok {
		return nil, errors.New("malformed local token header file")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	hc := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	base = strings.TrimRight(base, "/")

	mint, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/auth/local-login/code", nil)
	if err != nil {
		return nil, err
	}
	mint.Header.Set(strings.TrimSpace(name), strings.TrimSpace(value))
	res, err := hc.Do(mint)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var minted struct {
		Code string `json:"code"`
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mint sign-in code: status %d", res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(&minted); err != nil {
		return nil, fmt.Errorf("mint sign-in code: %w", err)
	}

	exchange, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/auth/local-login?code="+url.QueryEscape(minted.Code), nil)
	if err != nil {
		return nil, err
	}
	signedIn, err := hc.Do(exchange)
	if err != nil {
		return nil, err
	}
	defer signedIn.Body.Close()
	if signedIn.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("exchange sign-in code: status %d", signedIn.StatusCode)
	}
	return hc, nil
}
