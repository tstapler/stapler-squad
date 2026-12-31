package jules

import "strings"

const suggestedBranchIDLen = 12

// SuggestBranchName returns the jules/{id-slug} branch for a backlog item.
// web-app/src/lib/backlog/julesDispatchGate.ts's suggestBranchName must produce
// the same name.
func SuggestBranchName(itemID string) GitHubBranchRef {
	slug := strings.TrimPrefix(itemID, "bl_")
	if len(slug) > suggestedBranchIDLen {
		slug = slug[:suggestedBranchIDLen]
	}
	return GitHubBranchRef("jules/" + slug)
}
