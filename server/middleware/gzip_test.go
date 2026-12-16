package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ADR-030 relies on this: ConnectRPC frames its own messages, so /api/ responses must reach
// the client uncompressed, with the handler holding the raw ResponseWriter.
func TestCompress_ShouldPassApiPathsThroughUnwrapped_When_AcceptEncodingGzip(t *testing.T) {
	var seen http.ResponseWriter
	h := Compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		seen = w
		_, _ = w.Write([]byte("plain api body"))
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/session.v1.SessionService/StatFile", nil)
	req.Header.Set("Accept-Encoding", "gzip")

	h.ServeHTTP(rec, req)

	assert.Empty(t, rec.Header().Get("Content-Encoding"))
	assert.Same(t, rec, seen, "the handler sees the raw writer, not a compressing wrapper")
	assert.Equal(t, "plain api body", rec.Body.String())
}

func TestCompress_ShouldCompressNonApiPaths_When_AcceptEncodingGzip(t *testing.T) {
	h := Compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("static asset body"))
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")

	h.ServeHTTP(rec, req)

	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	zr, err := gzip.NewReader(rec.Body)
	require.NoError(t, err)
	body, err := io.ReadAll(zr)
	require.NoError(t, err)
	assert.Equal(t, "static asset body", string(body))
}

func serveCompressed(t *testing.T, method string, h http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/_next/static/x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	Compress(h).ServeHTTP(rec, req)
	return rec
}

func TestCompress_ShouldLeaveBodyUntouched_When_ResponseCannotBeCompressed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		method string
		setup  func(w http.ResponseWriter)
		code   int
	}{
		{"304 not modified", http.MethodGet, func(http.ResponseWriter) {}, http.StatusNotModified},
		{"206 partial content", http.MethodGet, func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/javascript")
		}, http.StatusPartialContent},
		{"already encoded", http.MethodGet, func(w http.ResponseWriter) {
			w.Header().Set("Content-Encoding", "br")
			w.Header().Set("Content-Type", "application/javascript")
		}, http.StatusOK},
		{"woff2 font", http.MethodGet, func(w http.ResponseWriter) { w.Header().Set("Content-Type", "font/woff2") }, http.StatusOK},
		{"png image", http.MethodGet, func(w http.ResponseWriter) { w.Header().Set("Content-Type", "image/png") }, http.StatusOK},
		{"no-transform", http.MethodGet, func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/css")
			w.Header().Set("Cache-Control", "no-transform")
		}, http.StatusOK},
		{"head request", http.MethodHead, func(w http.ResponseWriter) { w.Header().Set("Content-Type", "text/css") }, http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := serveCompressed(t, tc.method, func(w http.ResponseWriter, _ *http.Request) {
				tc.setup(w)
				w.WriteHeader(tc.code)
				if tc.code != http.StatusNotModified && tc.method != http.MethodHead {
					_, _ = w.Write([]byte("raw bytes"))
				}
			})
			if tc.name != "already encoded" {
				assert.Empty(t, rec.Header().Get("Content-Encoding"))
			} else {
				assert.Equal(t, "br", rec.Header().Get("Content-Encoding"), "upstream encoding must not be overwritten")
			}
			if tc.code != http.StatusNotModified && tc.method != http.MethodHead {
				assert.Equal(t, "raw bytes", rec.Body.String())
			} else {
				assert.Empty(t, rec.Body.String(), "no gzip trailer on a bodyless response")
			}
		})
	}
}

func TestCompress_ShouldWeakenEtagAndSniffPlaintextType_When_Compressing(t *testing.T) {
	t.Parallel()
	rec := serveCompressed(t, http.MethodGet, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Etag", `"abc"`)
		_, _ = w.Write([]byte("<!doctype html><html><body>hi</body></html>"))
	})

	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	assert.Equal(t, `W/"abc"`, rec.Header().Get("Etag"))
	assert.Contains(t, rec.Header().Get("Content-Type"), "text/html", "type sniffed from plaintext, not gzip bytes")
	assert.Contains(t, rec.Header().Get("Vary"), "Accept-Encoding")
}
