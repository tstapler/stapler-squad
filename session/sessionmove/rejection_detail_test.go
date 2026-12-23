package sessionmove

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRejectionDetail_should_AppendABoundedPrintableReason(t *testing.T) {
	t.Parallel()
	assert.Equal(t, ": untrusted: peer not approved", rejectionDetail([]byte("untrusted: peer not approved\n")))
	assert.Equal(t, "", rejectionDetail([]byte("  \n")))
	assert.Equal(t, ": a b", rejectionDetail([]byte("a\x00b")), "control bytes never reach the message")
	assert.Len(t, rejectionDetail([]byte(strings.Repeat("x", 5000))), len(": ")+120)
}
