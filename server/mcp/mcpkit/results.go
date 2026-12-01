package mcpkit

import (
	"encoding/json"
	"fmt"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
)

// FeatureDisabledResult returns a FEATURE_DISABLED error result if enabledCheck
// is set and currently reports false. A nil enabledCheck means always-enabled
// (used by tests that construct handlers directly without wiring the flag).
func FeatureDisabledResult(enabledCheck func() bool) *mcpgo.CallToolResult {
	if enabledCheck != nil && !enabledCheck() {
		return ErrResult(ErrFeatureDisabled, "the backlog feature is disabled", "Enable it via Settings → Features.")
	}
	return nil
}

func ErrResult(code, message, remediation string) *mcpgo.CallToolResult {
	result := MCPResult{Success: false, Error: &MCPError{Code: code, Message: message, Remediation: remediation}}
	b, _ := json.Marshal(result)
	return mcpgo.NewToolResultText(string(b))
}

func OkResult(v any) *mcpgo.CallToolResult {
	b, err := json.Marshal(v)
	if err != nil {
		return ErrResult(ErrInternalError, fmt.Sprintf("marshal response: %v", err), "")
	}
	return mcpgo.NewToolResultText(string(b))
}
