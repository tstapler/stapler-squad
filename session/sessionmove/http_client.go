package sessionmove

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/hostclaim"
)

const maxResponseBytes = 1 << 20

// PeerEndpoint is where and how to reach one peer. HTTP carries the transport policy (TLS
// pin, SSRF guard, tunnel dialer); PublicKey is the peer's pinned identity key.
type PeerEndpoint struct {
	BaseURL   string
	HTTP      *http.Client
	PublicKey ed25519.PublicKey
}

// EndpointResolver finds the endpoint of a paired peer.
type EndpointResolver func(ctx context.Context, host movespec.HostID) (PeerEndpoint, error)

// HTTPClient is the signed PeerClient: every request is v2-signed and every response
// signature is verified against the peer's pinned key before its body is trusted.
type HTTPClient struct {
	Identity hostclaim.HostIdentity
	Resolve  EndpointResolver
	Now      func() time.Time
}

var _ PeerClient = (*HTTPClient)(nil)

func (c *HTTPClient) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *HTTPClient) do(ctx context.Context, to movespec.HostID, method, path string, query url.Values, body []byte, out any) error {
	ep, err := c.Resolve(ctx, to)
	if err != nil {
		return fmt.Errorf("resolve peer %s: %w", to, err)
	}
	audience, err := hostclaim.ParseHostID(string(to))
	if err != nil {
		return err
	}
	u := ep.BaseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	nonce, err := hostclaim.SignOutgoing(req, c.Identity, audience, body, c.now(), nil)
	if err != nil {
		return fmt.Errorf("sign request: %w", err)
	}
	resp, err := ep.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.Header.Get(hostclaim.PeerResponseSigHeader) == "" && !httpStatusOK(resp.StatusCode) {
		// Pre-handler rejections (flag off, signature, trust) are unsigned plain text. They can only
		// fail the call, never steer it, so the body is not parsed.
		code := CodeUnauthenticated
		if resp.StatusCode == http.StatusNotFound {
			code = CodeNotFound
		}
		return &Error{Status: resp.StatusCode, Code: code, Msg: "peer rejected the request before the move handler" + rejectionDetail(raw)}
	}
	if err := hostclaim.VerifyResponseV2(ep.PublicKey, nonce, resp.StatusCode, raw, resp.Header.Get(hostclaim.PeerResponseSigHeader)); err != nil {
		return err
	}
	if !httpStatusOK(resp.StatusCode) {
		pe := &Error{Status: resp.StatusCode, Signed: true}
		if jerr := json.Unmarshal(raw, pe); jerr != nil || pe.Code == "" {
			pe.Code, pe.Msg = CodeInternal, string(raw)
		}
		return pe
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (c *HTTPClient) postJSON(ctx context.Context, to movespec.HostID, path string, req, out any) error {
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}
	return c.do(ctx, to, http.MethodPost, path, nil, body, out)
}

// Prepare implements PeerClient.
func (c *HTTPClient) Prepare(ctx context.Context, to movespec.HostID, req PrepareRequest) (PrepareResponse, error) {
	var out PrepareResponse
	return out, c.postJSON(ctx, to, PathPrepare, req, &out)
}

// Import implements PeerClient.
func (c *HTTPClient) Import(ctx context.Context, to movespec.HostID, req ImportRequest) (ImportResponse, error) {
	var out ImportResponse
	return out, c.postJSON(ctx, to, PathImport, req, &out)
}

// Activate implements PeerClient.
func (c *HTTPClient) Activate(ctx context.Context, to movespec.HostID, req ActivateRequest) (ActivateResponse, error) {
	var out ActivateResponse
	return out, c.postJSON(ctx, to, PathActivate, req, &out)
}

// Abort implements PeerClient.
func (c *HTTPClient) Abort(ctx context.Context, to movespec.HostID, req AbortRequest) (AbortResponse, error) {
	var out AbortResponse
	return out, c.postJSON(ctx, to, PathAbort, req, &out)
}

// Status implements PeerClient.
func (c *HTTPClient) Status(ctx context.Context, to movespec.HostID, moveID movespec.MoveID) (StatusResponse, error) {
	var out StatusResponse
	return out, c.do(ctx, to, http.MethodGet, PathStatus, url.Values{"move_id": {string(moveID)}}, nil, &out)
}

// Upload implements PeerClient: signed 4 MiB chunks, resuming at the offset the target reports.
func (c *HTTPClient) Upload(ctx context.Context, to movespec.HostID, moveID movespec.MoveID, bundle io.ReaderAt, size int64) error {
	buf := make([]byte, MaxChunkBytes)
	for offset := int64(0); offset < size; {
		n, err := bundle.ReadAt(buf, offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("read bundle at %d: %w", offset, err)
		}
		if n == 0 {
			return fmt.Errorf("bundle ended at %d, expected %d bytes", offset, size)
		}
		sum := sha256.Sum256(buf[:n])
		var out UploadResponse
		if err := c.do(ctx, to, http.MethodPost, PathUpload, url.Values{
			"move_id": {string(moveID)}, "offset": {strconv.FormatInt(offset, 10)}, "sha256": {hex.EncodeToString(sum[:])},
		}, buf[:n], &out); err != nil {
			return err
		}
		if out.Size < offset {
			return fmt.Errorf("target staged size %d is behind offset %d", out.Size, offset)
		}
		offset = max(offset+int64(n), out.Size)
	}
	return nil
}

// rejectionDetail appends the peer's plain-text rejection reason (for example "untrusted"), bounded
// and printable-only. It is diagnostic text from an unauthenticated response and never steers the call.
func rejectionDetail(raw []byte) string {
	const maxDetail = 120
	if len(raw) > maxDetail {
		raw = raw[:maxDetail]
	}
	clean := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, strings.TrimSpace(string(raw)))
	if clean == "" {
		return ""
	}
	return ": " + clean
}
