package tagpoller

import (
	"slices"
	"testing"

	"github.com/tstapler/stapler-squad/pkg/classifier"
)

// The model is never offered a reserved tag, so it cannot choose one.
func TestCurrentVocabulary_should_OmitReservedTags(t *testing.T) {
	t.Parallel()
	engine := classifier.NewTaggingEngine()
	engine.ReplaceRules([]classifier.TaggingRule{{OutputTag: "backlog:work"}, {OutputTag: "backlog:triage"}, {OutputTag: "Frontend"}})

	vocabulary := currentVocabulary(engine)

	for _, tag := range []string{"backlog:work", "backlog:triage"} {
		if slices.Contains(vocabulary, tag) {
			t.Fatalf("vocabulary offers reserved tag %q: %v", tag, vocabulary)
		}
	}
	if !slices.Contains(vocabulary, "Frontend") {
		t.Fatalf("vocabulary lost an ordinary tag: %v", vocabulary)
	}
}
