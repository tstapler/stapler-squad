package triage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/workflows"
	"github.com/tstapler/stapler-squad/session/domain"
)

func TestResolveTriageModel(t *testing.T) {
	t.Parallel()
	fam := workflows.DefaultModelFamilies()
	cases := []struct {
		name            string
		cfg             *config.Config
		program, pinned string
		want            string
	}{
		{"default applies when unpinned", nil, "", "", fam["sonnet"]},
		{"pipeline pin wins", nil, "", "family:opus", fam["opus"]},
		{"configured family", &config.Config{HeadlessTriageModel: "family:haiku"}, "claude", "", fam["haiku"]},
		{"concrete configured id passes through", &config.Config{HeadlessTriageModel: "claude-x"}, "", "", "claude-x"},
		{"none opts out", &config.Config{HeadlessTriageModel: "none"}, "", "", ""},
		{"non-claude program gets no claude model", nil, "gemini", "", ""},
		{"bad configured family falls back to built-in default, not account default", &config.Config{HeadlessTriageModel: "family:nope"}, "", "", fam["sonnet"]},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, resolveTriageModel(tc.cfg, fam, tc.program, tc.pinned))
		})
	}
}

func TestTriageInputHash_IgnoresACStatusButNotText(t *testing.T) {
	t.Parallel()
	a := triageInputHash("t", "d", []domain.AcCriterion{{Index: 0, Text: "x", Status: "pending"}})
	b := triageInputHash("t", "d", []domain.AcCriterion{{Index: 3, Text: "x", Status: "done", Note: "n"}})
	assert.Equal(t, a, b)
	assert.NotEqual(t, a, triageInputHash("t", "d", []domain.AcCriterion{{Text: "y"}}))
	assert.NotEqual(t, a, triageInputHash("t2", "d", []domain.AcCriterion{{Text: "x"}}))
}
