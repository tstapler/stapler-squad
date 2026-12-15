package movetranscript

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

const (
	dirPerm  = 0o700
	filePerm = 0o600
	// origSuffix names the stale transcript kept aside by a replace until the move finalizes.
	origSuffix = ".orig"
)

// PlaceOptions control Place.
type PlaceOptions struct {
	// Replace is set for a return move (ping-pong): a stale transcript from an
	// earlier move may exist and is replaced only when it is a byte prefix of the
	// incoming one.
	Replace bool
}

// PlaceResult reports where the transcript landed.
type PlaceResult struct {
	Path     string
	OrigPath string // set when a stale transcript was moved aside
}

// Place writes the transcript read from src to the path the target computes for
// (worktree, id). The destination directory must not be a symlink; the file is
// created with mode 0600 in a 0700 directory via a temp file and a no-clobber link,
// so an existing transcript is never overwritten in place.
func (l Layout) Place(worktree, id string, src io.Reader, opts PlaceOptions) (PlaceResult, error) {
	dest, err := l.TranscriptPath(worktree, id)
	if err != nil {
		return PlaceResult{}, err
	}
	root, err := l.openProjectRoot(worktree)
	if err != nil {
		return PlaceResult{}, err
	}
	defer root.Close()

	name := id + ".jsonl"
	tmpName, err := writeTemp(root, name, src)
	if err != nil {
		return PlaceResult{}, err
	}
	defer func() { _ = root.Remove(tmpName) }()

	res := PlaceResult{Path: dest}
	if _, statErr := root.Lstat(name); statErr == nil {
		if !opts.Replace {
			return PlaceResult{}, fmt.Errorf("%w: %s", ErrDestExists, dest)
		}
		if err := setAsideIfPrefix(root, name, tmpName); err != nil {
			return PlaceResult{}, err
		}
		res.OrigPath = dest + origSuffix
	}
	if err := root.Link(tmpName, name); err != nil {
		if res.OrigPath != "" {
			// The stale file was set aside for this link; put it back so a failed place loses nothing.
			_ = root.Rename(name+origSuffix, name)
		}
		return PlaceResult{}, fmt.Errorf("%w: %v", ErrDestExists, err)
	}
	return res, nil
}

// openProjectRoot creates the project directory if needed, refuses a symlink in
// its place, and returns a root confined to it.
func (l Layout) openProjectRoot(worktree string) (*os.Root, error) {
	dir := l.ProjectDir(worktree)
	if info, err := os.Lstat(dir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: %s", ErrDestIsSymlink, dir)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("movetranscript: %s is not a directory", dir)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("movetranscript: stat project dir: %w", err)
	} else if err := os.MkdirAll(dir, dirPerm); err != nil {
		return nil, fmt.Errorf("movetranscript: create project dir: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("movetranscript: open project dir: %w", err)
	}
	return root, nil
}

func writeTemp(root *os.Root, base string, src io.Reader) (string, error) {
	for i := 0; i < 8; i++ {
		tmp := fmt.Sprintf(".%s.part%d", base, i)
		f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, filePerm)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("movetranscript: create temp: %w", err)
		}
		if _, err := io.Copy(f, src); err != nil {
			f.Close()
			_ = root.Remove(tmp)
			return "", fmt.Errorf("movetranscript: write temp: %w", err)
		}
		if err := f.Sync(); err != nil {
			f.Close()
			_ = root.Remove(tmp)
			return "", fmt.Errorf("movetranscript: fsync temp: %w", err)
		}
		if err := f.Close(); err != nil {
			_ = root.Remove(tmp)
			return "", fmt.Errorf("movetranscript: close temp: %w", err)
		}
		return tmp, nil
	}
	return "", fmt.Errorf("movetranscript: no free temp name for %s", base)
}

// setAsideIfPrefix renames the existing file to <name>.orig when it is a byte
// prefix of the incoming temp file; otherwise it reports ErrTranscriptDiverged.
func setAsideIfPrefix(root *os.Root, name, incoming string) error {
	if _, err := root.Lstat(name + origSuffix); err == nil {
		return fmt.Errorf("%w: %s", ErrOrigExists, name+origSuffix)
	}
	ok, err := isPrefix(root, name, incoming)
	if err != nil {
		return err
	}
	if !ok {
		return ErrTranscriptDiverged
	}
	if err := root.Rename(name, name+origSuffix); err != nil {
		return fmt.Errorf("movetranscript: set aside stale transcript: %w", err)
	}
	return nil
}

func isPrefix(root *os.Root, stale, incoming string) (bool, error) {
	a, err := root.Open(stale)
	if err != nil {
		return false, fmt.Errorf("movetranscript: open stale: %w", err)
	}
	defer a.Close()
	b, err := root.Open(incoming)
	if err != nil {
		return false, fmt.Errorf("movetranscript: open incoming: %w", err)
	}
	defer b.Close()
	const block = 64 << 10
	bufA, bufB := make([]byte, block), make([]byte, block)
	for {
		n, errA := io.ReadFull(a, bufA)
		if n == 0 && errors.Is(errA, io.EOF) {
			return true, nil
		}
		m, _ := io.ReadFull(b, bufB[:n])
		if m < n || !bytes.Equal(bufA[:n], bufB[:n]) {
			return false, nil
		}
		if errA != nil {
			if errors.Is(errA, io.ErrUnexpectedEOF) || errors.Is(errA, io.EOF) {
				return true, nil
			}
			return false, fmt.Errorf("movetranscript: read stale: %w", errA)
		}
	}
}

// FinalizeOrig removes the .orig copy kept by a replace once the move has finalized.
func (l Layout) FinalizeOrig(worktree, id string) error {
	dest, err := l.TranscriptPath(worktree, id)
	if err != nil {
		return err
	}
	if err := os.Remove(dest + origSuffix); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("movetranscript: remove .orig: %w", err)
	}
	return nil
}

// RestoreOrig puts the stale transcript back after a replace was rolled back. It is idempotent:
// when the .orig is gone and the transcript is in place it does nothing.
func (l Layout) RestoreOrig(worktree, id string) error {
	dest, err := l.TranscriptPath(worktree, id)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dest + origSuffix); err != nil {
		if _, derr := os.Lstat(dest); derr == nil && errors.Is(err, os.ErrNotExist) {
			return nil // already restored: the stale transcript is back in place
		}
		return fmt.Errorf("movetranscript: no .orig to restore: %w", err)
	}
	if err := os.Rename(dest+origSuffix, dest); err != nil {
		return fmt.Errorf("movetranscript: restore .orig: %w", err)
	}
	return nil
}

// RemovePlaced deletes a transcript that Place created where none existed, when the move that
// placed it is rolled back. A missing file is already removed.
func (l Layout) RemovePlaced(worktree, id string) error {
	dest, err := l.TranscriptPath(worktree, id)
	if err != nil {
		return err
	}
	if err := os.Remove(dest); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("movetranscript: remove placed transcript: %w", err)
	}
	return nil
}
