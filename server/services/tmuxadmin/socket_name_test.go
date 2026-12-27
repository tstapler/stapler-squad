package tmuxadmin

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

func TestRestartTmuxServer_ShouldReturnInvalidArgument_When_SocketIsNotAPlainName(t *testing.T) {
	t.Parallel()
	for _, socket := range []string{"../ssq-x", "a/b", "/tmp/ssq-none", "-ssq", ".", "..", "has space", "nul\x00byte"} {
		_, err := RestartTmuxServer(context.Background(), connect.NewRequest(&sessionv1.RestartTmuxServerRequest{ServerSocket: socket}))
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "socket %q", socket)
	}
}
