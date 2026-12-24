package analytics

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestListBySessionIDWithoutClientReportsError(t *testing.T) {
	_, err := ListBySessionID(context.Background(), nil, "x")
	require.Error(t, err)
}
