// Package steer holds the handlers that deliver a backlog item's outcome back to its
// work session or its owner: PR-fix and review-verdict steering, owner escalation,
// shipping a PR, ship status and PR cleanup holds. BacklogService embeds them.
// A leaf: it never imports backlogsvc.
package steer
