// Package windowfocus serves the FocusWindow RPC: it raises an already-running developer app.
package windowfocus

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"

	"connectrpc.com/connect"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/middleware"
)

// Service serves the FocusWindow RPC.
type Service struct {
	activator WindowActivator
	// PeerAddr reads a request's socket peer; nil means req.Peer().Addr. Tests set it.
	PeerAddr func(connect.AnyRequest) string
}

// NewService creates a service that activates windows through Launch Services.
func NewService() *Service {
	return &Service{activator: newLaunchServicesActivator()}
}

// FocusWindow activates a window for the specified application.
// Uses Launch Services (lsappinfo + open) on macOS, which raises no per-app
// Automation (Apple Events) consent dialog.
func (s *Service) FocusWindow(
	ctx context.Context,
	req *connect.Request[sessionv1.FocusWindowRequest],
) (*connect.Response[sessionv1.FocusWindowResponse], error) {
	if err := s.checkCallerIsThisHost(req); err != nil {
		return nil, err
	}

	platform := detectPlatform()

	// Need at least bundle_id or app_name
	bundleID := ""
	if req.Msg.BundleId != nil {
		bundleID = *req.Msg.BundleId
	}
	appName := ""
	if req.Msg.AppName != nil {
		appName = *req.Msg.AppName
	}

	if bundleID == "" && appName == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("bundle_id or app_name is required"))
	}

	// Only macOS is supported currently
	if platform != "darwin" {
		return connect.NewResponse(&sessionv1.FocusWindowResponse{
			Success:  false,
			Message:  fmt.Sprintf("window activation not supported on platform: %s", platform),
			Platform: platform,
		}), nil
	}

	if isBlockedTarget(bundleID, appName) {
		blockedTarget := bundleID
		if blockedTarget == "" {
			blockedTarget = appName
		}
		log.Info("FocusWindow skipped for non-developer app", "bundle", bundleID, "app", appName)
		return connect.NewResponse(&sessionv1.FocusWindowResponse{
			Success:  false,
			Message:  fmt.Sprintf("Focus Window is not supported for %q (not a developer app)", blockedTarget),
			Platform: platform,
		}), nil
	}

	if err := s.activator.Activate(ctx, bundleID, appName); err != nil {
		log.Warn("failed to activate window", "bundle", bundleID, "app", appName, "err", err)

		message := fmt.Sprintf("failed to activate window: %v", err)
		if errors.Is(err, ErrAppNotRunning) {
			targetApp := bundleID
			if targetApp == "" {
				targetApp = appName
			}
			message = fmt.Sprintf("Application '%s' is not running", targetApp)
		}

		return connect.NewResponse(&sessionv1.FocusWindowResponse{
			Success:  false,
			Message:  message,
			Platform: platform,
		}), nil
	}

	log.Info("window activated successfully", "bundle", bundleID, "app", appName)
	return connect.NewResponse(&sessionv1.FocusWindowResponse{
		Success:  true,
		Message:  "Window activated successfully",
		Platform: platform,
	}), nil
}

// checkCallerIsThisHost allows a request whose socket peer is this machine. Forwarding
// headers can only narrow that: a proxied request must name this machine in every hop.
func (s *Service) checkCallerIsThisHost(req *connect.Request[sessionv1.FocusWindowRequest]) error {
	peer := req.Peer().Addr
	if s.PeerAddr != nil {
		peer = s.PeerAddr(req)
	}
	if middleware.PeerIsThisHost(peer) && forwardedClientIsThisHost(req.Header()) {
		return nil
	}
	return connect.NewError(connect.CodePermissionDenied, fmt.Errorf("FocusWindow can only be called from localhost"))
}

func forwardedClientIsThisHost(h http.Header) bool {
	if !middleware.HasProxyHeader(h) {
		return true
	}
	hops := append(h.Values("X-Real-IP"), h.Values("X-Forwarded-For")...)
	for _, value := range hops {
		for hop := range strings.SplitSeq(value, ",") {
			if !middleware.IPIsThisHost(strings.TrimSpace(hop)) {
				return false
			}
		}
	}
	return len(hops) > 0
}

// detectPlatform returns the current operating system.
func detectPlatform() string {
	switch osVal := os.Getenv("GOOS"); osVal {
	case "":
		// GOOS not set, use runtime detection
		return runtime.GOOS
	default:
		return osVal
	}
}
