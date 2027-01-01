package server

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/internal/hookipc"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/approvals"
	"github.com/tstapler/stapler-squad/server/services/domainage"
)

type hookIPCState struct {
	classifier *approvals.HookClassifier

	// notify tells the owner something; nil means log only.
	notify     func(*events.Event)
	retryFirst time.Duration // first retry delay; zero means hookIPCRetryFirst

	mu     sync.Mutex
	server *hookipc.Server
	closed bool
}

func newHookIPCState(deps *ServerDependencies) *hookIPCState {
	if deps == nil || deps.SessionService == nil {
		return nil
	}
	c := approvals.NewHookClassifier(deps.SessionService.GetClassifier(), deps.SessionService.ClassificationRecorder())
	c.SetHookReplier(deps.SessionService.HookReplier())
	s := &hookIPCState{classifier: c}
	if deps.EventBus != nil {
		s.notify = deps.EventBus.Publish
	}
	return s
}

const (
	hookIPCRetryFirst = time.Second
	hookIPCRetryMax   = 30 * time.Second
)

// startWithRetry starts the endpoint, and on failure keeps trying until ctx ends: with
// session_hook_pinning on, pinned sessions refuse every tool call while it is down.
func (s *hookIPCState) startWithRetry(ctx context.Context, background func(func())) {
	if s == nil {
		return
	}
	err := s.Start()
	if err == nil {
		return
	}
	pinning := config.FlagOn(config.FlagSessionHookPinning)
	log.Error("hook classifier endpoint unavailable; retrying", "pinned_sessions_refused", pinning, "err", err)
	if pinning && s.notify != nil {
		s.notify(events.NewNotificationEvent(
			"system", "System", "hook-ipc-unavailable",
			int32(sessionv1.NotificationType_NOTIFICATION_TYPE_ERROR),
			int32(sessionv1.NotificationPriority_NOTIFICATION_PRIORITY_HIGH),
			"Claude sessions are refusing tool calls",
			"The hook socket could not be opened ("+err.Error()+"). Sessions with a pinned hook refuse every tool call until it opens. It is being retried.",
			nil,
		))
	}
	background(func() {
		delay := s.retryFirst
		if delay <= 0 {
			delay = hookIPCRetryFirst
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			if err := s.Start(); err == nil {
				log.Info("hook classifier endpoint is up")
				return
			}
			delay = min(2*delay, hookIPCRetryMax)
		}
	})
}

// setDomainChecker must be called before Start.
func (s *hookIPCState) setDomainChecker(d *domainage.DomainAgeChecker, sessions liveInstanceFinder) {
	if s != nil && s.classifier != nil {
		s.classifier.SetDomainChecker(d, sessions)
	}
}

func (s *hookIPCState) Start() error {
	if s == nil || s.classifier == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server != nil || s.closed {
		return nil
	}
	endpoint, err := hookipc.ResolveEndpoint("")
	if err != nil {
		return fmt.Errorf("start hook ipc: %w", err)
	}
	server, err := hookipc.NewServer(endpoint, s.classifier.Classify)
	if err != nil {
		return fmt.Errorf("start hook ipc: %w", err)
	}
	if err := server.Start(); err != nil {
		return fmt.Errorf("start hook ipc: %w", err)
	}
	s.server = server
	return nil
}

func (s *hookIPCState) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	server := s.server
	s.server = nil
	s.closed = true
	s.mu.Unlock()
	if server == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Close(ctx)
}
