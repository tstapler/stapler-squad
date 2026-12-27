package middleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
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

// A real server is needed: ResponseRecorder reads the live header map, hiding that Flush already sent it.
func TestCompress_ShouldCommitContentEncoding_When_FlushPrecedesFirstWrite(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(Compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.(http.Flusher).Flush()
		_, _ = w.Write([]byte("late body"))
	})))
	t.Cleanup(srv.Close)
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/x", nil)
	require.NoError(t, err)
	req.Header.Set("Accept-Encoding", "gzip")

	resp, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, "gzip", resp.Header.Get("Content-Encoding"))
	zr, err := gzip.NewReader(resp.Body)
	require.NoError(t, err)
	body, err := io.ReadAll(zr)
	require.NoError(t, err)
	assert.Equal(t, "late body", string(body))
}

// A real server is needed: ResponseRecorder keeps the first WriteHeader (the 103).
func TestCompress_ShouldKeepFinalStatus_When_InformationalHeaderPrecedesIt(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(Compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("missing"))
	})))
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/x")
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestCompress_ShouldNotCompress_When_NoContentTypeAfterExplicitWriteHeader(t *testing.T) {
	t.Parallel()
	rec := serveCompressed(t, http.MethodGet, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("untyped"))
	})

	assert.Empty(t, rec.Header().Get("Content-Encoding"), "net/http would sniff the compressed bytes")
	assert.Equal(t, "untyped", rec.Body.String())
}

func TestCompress_ShouldAddVaryWithoutCompressing_When_ClientRefusesGzip(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/_next/static/x", nil)
	req.Header.Set("Accept-Encoding", "gzip;q=0")
	Compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		_, _ = w.Write([]byte("body{}"))
	})).ServeHTTP(rec, req)

	assert.Empty(t, rec.Header().Get("Content-Encoding"))
	assert.Equal(t, []string{"Accept-Encoding"}, rec.Header().Values("Vary"))
}

func TestCompress_ShouldSkipBodylessAndRangedResponses_When_StatusOrHeaderForbidsBody(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		code int
		set  map[string]string
	}{
		{"204", http.StatusNoContent, map[string]string{"Content-Type": "text/plain"}},
		{"205", http.StatusResetContent, map[string]string{"Content-Type": "text/plain"}},
		{"content-range on 200", http.StatusOK, map[string]string{"Content-Range": "bytes 0-3/10", "Content-Type": "text/plain"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := serveCompressed(t, http.MethodGet, func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range tc.set {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.code)
			})
			assert.Empty(t, rec.Header().Get("Content-Encoding"))
			assert.Empty(t, rec.Body.Bytes(), "no gzip trailer")
		})
	}
}

func TestIsCompressibleType_ShouldAllowTextLikeAndDenyBinaryAndSSE(t *testing.T) {
	t.Parallel()
	for ct, want := range map[string]bool{
		"text/html; charset=utf-8": true, "application/json": true, "application/problem+json": true,
		"application/atom+xml": true, "image/svg+xml": true, "application/wasm": true,
		"text/event-stream": false, "image/png": false, "font/woff2": false, "application/zip": false,
	} {
		assert.Equal(t, want, isCompressibleType(ct), ct)
	}
}

func TestCompress_ShouldNotDoublePrefixEtag_When_AlreadyWeak(t *testing.T) {
	t.Parallel()
	rec := serveCompressed(t, http.MethodGet, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Etag", `W/"abc"`)
		w.Header().Set("Content-Type", "text/css")
		_, _ = w.Write([]byte("body{}"))
	})
	assert.Equal(t, `W/"abc"`, rec.Header().Get("Etag"))
}

// Real server: a stale handler-set Content-Length would truncate or break the shorter gzip body.
func TestCompress_ShouldDropHandlerContentLength_When_Compressing(t *testing.T) {
	t.Parallel()
	body := bytes.Repeat([]byte("x"), 4096)
	srv := httptest.NewServer(Compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body)
	})))
	t.Cleanup(srv.Close)
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/x", nil)
	require.NoError(t, err)
	req.Header.Set("Accept-Encoding", "gzip")

	resp, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	zr, err := gzip.NewReader(resp.Body)
	require.NoError(t, err)
	got, err := io.ReadAll(zr)

	require.NoError(t, err)
	assert.Equal(t, body, got)
}

func TestCompress_ShouldDropAcceptRanges_When_Compressing(t *testing.T) {
	t.Parallel()
	rec := serveCompressed(t, http.MethodGet, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.Header().Set("Accept-Ranges", "bytes")
		_, _ = w.Write([]byte("body{}"))
	})
	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	assert.Empty(t, rec.Header().Get("Accept-Ranges"))
}
