package sessionmove

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/hostclaim"
)

const maxJSONBody = 64 << 10

// UploadResponse is the staged size after a chunk.
type UploadResponse struct {
	Size int64 `json:"size"`
}

// HandlerDeps are the collaborators of the move endpoints.
type HandlerDeps struct {
	Svc          *Service
	Identity     hostclaim.HostIdentity
	Registry     *hostclaim.HostRegistry
	Gate         hostclaim.TrustGate
	ProcessStart time.Time
	// OnRejected is the peer_signature_rejected_total hook.
	OnRejected func(reason string)
}

// RegisterRoutes serves the move endpoints. The order is fixed: flag (404 for everyone, no
// oracle), then v2 signature, audience, nonce and trust through AuthorizePeerRequestV2, then the
// body through the verifier, so nothing is read from an unauthenticated sender.
func RegisterRoutes(mux *http.ServeMux, d HandlerDeps) {
	nonces := hostclaim.NewNonceCache(hostclaim.NonceCacheConfig{GlobalCap: 1000, PerHostQuota: 50, TTL: 2 * 30 * time.Second})
	handle := func(method, path string, maxBody int64, fn func(ctx context.Context, from movespec.HostID, r *http.Request, body io.Reader) (any, error)) {
		mux.HandleFunc(method+" "+path, func(w http.ResponseWriter, r *http.Request) {
			if !d.Svc.Enabled() {
				http.NotFound(w, r)
				return
			}
			d.serve(w, r, nonces, maxBody, fn)
		})
	}
	handle("POST", PathPrepare, maxJSONBody, func(ctx context.Context, from movespec.HostID, _ *http.Request, body io.Reader) (any, error) {
		var req PrepareRequest
		if err := decodeJSON(body, &req); err != nil {
			return nil, err
		}
		return d.Svc.Prepare(ctx, from, req)
	})
	handle("POST", PathUpload, MaxChunkBytes+1, func(ctx context.Context, from movespec.HostID, r *http.Request, body io.Reader) (any, error) {
		q := r.URL.Query()
		offset, err := strconv.ParseInt(q.Get("offset"), 10, 64)
		if err != nil || offset < 0 {
			return nil, newErr(http.StatusBadRequest, CodeBadRequest, "bad offset")
		}
		size, err := d.Svc.UploadChunk(ctx, from, movespec.MoveID(q.Get("move_id")), offset, q.Get("sha256"), body)
		if err != nil {
			return nil, err
		}
		return UploadResponse{Size: size}, nil
	})
	handle("POST", PathImport, maxJSONBody, func(ctx context.Context, from movespec.HostID, _ *http.Request, body io.Reader) (any, error) {
		var req ImportRequest
		if err := decodeJSON(body, &req); err != nil {
			return nil, err
		}
		return d.Svc.Import(ctx, from, req)
	})
	handle("POST", PathActivate, maxJSONBody, func(ctx context.Context, from movespec.HostID, _ *http.Request, body io.Reader) (any, error) {
		var req ActivateRequest
		if err := decodeJSON(body, &req); err != nil {
			return nil, err
		}
		return d.Svc.Activate(ctx, from, req)
	})
	handle("POST", PathAbort, maxJSONBody, func(ctx context.Context, from movespec.HostID, _ *http.Request, body io.Reader) (any, error) {
		var req AbortRequest
		if err := decodeJSON(body, &req); err != nil {
			return nil, err
		}
		return d.Svc.Abort(ctx, from, req)
	})
	handle("GET", PathStatus, 0, func(ctx context.Context, from movespec.HostID, r *http.Request, _ io.Reader) (any, error) {
		return d.Svc.Status(ctx, from, movespec.MoveID(r.URL.Query().Get("move_id")))
	})
}

func decodeJSON(body io.Reader, v any) error {
	raw, err := io.ReadAll(body)
	if err != nil {
		return newErr(http.StatusBadRequest, CodeBadRequest, "body: %v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return newErr(http.StatusBadRequest, CodeBadRequest, "malformed request: %v", err)
	}
	return nil
}

func (d HandlerDeps) serve(w http.ResponseWriter, r *http.Request, nonces *hostclaim.NonceCache, maxBody int64, fn func(ctx context.Context, from movespec.HostID, r *http.Request, body io.Reader) (any, error)) {
	now := time.Now()
	var src io.Reader = http.NoBody
	if maxBody > 0 {
		src = http.MaxBytesReader(w, r.Body, maxBody)
	}
	sender, verifier, err := d.Registry.AuthorizePeerRequestV2(hostclaim.InboundV2{
		Header: r.Header, Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery, Body: src, Now: now,
	}, hostclaim.V2Config{
		Self: d.Identity.ID, Nonces: nonces, Gate: d.Gate, Policy: hostclaim.DefaultSigVersionPolicy(),
		ProcessStart: d.ProcessStart, OnReject: d.OnRejected,
	})
	if err != nil {
		var perr *hostclaim.PeerAuthError
		if errors.As(err, &perr) {
			http.Error(w, perr.Reason+": "+perr.Message, perr.Status)
			return
		}
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	nonce := r.Header.Get(hostclaim.PeerNonceHeader)
	resp, ferr := fn(r.Context(), movespec.HostID(sender.String()), r, verifier)
	if ferr == nil && maxBody > 0 {
		// A handler that read part of the body has already passed the hash check or failed it;
		// draining here surfaces a mismatch on a handler that ignored the body.
		_, ferr = io.Copy(io.Discard, verifier)
		if ferr != nil {
			ferr = newErr(http.StatusBadRequest, CodeHashMismatch, "body_mismatch")
		}
	}
	if ferr != nil && d.Svc != nil && d.Svc.OnStepError != nil {
		d.Svc.OnStepError(StepFailure{Side: "target", Step: r.URL.Path, Err: ferr})
	}
	d.reply(w, nonce, resp, ferr)
}

func (d HandlerDeps) reply(w http.ResponseWriter, nonce string, resp any, err error) {
	status := http.StatusOK
	payload := resp
	if err != nil {
		var pe *Error
		if !errors.As(err, &pe) {
			pe = newErr(http.StatusInternalServerError, CodeInternal, "internal error")
		}
		status, payload = pe.Status, pe
	}
	out, merr := json.Marshal(payload)
	if merr != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	hostclaim.SetResponseSignature(w.Header(), d.Identity, nonce, status, out)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(out)
}

// RegistryKeys resolves grant signers from the host registry.
type RegistryKeys struct{ Registry *hostclaim.HostRegistry }

// PublicKey implements movespec.KeyResolver.
func (k RegistryKeys) PublicKey(id movespec.HostID) (ed25519.PublicKey, bool) {
	hid, err := hostclaim.ParseHostID(string(id))
	if err != nil {
		return nil, false
	}
	e, ok := k.Registry.Lookup(hid)
	if !ok {
		return nil, false
	}
	return e.PublicKey, true
}
