package sessionstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
)

func TestInitialReceiveError_should_NotReportClientHalfCloseAsInternal(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want connect.Code
	}{
		{"half close", io.EOF, connect.CodeInvalidArgument},
		{"wrapped half close", fmt.Errorf("recv: %w", io.EOF), connect.CodeInvalidArgument},
		{"client cancel", context.Canceled, connect.CodeCanceled},
		{"deadline", context.DeadlineExceeded, connect.CodeDeadlineExceeded},
		{"transport fault", errors.New("boom"), connect.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, connect.CodeOf(initialReceiveError(tc.err)))
		})
	}
}
