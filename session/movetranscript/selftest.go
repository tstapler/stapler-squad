package movetranscript

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// SelfTestDeadline bounds one self-test run.
	SelfTestDeadline = 30 * time.Second
	// pathLengthTolerance is how far the scratch path length may differ from the real one.
	pathLengthTolerance = 8
	selfTestMarker      = "ssq-selftest-marker"
	selfTestConvID      = "00000000-0000-4000-8000-000000000001"
)

// ResumeRunner runs `claude --resume id` in cwd and returns stdout. It is the only
// seam to the real CLI; tests substitute a fake.
type ResumeRunner func(ctx context.Context, cwd, id string) (stdout string, err error)

// VersionReader reads the installed CLI version text.
type VersionReader func(ctx context.Context) (string, error)

// Capability is the resume-related part of the signed capability report.
type Capability struct {
	CLIVersion string
	ResumeOK   bool
	CheckedAt  time.Time
}

// SelfTester lazily proves that --resume works on this host for the installed CLI
// version, caching the result per version. Nothing here runs at boot.
type SelfTester struct {
	Layout      Layout
	ScratchBase string
	Version     VersionReader
	Run         ResumeRunner
	Now         func() time.Time

	mu    sync.Mutex
	cache map[string]Capability
}

// Check returns the cached capability for the current CLI version, running the
// fixture once when there is none. realTargetPath sizes the scratch path so a
// long-path CLI behaviour shows up here and not on a real session.
func (s *SelfTester) Check(ctx context.Context, realTargetPath string) (Capability, error) {
	ver, err := s.Version(ctx)
	if err != nil {
		return Capability{}, fmt.Errorf("movetranscript: read CLI version: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.cache[ver]; ok {
		return c, nil
	}
	ctx, cancel := context.WithTimeout(ctx, SelfTestDeadline)
	defer cancel()
	ok, err := s.runFixture(ctx, realTargetPath)
	if err != nil {
		return Capability{}, err
	}
	c := Capability{CLIVersion: ver, ResumeOK: ok, CheckedAt: s.Now()}
	if s.cache == nil {
		s.cache = map[string]Capability{}
	}
	s.cache[ver] = c
	return c, nil
}

// StillValidFor reports whether the cached result matches the version read now.
// activate calls it with a fresh version and falls back to the summary on false.
func (s *SelfTester) StillValidFor(currentVersion string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.cache[currentVersion]
	return ok && c.ResumeOK
}

func (s *SelfTester) runFixture(ctx context.Context, realTargetPath string) (bool, error) {
	scratch, err := ScratchDirFor(s.ScratchBase, len(realTargetPath))
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(s.ScratchBase) }()
	body := fmt.Sprintf("{\"type\":\"user\",\"cwd\":%q,\"message\":%q}\n", "/nonexistent/source", selfTestMarker)
	if _, err := s.Layout.Place(scratch, selfTestConvID, bytes.NewReader([]byte(body)), PlaceOptions{}); err != nil {
		return false, fmt.Errorf("movetranscript: place fixture: %w", err)
	}
	defer func() { _ = os.RemoveAll(s.Layout.ProjectDir(scratch)) }()
	out, err := s.Run(ctx, scratch, selfTestConvID)
	if err != nil {
		return false, nil //nolint:nilerr // a failing resume is the result, not an error
	}
	return strings.Contains(out, selfTestMarker), nil
}

// ScratchDirFor creates a directory under base whose absolute path length is within
// pathLengthTolerance of targetLen, so path-length-dependent CLI behaviour is tested.
func ScratchDirFor(base string, targetLen int) (string, error) {
	if err := os.MkdirAll(base, dirPerm); err != nil {
		return "", fmt.Errorf("movetranscript: create scratch base: %w", err)
	}
	abs, err := filepath.Abs(base)
	if err != nil {
		return "", fmt.Errorf("movetranscript: scratch base: %w", err)
	}
	pad := targetLen - len(abs) - 1
	if pad < 1 {
		pad = 1
	}
	dir := filepath.Join(abs, strings.Repeat("p", pad))
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return "", fmt.Errorf("movetranscript: create scratch dir: %w", err)
	}
	return dir, nil
}

// SameLengthClass reports whether two path lengths are within the tolerance.
func SameLengthClass(a, b int) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d <= pathLengthTolerance
}
