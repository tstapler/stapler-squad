package main

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/classifier"
)

func TestRecordResult_should_NotStoreASecret_When_TheLocalPathRecords(t *testing.T) {
	t.Parallel()
	const fakePassword = "hunter2hunter2"
	storage := loadStorage(filepath.Join(t.TempDir(), "analytics.db"))
	t.Cleanup(func() { _ = storage.Close() })
	command := "deploy --password " + fakePassword

	recordResult(storage, classifier.PermissionRequestPayload{
		ToolName: "Bash", ToolInput: map[string]interface{}{"command": command},
	}, classifier.ClassificationResult{Reason: "ran " + command}, 0)

	rows, err := storage.ListAnalyticsSince(context.Background(), time.Time{}, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.NotContains(t, fmt.Sprintf("%+v", rows[0]), fakePassword[:7])
}
