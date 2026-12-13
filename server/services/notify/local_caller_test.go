package notify

import (
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

// The server only sees loopback peers here, so the verdict rests on the forwarding headers.
func TestSendNotification_ShouldDecideByForwardingHeaders_When_PeerIsLoopback(t *testing.T) {
	t.Parallel()
	const path = "/session.v1.SessionService/SendNotification"
	srv := httptest.NewServer(connect.NewUnaryHandler(path, (&NotificationService{}).SendNotification))
	t.Cleanup(srv.Close)
	client := connect.NewClient[sessionv1.SendNotificationRequest, sessionv1.SendNotificationResponse](srv.Client(), srv.URL+path)

	// An empty request stops at validation, so InvalidArgument means the caller was accepted.
	for name, c := range map[string]struct {
		headers map[string]string
		want    connect.Code
	}{
		"direct":                 {nil, connect.CodeInvalidArgument},
		"local proxy hop":        {map[string]string{"X-Forwarded-For": "127.0.0.1"}, connect.CodeInvalidArgument},
		"remote client":          {map[string]string{"X-Forwarded-For": "203.0.113.9"}, connect.CodePermissionDenied},
		"remote real-ip":         {map[string]string{"X-Real-IP": "203.0.113.9"}, connect.CodePermissionDenied},
		"other client header":    {map[string]string{"X-Real-IP": "127.0.0.1", "Forwarded": "for=203.0.113.9"}, connect.CodePermissionDenied},
		"proxy hides the client": {map[string]string{"Via": "1.1 proxy"}, connect.CodePermissionDenied},
	} {
		req := connect.NewRequest(&sessionv1.SendNotificationRequest{})
		for k, v := range c.headers {
			req.Header().Set(k, v)
		}
		_, err := client.CallUnary(t.Context(), req)
		assert.Equal(t, c.want, connect.CodeOf(err), name)
	}
}
