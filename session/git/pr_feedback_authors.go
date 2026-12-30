package git

import (
	"slices"
	"time"
)

// FeedbackAuthorsSince returns the distinct authors, sorted, of countable
// feedback newer than since (nil means all).
func (s *PRStatus) FeedbackAuthorsSince(since *time.Time) []string {
	var authors []string
	for _, item := range slices.Concat(s.commentReviews, s.countableGeneralComments()) {
		if since == nil || item.at.After(*since) {
			authors = append(authors, item.author)
		}
	}
	slices.Sort(authors)
	return slices.Compact(authors)
}
