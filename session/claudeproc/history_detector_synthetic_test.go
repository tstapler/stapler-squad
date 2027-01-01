package claudeproc

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractMsgContent_ShouldMarkRecordsNobodyTyped(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		field     string
		synthetic bool
	}{
		"typed, no origin":   {`"uuid":"u"`, false},
		"human origin":       {`"origin":{"kind":"human"}`, false},
		"task notification":  {`"origin":{"kind":"task-notification"}`, true},
		"meta":               {`"isMeta":true`, true},
		"compaction summary": {`"isCompactSummary":true`, true},
		"sidechain":          {`"isSidechain":true`, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var raw ConversationMessage
			line := `{"type":"user",` + tc.field + `,"message":{"role":"user","content":"go on"}}`
			require.NoError(t, json.Unmarshal([]byte(line), &raw))

			msg, ok := ExtractMsgContent(raw)

			require.True(t, ok)
			assert.Equal(t, tc.synthetic, msg.Synthetic)
		})
	}
}
