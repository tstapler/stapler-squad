package scenario

import "time"

func approvalsBundle(_ time.Time) Bundle {
	return Bundle{
		// The session's Browser tab stays disabled until passthrough is on (needs Chrome on the host).
		Flags: []FlagSetting{{Name: "browser-passthrough", Enabled: true}},
		ApprovalRules: []ApprovalRule{
			{ID: "demo-git-push-ask", Name: "Ask before git push", ToolName: "Bash", CommandPattern: "^git push", Reason: "Pushing a branch needs a person.", Decision: "AUTO_DECISION_ESCALATE", RiskLevel: "medium", Priority: 950},
			{ID: "demo-rm-deny", Name: "Deny recursive delete", ToolName: "Bash", CommandPattern: "^rm -rf", Decision: "AUTO_DECISION_DENY", RiskLevel: "high", Priority: 940},
			{ID: "demo-go-test-allow", Name: "Allow go test", ToolName: "Bash", CommandPattern: "^go test", Decision: "AUTO_DECISION_ALLOW", RiskLevel: "low", Priority: 930},
			{ID: "demo-git-diff-allow", Name: "Allow git diff and status", ToolName: "Bash", CommandPattern: "^git (diff|status)", Decision: "AUTO_DECISION_ALLOW", RiskLevel: "low", Priority: 920},
			{ID: "demo-read-allow", Name: "Allow file reads", ToolName: "Read", CommandPattern: ".*", Decision: "AUTO_DECISION_ALLOW", RiskLevel: "low", Priority: 910},
		},
		Terminals: []Terminal{
			{ID: "appr-pending", Title: "refactor-session-store", Transcript: "approval-pending.txt", Repo: repoCheckout, Worktree: true, Branch: "feature/repository-interface", Category: "Backend", Tags: []string{"Refactor"}, Edits: sessionStoreEdits()},
			{ID: "appr-browser", Title: "storefront-preview", Transcript: "browser-preview.txt", Repo: repoStorefront, Category: "Frontend", Tags: []string{"UX"}, Page: storefrontPage},
			{ID: "appr-gate", Title: "checkout-release", Transcript: "release-idle.txt", Prompt: "release-prompt.txt", Repo: repoCheckout, Category: "Backend", Tags: []string{"Release"}},
		},
		HookRequests: approvalTraffic(),
	}
}

// approvalTraffic mixes allowed, denied and escalated requests so every analytics tile is non-zero.
func approvalTraffic() []HookRequest {
	const checkout, search, infra = "checkout-retry-logic", "search-index-rebuild", "autoscaling-tuning"
	req := func(id, session, tool, command string) HookRequest {
		return HookRequest{ID: id, Session: session, Tool: tool, Command: command}
	}
	return []HookRequest{
		req("hk-01", checkout, "Bash", "go test ./checkout/..."),
		req("hk-02", checkout, "Bash", "git diff --stat"),
		req("hk-03", checkout, "Read", ""),
		req("hk-04", search, "Bash", "git status"),
		req("hk-05", search, "Bash", "go test ./search/..."),
		req("hk-06", search, "Read", ""),
		req("hk-07", infra, "Bash", "go test ./infra/..."),
		req("hk-08", infra, "Bash", "rm -rf build"),
		req("hk-09", search, "Bash", "rm -rf node_modules"),
		req("hk-10", infra, "Bash", "git push origin feature/hpa-tuning"),
		req("hk-11", checkout, "Bash", "git push origin feature/retry-backoff"),
	}
}
