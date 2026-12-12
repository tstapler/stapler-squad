package movetranscript

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"time"
)

// StabilityGap is how long two stat readings are apart: the transcript must not
// change in between, which proves the source session is idle.
const StabilityGap = 200 * time.Millisecond

// Sleeper waits for d or until ctx ends. It is injected so tests need no real sleep.
type Sleeper func(ctx context.Context, d time.Duration) error

// RealSleep is the production Sleeper.
func RealSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("movetranscript: sleep: %w", ctx.Err())
	case <-t.C:
		return nil
	}
}

// Snapshot is a stable reading of a transcript file.
type Snapshot struct {
	Path    string
	Size    int64
	ModTime time.Time
	SHA256  string
}

// TakeSnapshot reads size and mtime, waits StabilityGap, reads them again, hashes
// the file and reads them a third time. Any difference is ErrTranscriptNotStable.
func TakeSnapshot(ctx context.Context, path string, sleep Sleeper) (Snapshot, error) {
	first, err := os.Stat(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: %v", ErrTranscriptMissing, err)
	}
	if err := sleep(ctx, StabilityGap); err != nil {
		return Snapshot{}, err
	}
	second, err := os.Stat(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: %v", ErrTranscriptMissing, err)
	}
	if first.Size() != second.Size() || !first.ModTime().Equal(second.ModTime()) {
		return Snapshot{}, ErrTranscriptNotStable
	}
	sum, err := hashFile(path)
	if err != nil {
		return Snapshot{}, err
	}
	third, err := os.Stat(path)
	if err != nil || third.Size() != second.Size() || !third.ModTime().Equal(second.ModTime()) {
		return Snapshot{}, ErrTranscriptNotStable
	}
	return Snapshot{Path: path, Size: second.Size(), ModTime: second.ModTime(), SHA256: sum}, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("movetranscript: open for hash: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("movetranscript: hash: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Open returns the snapshotted file for streaming into a bundle.
func (s Snapshot) Open() (io.ReadCloser, error) { return os.Open(s.Path) }
