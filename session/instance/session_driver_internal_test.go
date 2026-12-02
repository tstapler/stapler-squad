package instance

import (
	"testing"

	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// UT-21: TestMarkSessionNeedsAttention_NilReviewQueue — nil queue must not panic.
func TestMarkSessionNeedsAttention_NilReviewQueue(t *testing.T) {
	t.Parallel()
	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title: "test-nil-queue",
			UUID:  "test-uuid-1",
		})
		built.reviewQueue = nil
		return built
	}()
	// Should not panic.
	MarkSessionNeedsAttention(inst, "test reason")
}
