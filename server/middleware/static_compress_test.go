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
	"time"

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

// warm requests the asset until the precompressed copy is served (it has a
// Content-Length; the streaming Compress path never does). Until then the plain
// file server answers, and the outer Compress still encodes that body.
func warm(t *testing.T, h http.Handler, target, enc string) {
	t.Helper()
	require.Eventually(t, func() bool {
		return getAsset(t, h, target, map[string]string{"Accept-Encoding": enc}).Header().Get("Content-Length") != ""
	}, 10*time.Second, 5*time.Millisecond)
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
	h := newAssetServer()
	warm(t, h, "/_next/static/chunks/app-abc.js", "gzip, zstd")
	rec := getAsset(t, h, "/_next/static/chunks/app-abc.js", map[string]string{"Accept-Encoding": "gzip, zstd"})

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
	h := newAssetServer()
	warm(t, h, "/_next/static/chunks/app-abc.js", "gzip")
	rec := getAsset(t, h, "/_next/static/chunks/app-abc.js", map[string]string{"Accept-Encoding": "gzip"})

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
	warm(t, h, "/_next/static/chunks/app-abc.js", "gzip")
	etag := getAsset(t, h, "/_next/static/chunks/app-abc.js", map[string]string{"Accept-Encoding": "gzip"}).Header().Get("Etag")

	for _, inm := range []string{etag, "W/" + etag, `"other", ` + etag, "*"} {
		rec := getAsset(t, h, "/_next/static/chunks/app-abc.js", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": inm})
		assert.Equal(t, http.StatusNotModified, rec.Code, inm)
		assert.Empty(t, rec.Body.String(), inm)
		assert.Empty(t, rec.Header().Get("Content-Encoding"), inm)
	}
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
			assert.Empty(t, rec.Header().Get("Etag"), "precompressed path not taken")
			if tc.hdr["Range"] == "" {
				assert.Equal(t, bigJS, rec.Body.Bytes(), "plaintext body")
			}
		})
	}
}

func TestStaticFileServer_ShouldSetVaryOnce_When_ServingCompressedOrIdentity(t *testing.T) {
	t.Parallel()
	h := newAssetServer()
	warm(t, h, "/_next/static/chunks/app-abc.js", "gzip")

	for _, ae := range []string{"gzip", "", "identity"} {
		rec := getAsset(t, h, "/_next/static/chunks/app-abc.js", map[string]string{"Accept-Encoding": ae})
		assert.Equal(t, []string{"Accept-Encoding"}, rec.Header().Values("Vary"), "AE=%q", ae)
	}
}

func TestNegotiateEncoding_ShouldHonorQValuesAndWildcard(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"gzip":                     "gzip",
		"gzip, zstd":               "zstd",
		"gzip;q=0":                 "",
		"zstd;q=0, gzip":           "gzip",
		"*":                        "zstd",
		"*;q=0":                    "",
		"gzip;q=0, *":              "zstd",
		"identity":                 "",
		"":                         "",
		"gzip;xq=0":                "gzip",
		"GZIP;Q=0.5":               "gzip",
		"br, gzip;q=0.8, zstd;q=0": "gzip",
	}
	for in, want := range tests {
		assert.Equal(t, want, negotiateEncoding(in), "Accept-Encoding: %q", in)
	}
}

func TestStaticFileServer_ShouldKeepEncodingsSeparate_When_GzipThenZstdRequested(t *testing.T) {
	t.Parallel()
	h := newAssetServer()
	const target = "/_next/static/chunks/app-abc.js"
	warm(t, h, target, "gzip")
	warm(t, h, target, "zstd")

	gz := getAsset(t, h, target, map[string]string{"Accept-Encoding": "gzip"})
	zs := getAsset(t, h, target, map[string]string{"Accept-Encoding": "zstd"})

	assert.Equal(t, "gzip", gz.Header().Get("Content-Encoding"))
	assert.Equal(t, "zstd", zs.Header().Get("Content-Encoding"))
	assert.NotEqual(t, gz.Header().Get("Etag"), zs.Header().Get("Etag"))
	zr, err := gzip.NewReader(gz.Body)
	require.NoError(t, err)
	got, err := io.ReadAll(zr)
	require.NoError(t, err)
	assert.Equal(t, bigJS, got)
	dec, err := zstd.NewReader(zs.Body)
	require.NoError(t, err)
	defer dec.Close()
	got, err = io.ReadAll(dec)
	require.NoError(t, err)
	assert.Equal(t, bigJS, got)
}

func TestStaticFileServer_ShouldSendTypeVaryAndCacheHeaders_On200And304(t *testing.T) {
	t.Parallel()
	h := newAssetServer()
	const target = "/_next/static/chunks/app-abc.js"
	warm(t, h, target, "gzip")

	ok := getAsset(t, h, target, map[string]string{"Accept-Encoding": "gzip"})
	nm := getAsset(t, h, target, map[string]string{"Accept-Encoding": "gzip", "If-None-Match": ok.Header().Get("Etag")})

	assert.Contains(t, ok.Header().Get("Content-Type"), "javascript")
	assert.Equal(t, []string{"Accept-Encoding"}, ok.Header().Values("Vary"))
	assert.Equal(t, http.StatusNotModified, nm.Code)
	assert.Equal(t, ok.Header().Get("Etag"), nm.Header().Get("Etag"))
	assert.Equal(t, []string{"Accept-Encoding"}, nm.Header().Values("Vary"))
	assert.Equal(t, "public, max-age=31536000, immutable", nm.Header().Get("Cache-Control"))
	assert.Empty(t, nm.Header().Get("Content-Length"))
	assert.Empty(t, nm.Header().Get("Content-Type"))
}

func TestStaticFileServer_ShouldServePlain_When_RequestIsNotGet(t *testing.T) {
	t.Parallel()
	h := newAssetServer()
	warm(t, h, "/_next/static/chunks/app-abc.js", "gzip")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodHead, "/_next/static/chunks/app-abc.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")

	h.ServeHTTP(rec, req)

	assert.Empty(t, rec.Header().Get("Etag"), "precompressed path not taken for HEAD")
	assert.Empty(t, rec.Body.Bytes())
}
