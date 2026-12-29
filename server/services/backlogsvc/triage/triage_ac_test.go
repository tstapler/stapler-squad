package triage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/headless"
)

func TestDeriveAcFromDescription_Success(t *testing.T) {
	t.Parallel()
	pool := &fakeHeadlessPool{response: derivedACJSON}
	item := &backlogdto.BacklogItemData{ID: "i1", Title: "t", Description: "make foo testable"}

	got, err := deriveAcFromDescription(t.Context(), pool, "", t.TempDir(), item, "summary")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "go test ./foo passes", got[0].Text)
	assert.Contains(t, pool.firstCall().userPrompt, "make foo testable")
	assert.Equal(t, headless.FeatureKeyTriage, pool.firstCall().key)
	assert.True(t, pool.firstCall().opts.FreshSession)
}

func TestDeriveAcFromDescription_EmptyResponse_ReturnsNoCriteria(t *testing.T) {
	t.Parallel()
	pool := &fakeHeadlessPool{response: emptyDerivation}
	got, err := deriveAcFromDescription(t.Context(), pool, "", t.TempDir(), &backlogdto.BacklogItemData{ID: "i1"}, "")
	require.NoError(t, err)
	assert.Empty(t, got)
}
