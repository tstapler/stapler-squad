package middleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"testing/fstest"

	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var bigJS = bytes.Repeat([]byte("console.log('stapler-squad');\n"), 500)

func newAssetServer() http.Handler {
	fsys := fstest.MapFS{
		"index.html":                     {Data: []byte("<html></html>")},
		"_next/static/chunks/app-abc.js": {Data: bigJS},
		"_next/static/media/font.woff2":  {Data: bigJS},
	}
	return Compress(StaticFileServer(fsys, "index.html"))
}

func getAsset(t *testing.T, h http.Handler, target string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	h.ServeHTTP(rec, req)
	return rec
}

func TestStaticFileServer_ShouldServePrecompressedWithContentLength_When_ClientAcceptsZstd(t *testing.T) {
	t.Parallel()
	rec := getAsset(t, newAssetServer(), "/_next/static/chunks/app-abc.js", map[string]string{"Accept-Encoding": "gzip, zstd"})

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "zstd", rec.Header().Get("Content-Encoding"))
	assert.Equal(t, strconv.Itoa(rec.Body.Len()), rec.Header().Get("Content-Length"), "length lets the client detect a cut-off body")
	assert.Equal(t, "public, max-age=31536000, immutable", rec.Header().Get("Cache-Control"))
	assert.NotEmpty(t, rec.Header().Get("Etag"))
	zr, err := zstd.NewReader(rec.Body)
	require.NoError(t, err)
	defer zr.Close()
	got, err := io.ReadAll(zr)
	require.NoError(t, err)
	assert.Equal(t, bigJS, got)
}

func TestStaticFileServer_ShouldServeGzip_When_ClientOnlyAcceptsGzip(t *testing.T) {
	t.Parallel()
	rec := getAsset(t, newAssetServer(), "/_next/static/chunks/app-abc.js", map[string]string{"Accept-Encoding": "gzip"})

	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	zr, err := gzip.NewReader(rec.Body)
	require.NoError(t, err)
	got, err := io.ReadAll(zr)
	require.NoError(t, err)
	assert.Equal(t, bigJS, got)
}

func TestStaticFileServer_ShouldAnswer304WithoutBody_When_IfNoneMatchHitsEtag(t *testing.T) {
	t.Parallel()
	h := newAssetServer()
	first := getAsset(t, h, "/_next/static/chunks/app-abc.js", map[string]string{"Accept-Encoding": "gzip"})

	rec := getAsset(t, h, "/_next/static/chunks/app-abc.js", map[string]string{
		"Accept-Encoding": "gzip", "If-None-Match": first.Header().Get("Etag"),
	})

	assert.Equal(t, http.StatusNotModified, rec.Code)
	assert.Empty(t, rec.Body.String())
	assert.Empty(t, rec.Header().Get("Content-Encoding"))
}

func TestStaticFileServer_ShouldBypassPrecompression_When_RangeIdentityOrIncompressible(t *testing.T) {
	t.Parallel()
	h := newAssetServer()
	tests := []struct {
		name   string
		target string
		hdr    map[string]string
	}{
		{"range request", "/_next/static/chunks/app-abc.js", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-9"}},
		{"no accept-encoding", "/_next/static/chunks/app-abc.js", nil},
		{"woff2 font", "/_next/static/media/font.woff2", map[string]string{"Accept-Encoding": "gzip"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := getAsset(t, h, tc.target, tc.hdr)
			assert.Empty(t, rec.Header().Get("Content-Encoding"))
			assert.NotEmpty(t, rec.Body.Bytes())
		})
	}
}
