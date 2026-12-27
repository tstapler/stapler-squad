//go:build embed_tmux

package tmux

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// tmuxEmbedded holds the raw bytes of the platform-specific tmux binary.
// Populated at compile time from session/tmux/embed/tmux, which is built by:
//
//	make build-tmux-embed
//
// If the file doesn't exist, `go build -tags embed_tmux` will fail with a clear
// compile error — run the prerequisite first.
//
//go:embed embed/tmux
var tmuxEmbedded []byte

var (
	extractOnce sync.Once
	extractPath string
	extractErr  error
)

// Binary returns the path to the embedded tmux binary, extracting it to the
// user's cache directory on first call. TMUX_BIN env var still overrides this
// so tests and developers can point at a different binary, unless it is older.
func Binary() string {
	if bin := tmuxBinOverride(); bin != "" {
		return bin
	}
	if path := extractedTmux(); path != "" {
		return path
	}
	// Extraction failed: fall back to whatever "tmux" is on PATH.
	// This is better than a hard crash at startup.
	return "tmux"
}

func init() { pinnedTmuxPath = extractedTmux }

// extractedTmux returns the extracted embedded binary, "" if extraction failed.
func extractedTmux() string {
	extractOnce.Do(func() {
		extractPath, extractErr = extractEmbeddedTmux()
	})
	if extractErr != nil {
		return ""
	}
	return extractPath
}

func extractEmbeddedTmux() (string, error) {
	if len(tmuxEmbedded) == 0 {
		return "", fmt.Errorf("embedded tmux binary is empty (run: make build-tmux-embed)")
	}

	cacheDir, err := os.UserCacheDir()
	if err != nil {
		cacheDir = os.TempDir()
	}
	dir := filepath.Join(cacheDir, "stapler-squad", "tmux", runtime.GOOS+"_"+runtime.GOARCH)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("creating tmux cache dir: %w", err)
	}
	return extractBinary(dir, tmuxEmbedded)
}
