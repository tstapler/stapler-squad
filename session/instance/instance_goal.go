package instance

import "github.com/tstapler/stapler-squad/session/sessiongoal"

// Goal returns the cached goal of this instance.
func (i *Instance) Goal() *sessiongoal.State {
	return &i.goalState
}
