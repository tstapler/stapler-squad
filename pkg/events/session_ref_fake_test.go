package events

import "github.com/tstapler/stapler-squad/session/domain"

type fakeSession struct{ snap domain.InstanceSnapshot }

func newFakeSession(title string) *fakeSession {
	return &fakeSession{snap: domain.InstanceSnapshot{Title: title}}
}

func (f *fakeSession) Snapshot() *domain.InstanceSnapshot { return &f.snap }
func (f *fakeSession) GetStableID() string                { return f.snap.Title }
func (f *fakeSession) Started() bool                      { return true }
