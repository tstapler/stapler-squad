package srctext

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUncommented_should_DropDisabledCalls(t *testing.T) {
	t.Parallel()
	got := Uncommented("package p\n\nfunc f() {\n\t// line()\n\t/* block() */\n\tkept() // trailing()\n}\n")

	assert.Contains(t, got, "kept()")
	for _, gone := range []string{"line()", "block()", "trailing()"} {
		assert.NotContains(t, got, gone)
	}
}
