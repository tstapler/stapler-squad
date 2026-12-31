package writelease

import "time"

// AcquiredAtForTest returns when the lease was granted.
func (l *HeldLease) AcquiredAtForTest() time.Time { return l.acquiredAt }
