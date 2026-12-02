package domain

import "testing"

func TestGetMuxExternalPermissions_should_AllowAttachAndDestroyButNotPauseOrGit(t *testing.T) {
	t.Parallel()
	p := GetMuxExternalPermissions()
	if !p.CanView || !p.CanAttach || !p.CanSendCommand || !p.CanDestroy || !p.CanAddToQueue {
		t.Errorf("mux sessions must be viewable, attachable, writable, destroyable and queueable: %+v", p)
	}
	if p.CanPause || p.CanResume || p.CanModifyGit {
		t.Errorf("mux sessions must not be pausable, resumable or git-modifiable: %+v", p)
	}
	if !p.RequiresConfirmation["destroy"] {
		t.Error("destroy must require confirmation")
	}
}
