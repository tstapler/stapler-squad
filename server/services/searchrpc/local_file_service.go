package searchrpc

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/fsops"
)

// LocalFileService serves the directories and files BrowsePolicy allows over HTTP.
// Authentication is handled by the server middleware chain — local HTTP has
// no auth, remote HTTPS requires WebAuthn.
type LocalFileService struct {
	policy      fsops.BrowsePolicy
	prewarmDone chan struct{}
}

// WaitPrewarm blocks until the start-up prewarm has returned, so a shutdown can join it.
func (s *LocalFileService) WaitPrewarm() { <-s.prewarmDone }

// NewLocalFileService creates a LocalFileService; the zero policy allows the home directory only.
func NewLocalFileService(policy fsops.BrowsePolicy) *LocalFileService {
	return newLocalFileService(policy, policy.Prewarm)
}

// newLocalFileService starts prewarm in the background, so that the first request finds the
// credential directories being read.
func newLocalFileService(policy fsops.BrowsePolicy, prewarm func()) *LocalFileService {
	s := &LocalFileService{policy: policy, prewarmDone: make(chan struct{})}
	go func() {
		defer close(s.prewarmDone)
		prewarm()
	}()
	return s
}

type localFileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
}

type listDirectoryResponse struct {
	Path    string           `json:"path"`
	Parent  string           `json:"parent"`
	Entries []localFileEntry `json:"entries"`
	Total   int              `json:"total"`
	HasMore bool             `json:"has_more"`
}

const maxLocalDirEntries = 2000

// ListLocalDirectory handles GET /api/local/files/list?path=/some/dir
// Defaults to the user home directory when path is omitted.
func (s *LocalFileService) ListLocalDirectory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	rawPath := r.URL.Query().Get("path")
	if rawPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			http.Error(w, "could not determine home directory", http.StatusInternalServerError)
			return
		}
		rawPath = home
	}

	dir := filepath.Clean(rawPath)
	if !filepath.IsAbs(dir) {
		http.Error(w, "path must be absolute", http.StatusBadRequest)
		return
	}

	// The policy sees the path as asked for: it refuses ".." rather than cleaning it away.
	listed, err := s.policy.Listing(rawPath)
	if err != nil {
		writeBrowseError(w, dir, "directory not found", err)
		return
	}
	// The names come from the directory that was decided on, opened and checked as such.
	dirFile, err := listed.Open()
	if err != nil {
		writeBrowseError(w, dir, "directory not found", err)
		return
	}
	dirEntries, err := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if err != nil {
		writeBrowseError(w, dir, "directory not found", err)
		return
	}
	realDir, show := listed.Dir, listed.Show

	entries := make([]localFileEntry, 0, len(dirEntries))
	for _, e := range dirEntries {
		if !show(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		isDir := e.IsDir()
		if info.Mode()&os.ModeSymlink != 0 {
			// DirEntry.IsDir() reflects the symlink itself, not its target — resolve
			// it with Stat (follows symlinks) so symlinked directories are navigable.
			// A dangling/broken symlink falls back to non-navigable rather than erroring.
			if target, statErr := os.Stat(filepath.Join(realDir, e.Name())); statErr == nil {
				isDir = target.IsDir()
			} else {
				isDir = false
			}
		}
		entries = append(entries, localFileEntry{
			Name:    e.Name(),
			Path:    filepath.Join(dir, e.Name()),
			IsDir:   isDir,
			Size:    info.Size(),
			ModTime: info.ModTime().UTC().Format(time.RFC3339),
		})
	}

	// Directories first, then files, both sorted alphabetically.
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})

	total := len(entries)
	hasMore := false
	if total > maxLocalDirEntries {
		entries = entries[:maxLocalDirEntries]
		hasMore = true
	}

	parent := ""
	if dir != "/" {
		parent = filepath.Dir(dir)
	}

	log.Info("[LocalFileService] list", "path", dir, "entries", len(entries), "total", total, "has_more", hasMore)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(listDirectoryResponse{
		Path:    dir,
		Parent:  parent,
		Entries: entries,
		Total:   total,
		HasMore: hasMore,
	}); err != nil {
		log.Error("[LocalFileService] encode response", "err", err)
	}
}

// ServeLocalFile handles GET /api/local/serve/<absolute-path>.
// The path arrives after StripPrefix removes "/api/local/serve", leaving
// the absolute filesystem path (double leading slash is normalised by
// filepath.Clean on Unix).
func (s *LocalFileService) ServeLocalFile(w http.ResponseWriter, r *http.Request) {
	if slices.Contains(strings.Split(r.URL.Path, "/"), "..") {
		http.Error(w, "invalid URL path", http.StatusBadRequest)
		return
	}
	filePath := filepath.Clean(r.URL.Path)
	if !filepath.IsAbs(filePath) {
		http.Error(w, "path must be absolute", http.StatusBadRequest)
		return
	}

	browsed, err := s.policy.Resolve(filePath)
	if err != nil {
		writeBrowseError(w, filePath, "not found", err)
		return
	}
	if browsed.IsDir() {
		http.Error(w, "path is a directory; use /api/local/files/list", http.StatusBadRequest)
		return
	}
	// Only a regular file is served, and only the one that was decided on.
	f, info, err := browsed.OpenFile()
	if err != nil {
		writeBrowseError(w, filePath, "not found", err)
		return
	}
	defer func() { _ = f.Close() }()

	contentType, err := localContentType(f, filePath)
	if err != nil {
		writeBrowseError(w, filePath, "not found", err)
		return
	}

	log.Info("[LocalFileService] serve", "path", filePath)
	fsops.SetUserContentHeaders(w.Header(), contentType)
	http.ServeContent(w, r, filepath.Base(filePath), info.ModTime(), f)
}

// localContentType resolves the type the way http.ServeContent would, ahead of it.
func localContentType(f io.ReadSeeker, path string) (string, error) {
	if t := mime.TypeByExtension(filepath.Ext(path)); t != "" {
		return t, nil
	}
	buf := make([]byte, 512)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	return http.DetectContentType(buf[:n]), nil
}

func writeBrowseError(w http.ResponseWriter, path, notFound string, err error) {
	switch {
	case errors.Is(err, fsops.ErrNotBrowsable):
		http.Error(w, fsops.ErrNotBrowsable.Error(), http.StatusForbidden)
	case errors.Is(err, fsops.ErrNotDir), errors.Is(err, syscall.ENOTDIR):
		http.Error(w, "not a directory", http.StatusBadRequest)
	case errors.Is(err, fsops.ErrNotRegular), errors.Is(err, syscall.ELOOP):
		http.Error(w, "not a regular file", http.StatusForbidden)
	case errors.Is(err, os.ErrNotExist):
		http.Error(w, notFound, http.StatusNotFound)
	case errors.Is(err, os.ErrPermission):
		http.Error(w, "permission denied", http.StatusForbidden)
	default:
		log.Error("[LocalFileService] file access failed", "path", path, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}
