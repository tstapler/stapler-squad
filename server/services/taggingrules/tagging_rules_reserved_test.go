package taggingrules

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

// The RPC and the MCP upsert_tagging_rule tool both go through this service.
func TestUpsertTaggingRule_should_RefuseAReservedOutputTag(t *testing.T) {
	t.Parallel()
	for _, tag := range []string{"backlog:work", "backlog:revision", "backlog:review", "backlog:triage", "backlog:diagnose"} {
		svc, engine := newTestTaggingRulesService(t, nil)
		before := engine.Rules()

		_, err := svc.UpsertTaggingRule(context.Background(), TaggingRuleSpec{ID: "r", Name: "r", NamePattern: ".", OutputTag: tag, Enabled: true})
		require.ErrorIs(t, err, ErrTaggingRuleValidation, tag)

		_, rpcErr := svc.UpsertTaggingRuleRPC(context.Background(), connect.NewRequest(&sessionv1.UpsertTaggingRuleRequest{
			Rule: &sessionv1.TaggingRuleProto{Name: "r", NamePattern: ".", OutputTag: tag, Enabled: true},
		}))
		require.Error(t, rpcErr, tag)
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(rpcErr), tag)
		assert.Equal(t, before, engine.Rules(), "a refused rule never reaches the engine")
	}
	svc, _ := newTestTaggingRulesService(t, nil)
	_, err := svc.UpsertTaggingRule(context.Background(), TaggingRuleSpec{ID: "ok", Name: "ok", NamePattern: ".", OutputTag: "Hotfix", Enabled: true})
	require.NoError(t, err)
}

// A rule stored before reserved output tags were refused is ignored when the engine is built.
func TestTaggingRulesStore_ToRules_should_IgnoreAStoredRuleWithAReservedOutputTag(t *testing.T) {
	t.Parallel()
	svc, _ := newTestTaggingRulesService(t, nil)
	svc.rulesStore.mu.Lock()
	svc.rulesStore.specs = append(svc.rulesStore.specs,
		TaggingRuleSpec{ID: "old", Name: "old", NamePattern: ".", OutputTag: "backlog:work", Enabled: true, Source: "user"},
		TaggingRuleSpec{ID: "fine", Name: "fine", NamePattern: ".", OutputTag: "Hotfix", Enabled: true, Source: "user"})
	svc.rulesStore.mu.Unlock()

	rules := svc.rulesStore.ToRules()

	require.Len(t, rules, 1)
	assert.Equal(t, "Hotfix", rules[0].OutputTag)
}
