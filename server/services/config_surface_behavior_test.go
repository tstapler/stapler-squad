package services

import (
	"testing"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

func TestAssertConfigChangesBehavior_PassesWhenObservableDiffers(t *testing.T) {
	t.Parallel()
	svctest.AssertConfigChangesBehavior(t, func(v any) any { return v.(int) > 5 }, 1, 10)
}
