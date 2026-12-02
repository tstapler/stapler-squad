// Package autonomysvc mimics server/services/autonomysvc/readoption.go, a file in the
// automated-lifecycle set: the boot re-adoption pass starts drivers for persisted sessions.
package autonomysvc

type inst struct{}

func (i *inst) IsArchived() bool { return false }

type svc struct{}

func (s *svc) StartAutonomousDriverForInstance(i *inst) {}

// readoptSkipReason is predicate-shaped (last result bool) and checks archival itself, so
// a call to it counts as the guard, exactly like the real helper.
func (s *svc) readoptSkipReason(i *inst) (string, bool) {
	if i.IsArchived() {
		return "archived", true
	}
	return "", false
}

// The shape the real pass must keep: the skip-reason helper runs before the start.
func (s *svc) ReadoptDrivers(all []*inst) {
	for _, i := range all {
		if reason, _ := s.readoptSkipReason(i); reason != "" {
			continue
		}
		s.StartAutonomousDriverForInstance(i)
	}
}

// Removing the archival check is the regression the lint exists to catch.
func (s *svc) ReadoptWithoutGuard(all []*inst) {
	for _, i := range all {
		s.StartAutonomousDriverForInstance(i) // want `StartAutonomousDriverForInstance\(\) revives`
	}
}
