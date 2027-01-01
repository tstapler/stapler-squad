package main

// pinned.go is `check --pinned`, the hook an app-launched session is given through
// --settings. Unlike a plain check it fails closed: exit 2 (block) unless the server
// answered. The socket and instance come from argv, so no environment variable redirects it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/internal/hookipc"
	"github.com/tstapler/stapler-squad/pkg/classifier"
)

const (
	// pinnedDeadline rides out a short server restart. It must stay below the hook's own
	// timeout in settings, because claude runs the tool when it times a hook out.
	pinnedDeadline = 20 * time.Second
	// pinnedAttemptTimeout bounds one request; the client default (100ms) is far too
	// short for a caller that refuses on failure.
	pinnedAttemptTimeout = 2 * time.Second
	pinnedRetryDelay     = 250 * time.Millisecond

	pinnedBlockExit = 2
)

// runPinnedCheck returns the exit code. The whole run, stdin included, is bounded.
func runPinnedCheck(socket, instance string, deadline time.Duration, in io.Reader, out, errOut io.Writer) int {
	var reply bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- pinnedClassify(socket, instance, deadline, in, &reply) }()

	var err error
	select {
	case err = <-done:
	case <-time.After(deadline + pinnedAttemptTimeout):
		err = errors.New("timed out")
	}
	if err == nil {
		_, err = out.Write(reply.Bytes())
	}
	if err != nil {
		fmt.Fprintf(errOut, "Refused: Stapler Squad could not check this tool call (%v). This session refuses tool calls until the check works.\n", err)
		return pinnedBlockExit
	}
	return 0
}

func pinnedClassify(socket, instance string, deadline time.Duration, in io.Reader, out io.Writer) error {
	var payload classifier.PermissionRequestPayload
	if err := json.NewDecoder(in).Decode(&payload); err != nil {
		return fmt.Errorf("unreadable hook input: %w", err)
	}
	// A question to the user is not a permission gate.
	if strings.EqualFold(payload.ToolName, "AskUserQuestion") {
		return nil
	}
	if payload.Source == "" {
		payload.Source = "claude"
	}
	endpoint := hookipc.HookEndpoint{
		SocketPath:          socket,
		InstanceFingerprint: hookipc.InstanceFingerprint(instance),
		ProtocolVersion:     hookipc.CurrentProtocolVersion,
	}
	client, err := hookipc.NewClient(endpoint, hookipc.WithClientTimeout(pinnedAttemptTimeout))
	if err != nil {
		return err
	}
	dial := func(string) (hookipc.HookEndpoint, hookipc.Transport, error) { return endpoint, client, nil }
	for giveUp := time.Now().Add(deadline); ; time.Sleep(pinnedRetryDelay) {
		err = classifyViaResident(payload, dial, os.LookupEnv, out)
		if errors.Is(err, hookipc.ErrRequestTooLarge) {
			return holdUnchecked(payload.PermissionMode, out)
		}
		var status *hookipc.StatusError
		rejected := errors.As(err, &status) && status.Code >= 400 && status.Code < 500
		if err == nil || rejected || time.Now().After(giveUp) {
			return err
		}
	}
}

// holdUnchecked leaves a call that is too large to classify to a person.
func holdUnchecked(permissionMode string, out io.Writer) error {
	decision, reason := classifier.PolicyHoldDecision(permissionMode, "This call is too large for Stapler Squad to check.")
	return json.NewEncoder(out).Encode(hookOutput{HookSpecificOutput: hookSpecificOutput{
		HookEventName: "PreToolUse", PermissionDecision: decision, PermissionDecisionReason: reason,
	}})
}
