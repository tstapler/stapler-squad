package server

import (
	"context"

	"github.com/tstapler/stapler-squad/server/analytics"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
)

// BundleStorage serves the session diagnostic bundle: everything from sessions.db
// through the embedded Storage, analytics events from analytics.db. It lives in the
// composition root so server/analytics does not import session.
type BundleStorage struct {
	*session.Storage
	analyticsClient *ent.Client
}

// NewBundleStorage wraps storage; a nil analyticsClient makes the analytics
// section omitted with an error rather than silently empty.
func NewBundleStorage(storage *session.Storage, analyticsClient *ent.Client) *BundleStorage {
	return &BundleStorage{Storage: storage, analyticsClient: analyticsClient}
}

// ListAnalyticsBySessionID reads the session's events from analytics.db.
func (b *BundleStorage) ListAnalyticsBySessionID(ctx context.Context, sessionID string) ([]domain.AnalyticsData, error) {
	return analytics.ListBySessionID(ctx, b.analyticsClient, sessionID)
}
