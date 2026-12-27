package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseWaiverDirective_should_NameEveryCriterion_Only_When_TheWholeAnswerIsADirective(t *testing.T) {
	t.Parallel()
	// Typed numbers are the 1-based ones the item shows; the result is 0-based indices.
	accept := map[string][]int{
		"close: waive AC1-4":               {0, 1, 2, 3},
		"Waive AC 1, 3 and 4.":             {0, 2, 3},
		"waive criteria 3 & 2":             {1, 2},
		"waive AC1, AC3":                   {0, 2},
		"waive acceptance criterion #5":    {4},
		"please waive ACs 1-2, 2, and AC5": {0, 1, 4},
	}
	for in, want := range accept {
		got, ok := ParseWaiverDirective(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{
		"do not waive AC1", "don't waive AC 1", "waive AC", "waive all", "waive AC 4-1",
		"waive AC 0-100000", "waive AC1 but not AC2", "Waive criterion", "waive AC and", "",
		// There is no criterion 0, so a list naming it is not guessed at.
		"waive AC 0", "waive AC 0, 2", "waive AC 0-3",
	} {
		got, ok := ParseWaiverDirective(in)
		assert.False(t, ok, "%q parsed as %v", in, got)
	}
}
