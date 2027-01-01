package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// AskSpecVersion is the ask_version of rows written by this schema; 0 is a legacy row.
const AskSpecVersion = 1

// Limits of one ask.
const (
	MaxAskQuestions = 8
	maxAskOptions   = 8
	maxAskLinks     = 10
	maxAskTitle     = 200
	maxAskOption    = 200
	maxAskPrompt    = 1000
	maxAskWhy       = 1000
	maxAskEvidence  = 2000
	maxAskMarkdown  = 20000
	maxAskDiff      = 100000
	maxAskLinkBytes = 2000
)

// ErrInvalidAsk wraps every validation failure of an ask or its answers.
var ErrInvalidAsk = errors.New("invalid ask")

// ErrAskAlreadyAnswered refuses a question the owner already answered on the item.
var ErrAskAlreadyAnswered = errors.New("already answered on this item")

// AskRepeatedError is ErrAskAlreadyAnswered naming the refused question ids.
type AskRepeatedError struct{ IDs []string }

func (e *AskRepeatedError) Error() string {
	return ErrAskAlreadyAnswered.Error() + ": " + strings.Join(e.IDs, ", ")
}

// Unwrap keeps errors.Is(err, ErrAskAlreadyAnswered) true.
func (e *AskRepeatedError) Unwrap() error { return ErrAskAlreadyAnswered }

var askQuestionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// AskContext is what the owner reads next to the questions. The caller redacts it.
type AskContext struct {
	Markdown string   `json:"markdown,omitempty"`
	Diff     string   `json:"diff,omitempty"`
	Links    []string `json:"links,omitempty"`
}

// AskTarget is what an effect applies to, resolved by the server at ask time.
// Hash is re-checked at apply time: a mismatch means the question is stale.
type AskTarget struct {
	ItemID    string `json:"item_id"`
	Criterion *int   `json:"criterion,omitempty"`
	Hash      string `json:"hash"`
}

// Stale reports whether the thing asked about changed since the question.
func (t AskTarget) Stale(currentHash string) bool { return t.Hash != currentHash }

// AskQuestion is one question of a batch. Target is set only by the server.
type AskQuestion struct {
	ID          string     `json:"id"`
	Kind        AskKind    `json:"kind"`
	Prompt      string     `json:"prompt"`
	Why         string     `json:"why,omitempty"`
	Options     []string   `json:"options,omitempty"`
	Recommended []string   `json:"recommended,omitempty"`
	Criterion   *int       `json:"criterion,omitempty"`
	Evidence    string     `json:"evidence,omitempty"`
	Target      *AskTarget `json:"target,omitempty"`
}

// AskSpec is one batch of questions. Build it with NewAskSpec or ParseStoredAskSpec.
type AskSpec struct {
	ItemID    string        `json:"item_id,omitempty"`
	Title     string        `json:"title"`
	Context   AskContext    `json:"context,omitzero"`
	Questions []AskQuestion `json:"questions"`
}

func askErrorf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalidAsk}, args...)...)
}

// NewAskSpec validates an ask as an agent sent it. Targets are rejected: the
// server adds them with WithTargets.
func NewAskSpec(in AskSpec) (AskSpec, error) {
	out := in
	out.ItemID = canonicalItemID(in.ItemID)
	out.Title = strings.TrimSpace(in.Title)
	out.Context.Links = slices.Clone(in.Context.Links)
	out.Questions = slices.Clone(in.Questions)
	for i := range out.Questions {
		q := &out.Questions[i]
		if q.Target != nil {
			return AskSpec{}, askErrorf("question %q: target is set by the server", q.ID)
		}
		q.Prompt = strings.TrimSpace(q.Prompt)
		q.Options, q.Recommended = slices.Clone(q.Options), slices.Clone(q.Recommended)
	}
	if err := out.validate(); err != nil {
		return AskSpec{}, err
	}
	return out, nil
}

// canonicalItemID gives one spelling to a UUID, because the item id is hashed.
// Anything else is returned unchanged for the store to reject.
func canonicalItemID(s string) string {
	if id, err := uuid.Parse(s); err == nil {
		return id.String()
	}
	return s
}

// DecodeAskSpec strictly decodes and validates an agent's JSON; unknown fields are rejected.
func DecodeAskSpec(raw []byte) (AskSpec, error) {
	var in AskSpec
	if err := strictDecode(raw, &in); err != nil {
		return AskSpec{}, err
	}
	return NewAskSpec(in)
}

func strictDecode(raw []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return askErrorf("%v", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return askErrorf("trailing data after the ask")
	}
	return nil
}

// WithTargets attaches the server-resolved target of every server-choice
// question, keyed by question id.
func (s AskSpec) WithTargets(targets map[string]AskTarget) (AskSpec, error) {
	out := s
	out.Questions = slices.Clone(s.Questions)
	used := 0
	for i := range out.Questions {
		q := &out.Questions[i]
		t, ok := targets[q.ID]
		if ok {
			used++
			t.ItemID = canonicalItemID(t.ItemID)
			q.Target = &t
		}
		if err := s.checkTarget(*q); err != nil {
			return AskSpec{}, err
		}
	}
	if used != len(targets) {
		return AskSpec{}, askErrorf("a target names no question")
	}
	return out, nil
}

func (s AskSpec) checkTarget(q AskQuestion) error {
	if !q.Kind.HasServerChoices() {
		if q.Target != nil {
			return askErrorf("question %q: kind %s takes no target", q.ID, q.Kind)
		}
		return nil
	}
	t := q.Target
	if t == nil || t.Hash == "" || t.ItemID != s.ItemID {
		return askErrorf("question %q: needs a target on item %q with a hash", q.ID, s.ItemID)
	}
	if q.Kind == AskKindWaiveCriterion && (t.Criterion == nil || *t.Criterion != *q.Criterion) {
		return askErrorf("question %q: target criterion does not match", q.ID)
	}
	return nil
}

func (s AskSpec) validate() error {
	if s.Title == "" || len(s.Title) > maxAskTitle {
		return askErrorf("title must be 1-%d bytes", maxAskTitle)
	}
	// Old readers see the title as question_text, where these markers carry authority.
	if ImpersonatesOwnerAction(s.Title) {
		return askErrorf("title must not start with an owner-action or waiver marker")
	}
	if len(s.Questions) == 0 || len(s.Questions) > MaxAskQuestions {
		return askErrorf("an ask has 1-%d questions", MaxAskQuestions)
	}
	if err := s.Context.validate(); err != nil {
		return err
	}
	seen := make(map[string]bool, len(s.Questions))
	targets := make(map[string]bool, len(s.Questions))
	for _, q := range s.Questions {
		if seen[q.ID] {
			return askErrorf("duplicate question id %q", q.ID)
		}
		seen[q.ID] = true
		if err := q.validate(s.ItemID); err != nil {
			return err
		}
		if !q.Kind.HasServerChoices() {
			continue
		}
		// Two questions on one target could be answered in opposite ways.
		key := string(q.Kind)
		if q.Criterion != nil {
			key += "/" + strconv.Itoa(*q.Criterion)
		}
		if targets[key] {
			return askErrorf("question %q: repeats the target of another %s question", q.ID, q.Kind)
		}
		targets[key] = true
	}
	return nil
}

func (c AskContext) validate() error {
	if len(c.Markdown) > maxAskMarkdown || len(c.Diff) > maxAskDiff || len(c.Links) > maxAskLinks {
		return askErrorf("context is too large")
	}
	for _, l := range c.Links {
		u, err := url.Parse(l)
		if err != nil || len(l) > maxAskLinkBytes || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return askErrorf("link %q must be an http or https URL", l)
		}
	}
	return nil
}

func (q AskQuestion) validate(itemID string) error {
	switch {
	case !askQuestionID.MatchString(q.ID):
		return askErrorf("question id %q must match %s", q.ID, askQuestionID)
	case !q.Kind.IsValid():
		return askErrorf("question %q: unknown kind %q", q.ID, q.Kind)
	case q.Prompt == "" || len(q.Prompt) > maxAskPrompt:
		return askErrorf("question %q: prompt must be 1-%d bytes", q.ID, maxAskPrompt)
	case len(q.Why) > maxAskWhy || len(q.Evidence) > maxAskEvidence:
		return askErrorf("question %q: why or evidence is too long", q.ID)
	case q.Kind.HasServerChoices() && itemID == "":
		return askErrorf("question %q: kind %s needs item_id", q.ID, q.Kind)
	case (q.Kind == AskKindWaiveCriterion) != (q.Criterion != nil):
		return askErrorf("question %q: criterion is required for waive_criterion and only for it", q.ID)
	case q.Criterion != nil && *q.Criterion < 0:
		return askErrorf("question %q: criterion must not be negative", q.ID)
	}
	if err := q.validateOptions(); err != nil {
		return err
	}
	return q.validateRecommended()
}

func (q AskQuestion) validateOptions() error {
	if q.Kind != AskKindSingle && q.Kind != AskKindMulti {
		if len(q.Options) > 0 {
			return askErrorf("question %q: kind %s takes no options", q.ID, q.Kind)
		}
		return nil
	}
	if len(q.Options) < 2 || len(q.Options) > maxAskOptions {
		return askErrorf("question %q: needs 2-%d options", q.ID, maxAskOptions)
	}
	seen := map[string]bool{ChoiceNotNow: true}
	for _, o := range q.Options {
		if strings.TrimSpace(o) == "" || len(o) > maxAskOption || seen[o] {
			return askErrorf("question %q: option %q is empty, too long, repeated or reserved", q.ID, o)
		}
		seen[o] = true
	}
	return nil
}

func (q AskQuestion) validateRecommended() error {
	if len(q.Recommended) > 1 && q.Kind != AskKindMulti {
		return askErrorf("question %q: only multi may recommend several choices", q.ID)
	}
	for i, r := range q.Recommended {
		if q.Kind == AskKindText || r == ChoiceNotNow || !q.offers(r) || slices.Contains(q.Recommended[:i], r) {
			return askErrorf("question %q: recommended %q is not one of its choices", q.ID, r)
		}
	}
	return nil
}

// Encode returns the ask_spec_json and context_json column values.
func (s AskSpec) Encode() (specJSON, contextJSON string, err error) {
	ctxOnly := s.Context
	s.Context = AskContext{}
	spec, err := json.Marshal(s)
	if err != nil {
		return "", "", fmt.Errorf("encode ask spec: %w", err)
	}
	c, err := json.Marshal(ctxOnly)
	if err != nil {
		return "", "", fmt.Errorf("encode ask context: %w", err)
	}
	return string(spec), string(c), nil
}

// ParseStoredAskSpec reads the two columns back; contextJSON may be empty.
// Stored rows are not re-validated, so a later limit change cannot hide them.
func ParseStoredAskSpec(specJSON, contextJSON string) (AskSpec, error) {
	var s AskSpec
	if err := json.Unmarshal([]byte(specJSON), &s); err != nil {
		return AskSpec{}, fmt.Errorf("parse stored ask spec: %w", err)
	}
	if contextJSON != "" {
		if err := json.Unmarshal([]byte(contextJSON), &s.Context); err != nil {
			return AskSpec{}, fmt.Errorf("parse stored ask context: %w", err)
		}
	}
	return s, nil
}

// Hash is the ask_spec_hash column. Context is left out: a changed diff does not
// make the same questions new.
func (s AskSpec) Hash() (string, error) {
	s.Context = AskContext{}
	b, err := json.Marshal(s)
	if err != nil {
		return "", fmt.Errorf("hash ask spec: %w", err)
	}
	return AskHash("spec", string(b)), nil
}

// Hash identifies a question and its inputs, to refuse one already answered on
// the item. The agent's id, wording of why, evidence and recommendation are not inputs.
func (q AskQuestion) Hash() string {
	parts := []string{string(q.Kind), CriterionTextKey(q.Prompt)}
	parts = append(parts, slices.Sorted(slices.Values(q.Options))...)
	if q.Target != nil {
		parts = append(parts, "target", q.Target.ItemID, q.Target.Hash)
	}
	return AskHash("question", parts...)
}
