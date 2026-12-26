package pipelinemode

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/internal/entdbtest"
	"github.com/tstapler/stapler-squad/session/stagecfg"
)

// firstShippedSeed is the 2026-07-24 default, copied from a live install.
func firstShippedSeed(t *testing.T) stagecfg.PipelineModeCreateInput {
	t.Helper()
	raw, err := os.ReadFile("testdata/sdd_seed_2026_07_24.json")
	require.NoError(t, err)
	in := stagecfg.PipelineModeCreateInput{Slug: DefaultSDDPipelineModeSlug, Enabled: true}
	require.NoError(t, json.Unmarshal(raw, &in))
	return in
}

func seedThenBoot(t *testing.T, in stagecfg.PipelineModeCreateInput) *ent.PipelineMode {
	t.Helper()
	repo := stagecfg.NewEntPipelineModeRepository(entdbtest.NewClient(t))
	_, err := repo.Create(t.Context(), in)
	require.NoError(t, err)
	require.NoError(t, EnsureDefaultSDDPipelineMode(t.Context(), repo))
	row, err := repo.GetBySlug(t.Context(), DefaultSDDPipelineModeSlug)
	require.NoError(t, err)
	return row
}

func TestEnsureDefaultSDDPipelineMode_should_Upgrade_When_RowIsUneditedOldDefault(t *testing.T) {
	t.Parallel()
	old := firstShippedSeed(t)
	old.Enabled = false

	row := seedThenBoot(t, old)

	assert.Equal(t, currentSDDSeedHash, rowSeedHash(row))
	assert.False(t, row.Enabled, "an upgrade must keep the operator's enabled setting")
}

func TestEnsureDefaultSDDPipelineMode_should_LeaveRow_When_Edited(t *testing.T) {
	t.Parallel()
	edited := firstShippedSeed(t)
	edited.InitialPromptTemplate += "\nmy own rule"

	row := seedThenBoot(t, edited)

	assert.Equal(t, edited.InitialPromptTemplate, row.InitialPromptTemplate)
	assert.Equal(t, edited.ReviewCommandTemplate, row.ReviewCommandTemplate)
}

func TestSDDSeedHash_should_MatchShippedDefault(t *testing.T) {
	t.Parallel()
	assert.Equal(t, currentSDDSeedHash, inputSeedHash(defaultSDDPipelineModeInput()),
		"the seeded text changed: move currentSDDSeedHash into previousSDDSeedHashes and record the new hash")
	assert.NotContains(t, previousSDDSeedHashes, currentSDDSeedHash)
}

func TestSDDSeed_should_HaveNoPollingOrShipAnywayInstruction(t *testing.T) {
	t.Parallel()
	raw, err := json.Marshal(defaultSDDPipelineModeInput())
	require.NoError(t, err)
	text := strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(string(raw), `\n`, " ")), " "))
	for _, banned := range []string{
		"wait a bit", "check again", "keep checking", "re-check overall status", "stay in this session, wait",
		"anyway", "looped without", "review looped",
	} {
		assert.NotContains(t, text, banned)
	}
}
