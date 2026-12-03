package instance

import (
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
)

// BuildSnapshot builds a point-in-time InstanceSnapshot from i; see record.BuildSnapshot. The
// caller holds i.mu so every field is stable. domain.InstanceSnapshot's field set must be kept in
// sync with Instance's mutable fields: record.BuildSnapshot is the one place that reads them all.
func BuildSnapshot(i *Instance) *domain.InstanceSnapshot { return record.BuildSnapshot(&i.rec) }
