package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseWaiverDirective_should_NameEveryCriterion_Only_When_TheWholeAnswerIsADirective(t *testing.T) {
	t.Parallel()
	accept := map[string][]int{
		"close: waive AC1-4":               {1, 2, 3, 4},
		"Waive AC 0, 2 and 3.":             {0, 2, 3},
		"waive criteria 2 & 1":             {1, 2},
		"waive AC1, AC3":                   {1, 3},
		"waive acceptance criterion #5":    {5},
		"please waive ACs 0-1, 1, and AC4": {0, 1, 4},
	}
	for in, want := range accept {
		got, ok := ParseWaiverDirective(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{
		"do not waive AC1", "don't waive AC 1", "waive AC", "waive all", "waive AC 4-1",
		"waive AC 0-100000", "waive AC1 but not AC2", "Waive criterion", "waive AC and", "",
	} {
		got, ok := ParseWaiverDirective(in)
		assert.False(t, ok, "%q parsed as %v", in, got)
	}
}
