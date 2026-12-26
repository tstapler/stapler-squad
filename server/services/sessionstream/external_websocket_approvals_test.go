package sessionstream

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/detection"
)

func TestApprovalCountsJSON_should_EscapeSocketPath(t *testing.T) {
	t.Parallel()
	hostile := `/tmp/a"b\c},"injected":9`
	body, err := approvalCountsJSON(map[string][]*detection.ApprovalRequest{
		hostile: {{}, {}},
	})
	require.NoError(t, err)

	var got map[string]int
	require.NoError(t, json.Unmarshal(body, &got), "body must be valid JSON: %s", body)
	assert.Equal(t, map[string]int{hostile: 2}, got)
}

func TestApprovalCountsJSON_should_EncodeEmptyAsObject(t *testing.T) {
	t.Parallel()
	body, err := approvalCountsJSON(nil)
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(body))
}
