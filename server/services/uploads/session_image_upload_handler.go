package uploads

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/instance"
)

const (
	sessionUploadMaxBytes = 10 * 1024 * 1024 // 10 MB
	sessionUploadDirMode  = 0o750
	sessionUploadFileMode = 0o600
)

// instanceFinder resolves a session by ID without restarting sessions.
// Implemented by ReviewQueuePoller.
type instanceFinder interface {
	FindInstance(sessionID string) *instance.Instance
}

// SessionImageUploadHandler saves uploaded files to a session's uploads/ directory
// and returns the absolute path so the terminal process can reference the file.
type SessionImageUploadHandler struct {
	storage session.InstanceStore
	finder  instanceFinder // preferred: in-memory lookup via poller
}

// NewSessionImageUploadHandler creates a new handler backed by the given InstanceStore.
// Pass the ReviewQueuePoller as finder to avoid the LoadInstances() restart side-effect.
// The handler accepts any file type (not limited to images) up to 10 MB.
func NewSessionImageUploadHandler(storage session.InstanceStore, finder instanceFinder) *SessionImageUploadHandler {
	return &SessionImageUploadHandler{storage: storage, finder: finder}
}

// sessionImageUploadResponse is the JSON returned on success.
type sessionImageUploadResponse struct {
	Path     string `json:"path"`
	Filename string `json:"filename"`
}

// sanitizeFilename strips path components and limits length to 100 characters.
// Returns "upload" if the sanitized result is empty or a reserved name.
func sanitizeFilename(name string) string {
	// filepath.Base removes any directory component (path traversal defense).
	name = filepath.Base(name)
	// Replace any remaining path separators and null bytes.
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 {
			return '_'
		}
		return r
	}, name)
	// Limit to 100 characters preserving the extension when feasible.
	if len(name) > 100 {
		ext := filepath.Ext(name)
		prefixLen := 100 - len(ext)
		if prefixLen > 0 {
			name = truncateUTF8(name, prefixLen) + ext
		} else {
			// Extension itself is too long — truncate the whole thing.
			name = truncateUTF8(name, 100)
		}
	}
	if name == "" || name == "." || name == ".." {
		name = "upload"
	}
	return name
}

// truncateUTF8 cuts s to at most n bytes without splitting a rune; a split rune is invalid
// UTF-8 that macOS filesystems reject at create time.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// uploadsDirIn returns where <workspace>/uploads really is, relative to workspace
// (which must have symlinks resolved). A link may point anywhere inside it; one
// that leads out or nowhere is an error.
func uploadsDirIn(workspace string) (string, error) {
	return uploadsDirWith(workspace, filepath.EvalSymlinks)
}

// uploadsDirWith is uploadsDirIn with the symlink resolver injected, so a test can
// simulate the concurrent-create race deterministically.
func uploadsDirWith(workspace string, evalSymlinks func(string) (string, error)) (string, error) {
	path := filepath.Join(workspace, "uploads")
	target, err := evalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		if _, lerr := os.Lstat(path); errors.Is(lerr, os.ErrNotExist) {
			return "uploads", nil
		}
		// A concurrent upload created it between the two calls; resolve it again.
		target, err = evalSymlinks(path)
	}
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(workspace, target)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("uploads is outside the session directory")
	}
	// A directory of its own: not the session directory itself, nor repository internals.
	if rel == "." || slices.ContainsFunc(strings.Split(rel, string(filepath.Separator)), func(c string) bool { return strings.EqualFold(c, ".git") }) {
		return "", errors.New("uploads must be a directory of its own")
	}
	return rel, nil
}

// createUpload makes a new file "<dir>/<millis>-<random>-name" under root.
func createUpload(root *os.Root, dir, name string) (*os.File, string, error) {
	var lastErr error
	for range 100 {
		n, err := rand.Int(rand.Reader, big.NewInt(1<<32))
		if err != nil {
			return nil, "", err
		}
		rel := filepath.Join(dir, fmt.Sprintf("%d-%s-%s", time.Now().UnixMilli(), n, name))
		f, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, sessionUploadFileMode)
		if err == nil {
			return f, rel, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, "", err
		}
		lastErr = err
	}
	return nil, "", lastErr
}

// +http: POST /api/v1/upload-image upload:file
// HandleUpload processes a multipart/form-data POST with fields "session_id" and "file",
// saves the file to <session directory>/uploads/ and returns the absolute path as JSON.
// Any file type is accepted (not limited to images); the per-file size cap is 10 MB.
func (h *SessionImageUploadHandler) HandleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Limit body to 10 MB file + multipart overhead (boundaries, headers, session_id field).
	r.Body = http.MaxBytesReader(w, r.Body, sessionUploadMaxBytes+64*1024)
	if err := r.ParseMultipartForm(sessionUploadMaxBytes); err != nil {
		if strings.Contains(err.Error(), "request body too large") {
			http.Error(w, "file too large (max 10 MB)", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "bad multipart form", http.StatusBadRequest)
		return
	}

	sessionID := r.FormValue("session_id")
	if sessionID == "" {
		http.Error(w, "session_id is required", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "file field required: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()
	// MaxBytesReader leaves room for multipart framing, so the file is checked on its own.
	if header.Size > sessionUploadMaxBytes {
		http.Error(w, "file too large (max 10 MB)", http.StatusRequestEntityTooLarge)
		return
	}

	// Read first 512 bytes to detect empty uploads, then seek back so the full
	// file (including the first 512 bytes) is written to disk.
	buf := make([]byte, 512)
	n, _ := file.Read(buf)
	buf = buf[:n]

	if len(buf) == 0 {
		http.Error(w, "uploaded file is empty", http.StatusBadRequest)
		return
	}

	// Seek back so the full file (including the first 512 bytes) is written to disk.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// Resolve session using live in-memory state when available (avoids restarting
	// all sessions as a side-effect of LoadInstances → FromInstanceData → Start).
	var inst *instance.Instance
	if h.finder != nil {
		inst = h.finder.FindInstance(sessionID)
	}
	if inst == nil {
		// Fallback: storage scan (also covers the no-poller test path).
		instances, err := h.storage.LoadInstances()
		if err != nil {
			log.Error("[SessionImageUpload] LoadInstances", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		for _, i := range instances {
			if i.MatchesID(sessionID) {
				inst = i
				break
			}
		}
	}
	if inst == nil {
		log.Error("[SessionImageUpload] session not found", "session", sessionID)
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	// The session's own directory: its worktree, never the main checkout behind it.
	workspace := inst.Workspace().ActiveDir
	if workspace == "" {
		http.Error(w, "session has no working directory", http.StatusUnprocessableEntity)
		return
	}

	// Paused sessions may have had their worktree removed.
	realWorkspace, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		http.Error(w, "session working directory is not accessible", http.StatusUnprocessableEntity)
		return
	}
	root, err := os.OpenRoot(realWorkspace)
	if err != nil {
		log.Error("[SessionImageUpload] OpenRoot failed", "dir", workspace, "err", err)
		http.Error(w, "session working directory is not accessible", http.StatusUnprocessableEntity)
		return
	}
	defer func() { _ = root.Close() }()
	uploadsDir := filepath.Join(workspace, "uploads")
	relDir, err := uploadsDirIn(realWorkspace)
	if err != nil {
		log.Warn("[SessionImageUpload] uploads directory not usable", "dir", uploadsDir, "err", err)
		http.Error(w, "uploads directory is not usable", http.StatusUnprocessableEntity)
		return
	}
	if err := root.MkdirAll(relDir, sessionUploadDirMode); err != nil {
		log.Error("[SessionImageUpload] MkdirAll failed", "dir", uploadsDir, "err", err)
		http.Error(w, "failed to create uploads directory", http.StatusInternalServerError)
		return
	}

	f, relPath, err := createUpload(root, relDir, sanitizeFilename(header.Filename))
	if err != nil {
		log.Error("[SessionImageUpload] create failed", "dir", uploadsDir, "err", err)
		http.Error(w, "failed to save file", http.StatusInternalServerError)
		return
	}
	savedPath := filepath.Join(uploadsDir, filepath.Base(relPath))

	// Deferred cleanup on write error — avoids partial files on disk.
	var writeErr error
	defer func() {
		if writeErr != nil {
			_ = root.Remove(relPath)
		}
	}()

	if _, writeErr = io.Copy(f, file); writeErr != nil {
		_ = f.Close()
		log.Error("[SessionImageUpload] write failed", "err", writeErr)
		http.Error(w, "failed to save file", http.StatusInternalServerError)
		return
	}
	_ = f.Close()

	log.Info("[SessionImageUpload] saved file", "session", sessionID, "path", savedPath)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(sessionImageUploadResponse{
		Path:     savedPath,
		Filename: filepath.Base(savedPath),
	})
}
