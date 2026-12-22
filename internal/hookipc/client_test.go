package hookipc

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestClient_should_RespectTotalDeadline_When_HandlerBlocks(t *testing.T) {
	endpoint := testEndpoint(t)
	server, err := NewServer(endpoint, func(ctx context.Context, request ClassificationEnvelope) (ClassificationReply, error) {
		<-ctx.Done()
		return ClassificationReply{}, ctx.Err()
	}, relaxedBudgets)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Close(ctx)
	})

	client, err := NewClient(endpoint, WithClientTimeout(20*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	_, err = client.Classify(context.Background(), validEnvelope(endpoint, "request-timeout"))
	if err == nil {
		t.Fatal("Classify succeeded while handler was blocked")
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("deadline took %s, want bounded failure", elapsed)
	}
}

func TestClassificationReplyValidate_should_RejectReply_When_RequestIDMismatches(t *testing.T) {
	endpoint := testEndpoint(t)
	reply := ClassificationReply{
		ProtocolVersion:     endpoint.ProtocolVersion,
		InstanceFingerprint: endpoint.InstanceFingerprint,
		RequestID:           "other-request",
		Source:              DecisionSourcePrimary,
	}
	if err := reply.Validate(endpoint, "expected-request"); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("Validate error = %v, want ErrInvalidEnvelope", err)
	}
}

func TestWithClientTimeout_should_BoundConnecting_When_Overridden(t *testing.T) {
	t.Parallel()
	client, err := NewClient(testEndpoint(t), WithClientTimeout(time.Nanosecond))
	if err != nil {
		t.Fatal(err)
	}
	// Nothing listens on the endpoint: an expired bound reports a timeout before
	// connecting, while the 100ms default would reach the missing socket.
	_, err = client.client.Transport.(*http.Transport).DialContext(context.Background(), "", "")
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("dial error = %v, want a timeout from the overridden bound", err)
	}
}
