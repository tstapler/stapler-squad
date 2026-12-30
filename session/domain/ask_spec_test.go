package domain

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const askItem = "item-1"

func intPtr(i int) *int { return &i }

func askFixture() AskSpec {
	return AskSpec{
		ItemID: askItem, Title: "Three things",
		Context: AskContext{Markdown: "ctx", Links: []string{"https://example.com/x"}},
		Questions: []AskQuestion{
			{ID: "pick", Kind: AskKindSingle, Prompt: "Which?", Options: []string{"a", "b"}, Recommended: []string{"a"}},
			{ID: "many", Kind: AskKindMulti, Prompt: "Which ones?", Options: []string{"a", "b"}, Recommended: []string{"a", "b"}},
			{ID: "say", Kind: AskKindText, Prompt: "Why?"},
			{ID: "waive", Kind: AskKindWaiveCriterion, Prompt: "Waive?", Criterion: intPtr(2), Recommended: []string{ChoiceKeep}},
			{ID: "plan", Kind: AskKindPlanReview, Prompt: "Approve?"},
			{ID: "disp", Kind: AskKindItemDisposition, Prompt: "Close?"},
		},
	}
}

func askTargets() map[string]AskTarget {
	return map[string]AskTarget{
		"waive": {ItemID: askItem, Criterion: intPtr(2), Hash: CriterionTextHash("x")},
		"plan":  {ItemID: askItem, Hash: "h"},
		"disp":  {ItemID: askItem, Hash: ItemStatusHash("review")},
	}
}

func TestNewAskSpec_should_RejectTheAsk_When_ItBreaksARule(t *testing.T) {
	t.Parallel()
	cases := map[string]func(*AskSpec){
		"empty title":            func(s *AskSpec) { s.Title = "  " },
		"owner-action title":     func(s *AskSpec) { s.Title = "[waive criterion 1] ok" },
		"no questions":           func(s *AskSpec) { s.Questions = nil },
		"nine questions":         func(s *AskSpec) { s.Questions = append(s.Questions, s.Questions[:3]...) },
		"duplicate id":           func(s *AskSpec) { s.Questions[1].ID = "pick" },
		"bad id":                 func(s *AskSpec) { s.Questions[0].ID = "a b" },
		"unknown kind":           func(s *AskSpec) { s.Questions[0].Kind = "poll" },
		"empty prompt":           func(s *AskSpec) { s.Questions[0].Prompt = "" },
		"long why":               func(s *AskSpec) { s.Questions[0].Why = strings.Repeat("a", maxAskWhy+1) },
		"one option":             func(s *AskSpec) { s.Questions[0].Options = []string{"a"}; s.Questions[0].Recommended = nil },
		"reserved option":        func(s *AskSpec) { s.Questions[0].Options = []string{"a", ChoiceNotNow} },
		"repeated option":        func(s *AskSpec) { s.Questions[0].Options = []string{"a", "a"} },
		"options on effect kind": func(s *AskSpec) { s.Questions[3].Options = []string{"a", "b"} },
		"unknown recommended":    func(s *AskSpec) { s.Questions[0].Recommended = []string{"z"} },
		"two on single":          func(s *AskSpec) { s.Questions[0].Recommended = []string{"a", "b"} },
		"recommended text":       func(s *AskSpec) { s.Questions[2].Recommended = []string{"a"} },
		"waive w/o criterion":    func(s *AskSpec) { s.Questions[3].Criterion = nil },
		"criterion elsewhere":    func(s *AskSpec) { s.Questions[0].Criterion = intPtr(1) },
		"effect without item":    func(s *AskSpec) { s.ItemID = "" },
		"agent target":           func(s *AskSpec) { s.Questions[4].Target = &AskTarget{} },
		"repeated waive":         func(s *AskSpec) { s.Questions[0] = s.Questions[3]; s.Questions[0].ID = "again" },
		"repeated plan":          func(s *AskSpec) { s.Questions[0] = s.Questions[4]; s.Questions[0].ID = "again" },
		"javascript link":        func(s *AskSpec) { s.Context.Links = []string{"javascript:alert(1)"} },
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := askFixture()
			breakIt(&s)
			_, err := NewAskSpec(s)
			assert.ErrorIs(t, err, ErrInvalidAsk)
		})
	}
	_, err := NewAskSpec(askFixture())
	require.NoError(t, err)
}

func TestDecodeAskSpec_should_Reject_When_FieldIsUnknownOrDataTrails(t *testing.T) {
	t.Parallel()
	ok := `{"title":"t","questions":[{"id":"q","kind":"text","prompt":"p"}]}`
	_, err := DecodeAskSpec([]byte(ok))
	require.NoError(t, err)
	for _, raw := range []string{
		strings.Replace(ok, `"prompt":"p"`, `"prompt":"p","effect":"close"`, 1),
		strings.Replace(ok, `"title":"t"`, `"title":"t","button":"Go"`, 1),
		ok + ok,
	} {
		_, err := DecodeAskSpec([]byte(raw))
		assert.ErrorIs(t, err, ErrInvalidAsk, raw)
	}
}

func TestAskSpecWithTargets_should_RequireMatchingTargets_When_KindHasServerChoices(t *testing.T) {
	t.Parallel()
	spec, err := NewAskSpec(askFixture())
	require.NoError(t, err)
	resolved, err := spec.WithTargets(askTargets())
	require.NoError(t, err)
	assert.Nil(t, spec.Questions[3].Target, "the input spec is not mutated")
	assert.False(t, resolved.Questions[3].Target.Stale(CriterionTextHash(" X ")))
	assert.True(t, resolved.Questions[3].Target.Stale(CriterionTextHash("y")))

	for name, breakIt := range map[string]func(map[string]AskTarget){
		"missing":         func(m map[string]AskTarget) { delete(m, "plan") },
		"no hash":         func(m map[string]AskTarget) { m["plan"] = AskTarget{ItemID: askItem} },
		"other item":      func(m map[string]AskTarget) { m["plan"] = AskTarget{ItemID: "x", Hash: "h"} },
		"wrong criterion": func(m map[string]AskTarget) { m["waive"] = AskTarget{ItemID: askItem, Criterion: intPtr(1), Hash: "h"} },
		"on free kind":    func(m map[string]AskTarget) { m["pick"] = AskTarget{ItemID: askItem, Hash: "h"} },
		"no question":     func(m map[string]AskTarget) { m["ghost"] = AskTarget{ItemID: askItem, Hash: "h"} },
	} {
		targets := askTargets()
		breakIt(targets)
		_, err := spec.WithTargets(targets)
		assert.ErrorIs(t, err, ErrInvalidAsk, name)
	}
}

func TestAskSpecEncode_should_RoundTripAndHashStably_When_OnlyContextChanges(t *testing.T) {
	t.Parallel()
	spec, err := NewAskSpec(askFixture())
	require.NoError(t, err)
	spec, err = spec.WithTargets(askTargets())
	require.NoError(t, err)
	specJSON, contextJSON, err := spec.Encode()
	require.NoError(t, err)
	assert.NotContains(t, specJSON, "ctx")
	got, err := ParseStoredAskSpec(specJSON, contextJSON)
	require.NoError(t, err)
	assert.Equal(t, spec, got)

	h1, err := spec.Hash()
	require.NoError(t, err)
	changed := spec
	changed.Context.Diff = "other"
	h2, err := changed.Hash()
	require.NoError(t, err)
	assert.Equal(t, h1, h2)
	changed.Title = "Other"
	h3, err := changed.Hash()
	require.NoError(t, err)
	assert.NotEqual(t, h1, h3)
}

func TestAskQuestionHash_should_ChangeOnlyWithItsInputs_When_Compared(t *testing.T) {
	t.Parallel()
	q := AskQuestion{ID: "a", Kind: AskKindPlanReview, Prompt: "Approve  the plan?", Target: &AskTarget{ItemID: askItem, Hash: "1"}}
	same := q
	same.ID, same.Why, same.Prompt = "b", "because", "approve the plan?"
	assert.Equal(t, q.Hash(), same.Hash())
	ab := AskQuestion{Kind: AskKindSingle, Prompt: "p", Options: []string{"a", "b"}}
	ba := AskQuestion{Kind: AskKindSingle, Prompt: "p", Options: []string{"b", "a"}}
	assert.Equal(t, ab.Hash(), ba.Hash())
	assert.Equal(t, []string{"b", "a"}, ba.Options, "hashing does not reorder the question")
	moved := q
	moved.Target = &AskTarget{ItemID: askItem, Hash: "2"}
	assert.NotEqual(t, q.Hash(), moved.Hash())
}

func TestAskChoices_should_BeServerWritten_When_KindHasEffects(t *testing.T) {
	t.Parallel()
	want := map[AskKind][]string{
		AskKindWaiveCriterion:  {ChoiceWaive, ChoiceKeep, ChoiceNotNow},
		AskKindPlanReview:      {ChoiceApprove, ChoiceRevise, ChoiceNotNow},
		AskKindItemDisposition: {ChoiceClose, ChoiceRetry, ChoiceNotNow},
	}
	for kind, values := range want {
		var got []string
		for _, c := range (AskQuestion{Kind: kind, Criterion: intPtr(3)}).Choices() {
			got = append(got, c.Value)
			assert.NotEmpty(t, c.Label)
			assert.NotEmpty(t, c.Effect)
		}
		assert.Equal(t, values, got, kind)
		for _, v := range values {
			assert.Equal(t, v != ChoiceNotNow, ChoiceHasEffect(kind, v), v)
			assert.Equal(t, v != ChoiceWaive && v != ChoiceApprove && v != ChoiceClose, ChoicePreselectable(kind, v), v)
		}
	}
	waive := (AskQuestion{Kind: AskKindWaiveCriterion, Criterion: intPtr(0)}).Choices()
	assert.Equal(t, "Criterion 1 is waived and no longer blocks completion.", waive[0].Effect)
	assert.Contains(t, waive[1].Effect, "Criterion 1 stays required")

	free := AskQuestion{Kind: AskKindSingle, Options: []string{"close", "b"}}
	assert.Len(t, free.Choices(), 3)
	assert.False(t, ChoiceHasEffect(free.Kind, "close"))
	assert.True(t, ChoicePreselectable(free.Kind, "close"))
}

func validAskAnswers() []AskAnswer {
	return []AskAnswer{
		{QuestionID: "pick", Choices: []string{"b"}},
		{QuestionID: "many", Choices: []string{"a", "b"}},
		{QuestionID: "say", Text: "because"},
		{QuestionID: "waive", Choices: []string{ChoiceWaive}},
		{QuestionID: "plan", Choices: []string{ChoiceRevise}, Comment: "add tests"},
		{QuestionID: "disp", Choices: []string{ChoiceNotNow}},
	}
}

func TestValidateAnswers_should_RequireOneValidAnswerPerQuestion_When_Submitted(t *testing.T) {
	t.Parallel()
	spec, err := NewAskSpec(askFixture())
	require.NoError(t, err)
	answers := validAskAnswers()
	answers[0], answers[5] = answers[5], answers[0]
	got, err := spec.ValidateAnswers(answers)
	require.NoError(t, err)
	assert.Equal(t, validAskAnswers(), got)

	for name, breakIt := range map[string]func([]AskAnswer) []AskAnswer{
		"missing":           func(a []AskAnswer) []AskAnswer { return a[1:] },
		"twice":             func(a []AskAnswer) []AskAnswer { return append(a, a[0]) },
		"unknown question":  func(a []AskAnswer) []AskAnswer { return append(a, AskAnswer{QuestionID: "z"}) },
		"unknown choice":    func(a []AskAnswer) []AskAnswer { a[3].Choices = []string{ChoiceApprove}; return a },
		"two on single":     func(a []AskAnswer) []AskAnswer { a[0].Choices = []string{"a", "b"}; return a },
		"not_now plus more": func(a []AskAnswer) []AskAnswer { a[1].Choices = []string{"a", ChoiceNotNow}; return a },
		"text on effect":    func(a []AskAnswer) []AskAnswer { a[3].Text = "waive it"; return a },
		"empty text":        func(a []AskAnswer) []AskAnswer { a[2].Text = " "; return a },
		"revise w/o reason": func(a []AskAnswer) []AskAnswer { a[4].Comment = ""; return a },
		"repeated choice":   func(a []AskAnswer) []AskAnswer { a[1].Choices = []string{"a", "a"}; return a },
		"text plus not_now": func(a []AskAnswer) []AskAnswer { a[2].Choices = []string{ChoiceNotNow}; return a },
		"long comment":      func(a []AskAnswer) []AskAnswer { a[0].Comment = strings.Repeat("a", maxAskComment+1); return a },
	} {
		_, err := spec.ValidateAnswers(breakIt(validAskAnswers()))
		assert.ErrorIs(t, err, ErrInvalidAsk, name)
	}

	skipped := validAskAnswers()
	skipped[2] = AskAnswer{QuestionID: "say", Choices: []string{ChoiceNotNow}}
	_, err = spec.ValidateAnswers(skipped)
	require.NoError(t, err)
}

func TestAskHash_should_SeparateParts_When_ConcatenationWouldCollide(t *testing.T) {
	t.Parallel()
	assert.NotEqual(t, AskHash("t", "ab", "c"), AskHash("t", "a", "bc"))
	assert.NotEqual(t, AskHash("t", "a"), AskHash("u", "a"))
}

func TestPlanContentHash_should_CoverPlanAndValidationOnly_When_Hashing(t *testing.T) {
	t.Parallel()
	hash := func(fsys fstest.MapFS) string {
		h, err := PlanContentHash(fsys)
		require.NoError(t, err)
		return h
	}
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	base := hash(fstest.MapFS{"plan.md": file("p")})
	assert.Equal(t, base, hash(fstest.MapFS{"plan.md": file("p"), "research/stack.md": file("x")}))
	assert.NotEqual(t, base, hash(fstest.MapFS{"plan.md": file("p2")}))
	assert.NotEqual(t, base, hash(fstest.MapFS{"plan.md": file("p"), "validation.md": file("v")}))

	for name, fsys := range map[string]fstest.MapFS{
		"no plan":           {"validation.md": file("v")},
		"symlink":           {"plan.md": {Data: []byte("/etc/passwd"), Mode: fs.ModeSymlink}},
		"linked validation": {"plan.md": file("p"), "validation.md": {Data: []byte("/x"), Mode: fs.ModeSymlink}},
		"too large":         {"plan.md": file(strings.Repeat("a", maxPlanHashFileBytes+1))},
	} {
		_, err := PlanContentHash(fsys)
		assert.ErrorIs(t, err, ErrPlanNotHashable, name)
	}
}
