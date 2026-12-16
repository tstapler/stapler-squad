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
	"strings"
	"sync"

	kgzip "github.com/klauspost/compress/gzip"
	"github.com/klauspost/compress/zstd"
)

// assetCompressor serves embedded, content-hashed assets compressed once at the
// best ratio, then from memory. The first request for an asset is answered by the
// plain file server while a bounded background fill compresses it, so no request
// waits seconds on a best-level compress. Unlike the streaming Compress middleware it sends a
// Content-Length, so a client that gets a cut-off body fails the request instead of
// caching a truncated file under an immutable Cache-Control.
type assetCompressor struct {
	entries sync.Map // encoding+"\x00"+fsPath -> *compressedAsset
}

type compressedAsset struct {
	once  sync.Once
	ready chan struct{} // closed when fill finishes; body/etag are then immutable
	body  []byte        // nil when compression did not shrink the file or reading failed
	etag  string
}

// fillSlots bounds concurrent best-level compressions so a cold page load
// (many chunks at once) cannot saturate every core.
var fillSlots = make(chan struct{}, 2)

// bestZstd is shared: EncodeAll is safe for concurrent use.
var bestZstd, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression), zstd.WithEncoderConcurrency(2))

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

	e := a.entry(fsys, fsPath, enc)
	select {
	case <-e.ready:
	default:
		return false // still compressing; serve the plain file this time
	}
	if e.body == nil {
		return false
	}

	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Encoding", enc)
	h.Set("Content-Length", strconv.Itoa(len(e.body)))
	h.Set("Etag", e.etag)
	addVary(h, "Accept-Encoding")
	if etagMatches(r.Header.Get("If-None-Match"), e.etag) {
		h.Del("Content-Length")
		h.Del("Content-Encoding")
		h.Del("Content-Type")
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	_, _ = w.Write(e.body)
	return true
}

// entry returns the cache entry for the asset, starting its background fill on first use.
func (a *assetCompressor) entry(fsys fs.FS, fsPath, enc string) *compressedAsset {
	key := enc + "\x00" + fsPath
	v, ok := a.entries.Load(key)
	if !ok { // Load first: LoadOrStore would allocate an entry and channel on every hit.
		v, _ = a.entries.LoadOrStore(key, &compressedAsset{ready: make(chan struct{})})
	}
	e := v.(*compressedAsset)
	e.once.Do(func() {
		go func() {
			fillSlots <- struct{}{}
			defer func() {
				_ = recover() // a failed fill leaves body nil, so the plain file is served; never crash the server
				<-fillSlots
				close(e.ready)
			}()
			e.fill(fsys, fsPath, enc)
		}()
	})
	return e
}

// etagMatches implements If-None-Match: a list of validators or "*", compared weakly.
func etagMatches(header, etag string) bool {
	for _, v := range strings.Split(header, ",") {
		v = strings.TrimSpace(v)
		if v == "*" || strings.TrimPrefix(v, "W/") == etag {
			return true
		}
	}
	return false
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
		if bestZstd == nil {
			return nil
		}
		return bestZstd.EncodeAll(raw, nil)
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
