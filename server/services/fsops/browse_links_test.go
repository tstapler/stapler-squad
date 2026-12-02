package fsops

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeLinks is an in-memory tree: directories exist, links point at their text.
type fakeLinks struct {
	dirs  map[string]bool
	links map[string]string
}

type fakeInfo struct {
	name string
	mode os.FileMode
}

func (i fakeInfo) Name() string       { return i.name }
func (i fakeInfo) Size() int64        { return 0 }
func (i fakeInfo) Mode() os.FileMode  { return i.mode }
func (i fakeInfo) ModTime() time.Time { return time.Time{} }
func (i fakeInfo) IsDir() bool        { return i.mode.IsDir() }
func (i fakeInfo) Sys() any           { return nil }

func (f fakeLinks) Lstat(name string) (os.FileInfo, error) {
	if _, ok := f.links[name]; ok {
		return fakeInfo{filepath.Base(name), os.ModeSymlink}, nil
	}
	if f.dirs[name] {
		return fakeInfo{filepath.Base(name), os.ModeDir}, nil
	}
	return nil, &fs.PathError{Op: "lstat", Path: name, Err: os.ErrNotExist}
}

func (f fakeLinks) Readlink(name string) (string, error) {
	if t, ok := f.links[name]; ok {
		return t, nil
	}
	return "", &fs.PathError{Op: "readlink", Path: name, Err: os.ErrInvalid}
}

func TestResolveLinks(t *testing.T) {
	t.Parallel()
	tree := fakeLinks{
		dirs: map[string]bool{"/": true, "/a": true, "/a/b": true, "/real": true, "/real/sub": true},
		links: map[string]string{
			"/loop":      "nothing/../loop",
			"/self":      "self",
			"/pingpong1": "pingpong2", "/pingpong2": "pingpong1",
			"/abs":      "/real",
			"/rel":      "real/sub",
			"/a/up":     "../real",
			"/through":  "/a/b/..",
			"/dangling": "/missing/place",
		},
	}
	for i := 0; i < 60; i++ { // a chain longer than the kernel allows
		tree.links["/chain"+strconv.Itoa(i)] = "chain" + strconv.Itoa(i+1)
	}
	tree.links["/chain60"] = "real"

	for path, want := range map[string]string{
		"/real/sub":                "/real/sub",
		"/abs/sub":                 "/real/sub",
		"/rel":                     "/real/sub",
		"/a/up/sub":                "/real/sub",
		"/abs/../a":                "/a",
		"/through/real":            "/a/real",
		"/dangling":                "/missing/place",
		"/real/missing/deeper.txt": "/real/missing/deeper.txt",
		"/real/./sub//":            "/real/sub",
	} {
		got, err := resolveLinks(tree, path)
		require.NoError(t, err, path)
		assert.Equal(t, want, got, path)
	}
	for _, path := range []string{
		"/loop", "/self", "/pingpong1", "/chain0", "/loop/x", "/missing/../real",
	} {
		_, err := resolveLinks(tree, path)
		assert.Truef(t, errors.Is(err, ErrNotBrowsable), "%s: %v", path, err)
	}
	got, err := resolveLinks(tree, "/chain30") // 31 links left: within the limit
	require.NoError(t, err)
	assert.Equal(t, "/real", got)
}

// Whatever the links are, the resolver returns: every link costs a hop.
func FuzzResolveLinksTerminates(f *testing.F) {
	f.Add("a=b;b=a", "/a")
	f.Add("loop=nothing/../loop", "/loop")
	f.Add("x=/x/../x;y=x/y", "/y/y/y")
	f.Add("a=../a;b=a/b", "/b/../b")
	f.Fuzz(func(t *testing.T, spec, path string) {
		tree := fakeLinks{dirs: map[string]bool{"/": true, "/d": true}, links: map[string]string{}}
		for _, pair := range strings.Split(spec, ";") {
			if name, target, ok := strings.Cut(pair, "="); ok && name != "" && !strings.ContainsRune(name, '/') {
				tree.links["/"+name] = target
			}
		}
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		got, err := resolveLinks(tree, path)
		if err == nil {
			assert.True(t, filepath.IsAbs(got), got)
		}
	})
}
