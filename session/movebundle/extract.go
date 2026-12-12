package movebundle

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/klauspost/compress/zstd"
)

// ErrBadFrame means a chunk frame was oversize or truncated.
var ErrBadFrame = errors.New("movebundle: bad chunk frame")

const (
	fileMode = 0o600
	dirMode  = 0o700
	// decoderMemoryFloor keeps tiny test caps from starving the zstd window.
	decoderMemoryFloor = 64 << 20
)

// Extracted is a bundle unpacked into a directory the receiver created.
type Extracted struct {
	Manifest Manifest
	Dir      string
}

// Path returns the file a non-sidecar member was written to.
func (e Extracted) Path(kind MemberKind) (string, bool) {
	name := kind.fileName()
	if name == "" {
		return "", false
	}
	for _, m := range e.Manifest.Members {
		if m.Kind == kind {
			return filepath.Join(e.Dir, name), true
		}
	}
	return "", false
}

// SidecarPath returns where a sidecar member named name was written.
func (e Extracted) SidecarPath(name string) (string, bool) {
	for _, m := range e.Manifest.Members {
		if m.Kind == KindSidecarFile && m.Name == name {
			return filepath.Join(e.Dir, SidecarDir, filepath.FromSlash(name)), true
		}
	}
	return "", false
}

// Extract unpacks a bundle into dest, which must not exist and whose parent must.
// It writes into a fresh sibling temp directory with modes forced to 0600/0700,
// verifies every member's size and sha256 against the manifest, then renames the
// directory into place; on any error nothing is left behind.
func Extract(r io.Reader, dest string, lim Limits) (ex *Extracted, err error) {
	if _, statErr := os.Lstat(dest); statErr == nil {
		return nil, fmt.Errorf("%w: %s", ErrDestExists, dest)
	}
	cr := &limitedSource{r: r, remaining: lim.MaxCompressedTotal}
	m, err := readManifest(cr, lim)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dest), ".ssq-extract-*")
	if err != nil {
		return nil, fmt.Errorf("movebundle: create temp dir: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err = os.Chmod(tmp, dirMode); err != nil {
		return nil, fmt.Errorf("movebundle: chmod temp dir: %w", err)
	}
	if err = extractMembers(cr, tmp, m); err != nil {
		return nil, err
	}
	if err = expectEOF(cr); err != nil {
		return nil, err
	}
	if err = os.Rename(tmp, dest); err != nil {
		return nil, fmt.Errorf("movebundle: rename into place: %w", err)
	}
	return &Extracted{Manifest: *m, Dir: dest}, nil
}

func extractMembers(src io.Reader, tmp string, m *Manifest) error {
	root, err := os.OpenRoot(tmp)
	if err != nil {
		return fmt.Errorf("movebundle: open root: %w", err)
	}
	defer root.Close()
	for i := range m.Members {
		if err := extractOne(src, root, m.Members[i]); err != nil {
			return fmt.Errorf("member %d (%s): %w", i, m.Members[i].Kind, err)
		}
	}
	return syncDir(tmp)
}

func memberRelPath(e MemberEntry) string {
	if e.Kind == KindSidecarFile {
		return filepath.Join(SidecarDir, filepath.FromSlash(e.Name))
	}
	return e.Kind.fileName()
}

func extractOne(src io.Reader, root *os.Root, e MemberEntry) error {
	f, err := createExclusive(root, memberRelPath(e))
	if err != nil {
		return err
	}
	werr := copyMember(src, f, e)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// createExclusive makes parent directories (0700) and creates the file with
// O_EXCL|O_NOFOLLOW so an existing entry or symlink is an error, never followed.
func createExclusive(root *os.Root, rel string) (*os.File, error) {
	if dir := filepath.Dir(rel); dir != "." {
		if err := root.MkdirAll(dir, dirMode); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnsafePath, err)
		}
	}
	f, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, fileMode)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsafePath, err)
	}
	return f, nil
}

func copyMember(src io.Reader, f *os.File, e MemberEntry) error {
	cr := &chunkReader{r: src}
	dec, err := zstd.NewReader(cr,
		zstd.WithDecoderConcurrency(1),
		zstd.WithDecoderMaxMemory(max(uint64(e.Size)*2, decoderMemoryFloor)),
	)
	if err != nil {
		return fmt.Errorf("movebundle: zstd reader: %w", err)
	}
	defer dec.Close()
	sr := newSumReader(io.LimitReader(dec, e.Size+1))
	if _, err := io.Copy(f, sr); err != nil {
		return fmt.Errorf("movebundle: decode: %w", err)
	}
	switch {
	case sr.n > e.Size:
		return ErrDecodedTooLarge
	case sr.n < e.Size:
		return ErrSizeMismatch
	case sr.sumHex() != e.SHA256:
		return ErrHashMismatch
	}
	if err := cr.drain(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("movebundle: fsync: %w", err)
	}
	return f.Chmod(fileMode)
}

func expectEOF(r io.Reader) error {
	var b [1]byte
	n, err := r.Read(b[:])
	if n > 0 {
		return ErrTrailingData
	}
	if err != io.EOF {
		return err
	}
	return nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("movebundle: fsync dir: %w", err)
	}
	return nil
}

// limitedSource caps the total compressed bytes read from the stream.
type limitedSource struct {
	r         io.Reader
	remaining int64
}

func (l *limitedSource) Read(p []byte) (int, error) {
	if l.remaining <= 0 {
		var one [1]byte
		if n, _ := l.r.Read(one[:]); n > 0 {
			return 0, ErrCompressedTooLarge
		}
		return 0, io.EOF
	}
	if int64(len(p)) > l.remaining {
		p = p[:l.remaining]
	}
	n, err := l.r.Read(p)
	l.remaining -= int64(n)
	return n, err
}

// chunkReader presents the [uint32 length][bytes]... frames of one member as a
// byte stream that ends at the zero-length chunk.
type chunkReader struct {
	r    io.Reader
	left uint32
	done bool
}

func (c *chunkReader) Read(p []byte) (int, error) {
	for c.left == 0 {
		if c.done {
			return 0, io.EOF
		}
		var l [4]byte
		if _, err := io.ReadFull(c.r, l[:]); err != nil {
			return 0, fmt.Errorf("%w: %v", ErrBadFrame, err)
		}
		c.left = binary.BigEndian.Uint32(l[:])
		if c.left > chunkSize {
			return 0, fmt.Errorf("%w: chunk of %d bytes", ErrBadFrame, c.left)
		}
		if c.left == 0 {
			c.done = true
		}
	}
	if uint32(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= uint32(n)
	if err == io.EOF && c.left > 0 {
		err = fmt.Errorf("%w: truncated chunk", ErrBadFrame)
	}
	return n, err
}

// drain consumes any member bytes the zstd decoder did not read and fails when
// the member frame carries data past the end of its compressed stream.
func (c *chunkReader) drain() error {
	var scratch [512]byte
	for {
		n, err := c.Read(scratch[:])
		if n > 0 {
			return ErrTrailingData
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
