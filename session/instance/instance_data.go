package instance

import "github.com/tstapler/stapler-squad/session/instance/fields"

// data is the embedding name for fields.Data. It is unexported so the exported fields stay
// promoted on Instance (inst.Title) while outside code cannot name or replace the whole block.
type data = fields.Data

// NewWithData returns an Instance holding d. Like a bare struct literal it publishes no snapshot
// and starts no actor, and a keyed literal cannot set promoted fields, so literals go through this.
// Runtime fields are assigned afterwards.
func NewWithData(d fields.Data) *Instance {
	i := &Instance{}
	i.data = d
	return i
}
