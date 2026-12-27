package uploads

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/log"
)

const (
	backlogAttachmentMaxBytes = 10 * 1024 * 1024 // 10 MB
	backlogAttachmentDirMode  = 0o750
	backlogAttachmentFileMode = 0o600
)

// backlogAttachmentAllowedTypes maps sniffed content types (via http.DetectContentType,
// not the client-declared MIME type or filename extension) to a safe file extension.
// Deliberately excludes image/svg+xml — SVG is XML and can embed <script>.
var backlogAttachmentAllowedTypes = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// BacklogAttachmentUploadHandler saves uploaded images for backlog item
// descriptions to a durable directory, independent of any session.
//
// ponytail: uploads aren't tracked by item ID, so a file can outlive its
// backlog item (upload succeeds, item creation fails/is deleted) and become
// an orphan on disk. Accepted as YAGNI until proven — add a tracked
// attachment list + delete-on-item-delete wiring if orphan growth becomes a
// real problem.
type BacklogAttachmentUploadHandler struct {
	dir string
	// logPrefix names the instance in log lines ("BacklogAttachmentUpload", "WorkflowAttachmentUpload").
	logPrefix string
}

// NewBacklogAttachmentUploadHandler creates a handler that saves into dir,
// creating it if necessary. Returns an error if dir cannot be created so the
// caller can fail registration instead of installing a handler backed by a
// possibly-missing directory.
func NewBacklogAttachmentUploadHandler(dir string) (*BacklogAttachmentUploadHandler, error) {
	return newImageAttachmentUploadHandler(dir, "BacklogAttachmentUpload")
}

// NewWorkflowAttachmentUploadHandler creates the same validated image uploader
// for workflow-run attachments, saving into its own dir.
func NewWorkflowAttachmentUploadHandler(dir string) (*BacklogAttachmentUploadHandler, error) {
	return newImageAttachmentUploadHandler(dir, "WorkflowAttachmentUpload")
}

func newImageAttachmentUploadHandler(dir, logPrefix string) (*BacklogAttachmentUploadHandler, error) {
	if err := os.MkdirAll(dir, backlogAttachmentDirMode); err != nil {
		return nil, fmt.Errorf("cannot create attachment dir %q: %w", dir, err)
	}
	return &BacklogAttachmentUploadHandler{dir: dir, logPrefix: logPrefix}, nil
}

// +http: POST /api/v1/upload-workflow-attachment upload:workflow-attachment
// HandleWorkflowUpload is HandleUpload registered for a workflow-run attachment
// handler (see NewWorkflowAttachmentUploadHandler); same validation and response.
func (h *BacklogAttachmentUploadHandler) HandleWorkflowUpload(w http.ResponseWriter, r *http.Request) {
	h.HandleUpload(w, r)
}

type backlogAttachmentUploadResponse struct {
	Path     string `json:"path"`
	Filename string `json:"filename"`
}

// +http: POST /api/v1/upload-backlog-attachment upload:backlog-attachment
// HandleUpload processes a multipart/form-data POST with a "file" field.
// Unlike the session upload handler, this validates the file is a real
// raster image via magic bytes — not just the declared MIME type or
// filename extension — since these attachments are embedded directly into
// markdown and rendered without further review.
func (h *BacklogAttachmentUploadHandler) HandleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, backlogAttachmentMaxBytes+64*1024)
	if err := r.ParseMultipartForm(backlogAttachmentMaxBytes); err != nil {
		if strings.Contains(err.Error(), "request body too large") {
			http.Error(w, "file too large (max 10 MB)", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "bad multipart form", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "file field required: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()
	// MaxBytesReader leaves room for multipart framing, so the file is checked on its own.
	if header.Size > backlogAttachmentMaxBytes {
		http.Error(w, "file too large (max 10 MB)", http.StatusRequestEntityTooLarge)
		return
	}

	buf := make([]byte, 512)
	n, _ := file.Read(buf)
	buf = buf[:n]
	if len(buf) == 0 {
		http.Error(w, "uploaded file is empty", http.StatusBadRequest)
		return
	}

	sniffed := http.DetectContentType(buf)
	ext, ok := backlogAttachmentAllowedTypes[sniffed]
	if !ok {
		http.Error(w, fmt.Sprintf("unsupported file type: %s (only PNG, JPEG, GIF, and WebP images are allowed)", sniffed), http.StatusUnsupportedMediaType)
		return
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// Sanitize the client-supplied filename, then force the extension to match
	// the sniffed content type — the declared filename extension is untrusted.
	safeName := sanitizeFilename(header.Filename)
	safeStem := strings.TrimSuffix(safeName, filepath.Ext(safeName))
	ts := time.Now().UnixMilli()
	pattern := fmt.Sprintf("%d-*-%s%s", ts, safeStem, ext)

	f, err := os.CreateTemp(h.dir, pattern)
	if err != nil {
		log.Error("["+h.logPrefix+"] CreateTemp failed", "dir", h.dir, "err", err)
		http.Error(w, "failed to save file", http.StatusInternalServerError)
		return
	}
	savedPath := f.Name()

	var writeErr error
	defer func() {
		if writeErr != nil {
			_ = os.Remove(savedPath)
		}
	}()

	if _, writeErr = io.Copy(f, file); writeErr != nil {
		_ = f.Close()
		log.Error("["+h.logPrefix+"] write failed", "err", writeErr)
		http.Error(w, "failed to save file", http.StatusInternalServerError)
		return
	}
	_ = f.Close()

	if err := os.Chmod(savedPath, backlogAttachmentFileMode); err != nil {
		log.Error("["+h.logPrefix+"] chmod failed (non-fatal)", "err", err)
	}

	log.Info("["+h.logPrefix+"] saved file", "path", savedPath)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(backlogAttachmentUploadResponse{
		Path:     savedPath,
		Filename: filepath.Base(savedPath),
	})
}
