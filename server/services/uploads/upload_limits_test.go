package uploads

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSessionImageUpload_ShouldNotFollowAnUploadsLinkOutOfTheSession(t *testing.T) {
	t.Parallel()
	store, dir := fixtureStore(t)
	outside := t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "uploads")))

	rr := httptest.NewRecorder()
	NewSessionImageUploadHandler(store, nil).HandleUpload(rr, buildUploadRequest(t, "session-123", "a.jpg", jpegMagic()))

	assert.NotEqual(t, http.StatusOK, rr.Code)
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestMultipartUploads_ShouldRefuseAFileOverTheStatedCap(t *testing.T) {
	t.Parallel()
	store, _ := fixtureStore(t)
	backlog, err := NewBacklogAttachmentUploadHandler(t.TempDir())
	require.NoError(t, err)
	over := append(pngMagic(), make([]byte, sessionUploadMaxBytes+1-len(pngMagic()))...)

	rr := httptest.NewRecorder()
	NewSessionImageUploadHandler(store, nil).HandleUpload(rr, buildUploadRequest(t, "session-123", "a.png", over))
	assert.Equal(t, http.StatusRequestEntityTooLarge, rr.Code, "session")

	rr = httptest.NewRecorder()
	backlog.HandleUpload(rr, buildBacklogAttachmentRequest(t, "a.png", over))
	assert.Equal(t, http.StatusRequestEntityTooLarge, rr.Code, "backlog")
}

func TestFileUpload_ShouldAnswer413_When_TheBodyExceedsTheReadLimit(t *testing.T) {
	t.Parallel()
	h, _ := newFileUploadHandler(t)

	rr := postJSON(t, h, fileUploadRequest{Data: base64.StdEncoding.EncodeToString(make([]byte, maxUploadBytes+64*1024))})

	assert.Equal(t, http.StatusRequestEntityTooLarge, rr.Code)
}
