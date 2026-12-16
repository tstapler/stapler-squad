package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"sync"

	kgzip "github.com/klauspost/compress/gzip"
	"github.com/klauspost/compress/zstd"
)

// assetCompressor serves embedded, content-hashed assets compressed once at the
// best ratio, then from memory. Unlike the streaming Compress middleware it sends a
// Content-Length, so a client that gets a cut-off body fails the request instead of
// caching a truncated file under an immutable Cache-Control.
type assetCompressor struct {
	entries sync.Map // encoding+"\x00"+fsPath -> *compressedAsset
}

type compressedAsset struct {
	once sync.Once
	body []byte // nil when compression did not shrink the file or reading failed
	etag string
}

// serve writes the compressed asset and reports whether it handled the request.
// It declines (false) for anything the plain file server should answer.
func (a *assetCompressor) serve(w http.ResponseWriter, r *http.Request, fsys fs.FS, fsPath string) bool {
	if r.Method != http.MethodGet || r.Header.Get("Range") != "" {
		return false
	}
	enc := negotiateEncoding(r.Header.Get("Accept-Encoding"))
	ct := mime.TypeByExtension(path.Ext(fsPath))
	if enc == "" || ct == "" || !isCompressibleType(ct) {
		return false
	}

	v, _ := a.entries.LoadOrStore(enc+"\x00"+fsPath, &compressedAsset{})
	e := v.(*compressedAsset)
	e.once.Do(func() { e.fill(fsys, fsPath, enc) })
	if e.body == nil {
		return false
	}

	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Encoding", enc)
	h.Set("Content-Length", strconv.Itoa(len(e.body)))
	h.Set("Etag", e.etag)
	h.Add("Vary", "Accept-Encoding")
	if r.Header.Get("If-None-Match") == e.etag {
		h.Del("Content-Length")
		h.Del("Content-Encoding")
		h.Del("Content-Type")
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	_, _ = w.Write(e.body)
	return true
}

func (e *compressedAsset) fill(fsys fs.FS, fsPath, enc string) {
	raw, err := fs.ReadFile(fsys, fsPath)
	if err != nil {
		return
	}
	body := compressBytes(raw, enc)
	if body == nil || len(body) >= len(raw) {
		return
	}
	sum := sha256.Sum256(body)
	e.etag = `"` + hex.EncodeToString(sum[:8]) + "-" + enc + `"`
	e.body = body
}

func compressBytes(raw []byte, enc string) []byte {
	if enc == "zstd" {
		zw, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
		if err != nil {
			return nil
		}
		defer zw.Close()
		return zw.EncodeAll(raw, nil)
	}
	var buf bytes.Buffer
	gz, err := kgzip.NewWriterLevel(&buf, kgzip.BestCompression)
	if err != nil {
		return nil
	}
	if _, err := gz.Write(raw); err != nil {
		return nil
	}
	if err := gz.Close(); err != nil {
		return nil
	}
	return buf.Bytes()
}
