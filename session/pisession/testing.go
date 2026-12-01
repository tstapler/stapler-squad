package pisession

import "github.com/tstapler/stapler-squad/session/detection"

// SetStatusForTest sets the inferred status, so a test can drive the status poller without a pi subprocess.
func (p *PiStatusSource) SetStatusForTest(status detection.DetectedStatus) {
	p.status.Store(int32(status))
}

// SetSessionExistsForTest replaces the check for pi's session file.
func (s *State) SetSessionExistsForTest(exists func(id string) bool) {
	s.sessionExists = exists
}

// SetSupportedForTest replaces the pi-support feature flag for this state.
func (s *State) SetSupportedForTest(on bool) {
	s.supportedOverride = &on
}

// SetSourceForTest installs a running source without going through Start's program and
// registrar checks.
func (s *State) SetSourceForTest(src *PiStatusSource) {
	s.statusSrc.Store(src)
}
