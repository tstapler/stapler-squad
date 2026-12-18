//go:build ssqstock

package git

import (
	"context"
	"io"

	"github.com/tstapler/stapler-squad/session/git/backend"
)

const negotiationAvailable = false

func negotiatePack(context.Context, string, backend.CommitSHA, []backend.CommitSHA, io.Writer) (int64, error) {
	return 0, errNegotiationUnavailable
}
