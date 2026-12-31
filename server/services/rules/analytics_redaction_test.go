package rules

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/internal/hookipc"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/approvals"
)

// Made-up values shaped like the secrets the scanner knows.
const (
	fakeKey      = "AKIAABCDEFGHIJKLMNOP"
	fakePassword = "hunter2hunter2"
)

func storedText(e AnalyticsEntry) string { return fmt.Sprintf("%+v", e) }

func recordedEntry(t *testing.T, store *AnalyticsStore) AnalyticsEntry {
	t.Helper()
	select {
	case e := <-store.ch:
		return e
	default:
		t.Fatal("nothing was recorded")
		return AnalyticsEntry{}
	}
}

type allowPolicy struct{ classifier.Classifier }

func (allowPolicy) Classify(classifier.PermissionRequestPayload, classifier.ClassificationContext) classifier.ClassificationResult {
	return classifier.ClassificationResult{Decision: classifier.AutoAllow}
}

func (allowPolicy) BuildContext(string) classifier.ClassificationContext {
	return classifier.ClassificationContext{}
}

func TestHookClassifier_should_NotStoreASecret_When_ACommandCarriesOne(t *testing.T) {
	t.Parallel()
	store := NewAnalyticsStore(nil)
	_, err := approvals.NewHookClassifier(allowPolicy{}, store).Classify(context.Background(), hookipc.ClassificationEnvelope{
		Payload: classifier.PermissionRequestPayload{ToolName: "Bash", ToolInput: map[string]interface{}{
			"command": "aws configure set aws_access_key_id " + fakeKey,
		}},
	})
	require.NoError(t, err)

	assert.NotContains(t, storedText(recordedEntry(t, store)), fakeKey)
}

func TestRecordFromResult_should_NotStoreAnyPartOfASecret_When_ItIsInAnyField(t *testing.T) {
	t.Parallel()
	for name, command := range map[string]string{
		"flag value":           "deploy --password " + fakePassword,
		"subcommand":           "tool " + fakeKey,
		"env assignment":       "PGPASSWORD=" + fakePassword + " psql -h db",
		"cut at the preview":   "echo " + strings.Repeat("x", 185) + " " + fakeKey,
		"authorization header": "curl -H 'Authorization: Bearer " + fakePassword + "' https://api.example",
	} {
		store := NewAnalyticsStore(nil)
		store.RecordFromResult(
			classifier.PermissionRequestPayload{ToolName: "Bash", ToolInput: map[string]interface{}{"command": command}},
			classifier.ClassificationResult{Reason: "ran " + command, Alternative: command},
			"s", "", 0, "claude")

		text := storedText(recordedEntry(t, store))
		assert.NotContains(t, text, fakePassword[:7], name)
		assert.NotContains(t, text, fakeKey[:8], name)
	}
}

func TestRecordFromResult_should_KeepTheCategory_When_TheCommandIsRedacted(t *testing.T) {
	t.Parallel()
	store := NewAnalyticsStore(nil)
	store.RecordFromResult(
		classifier.PermissionRequestPayload{ToolName: "Bash", ToolInput: map[string]interface{}{"command": "PGPASSWORD=" + fakePassword + " psql -h db"}},
		classifier.ClassificationResult{}, "s", "", 0, "claude")

	e := recordedEntry(t, store)
	assert.Equal(t, "psql", e.CommandProgram)
	assert.Contains(t, e.CommandPreview, "psql -h db")
}

func TestRecordFromResult_should_NotStoreAnUnnamedSecret_When_TheCommandTakesOne(t *testing.T) {
	t.Parallel()
	const value = "Zq7made9up"
	for _, command := range []string{
		"cli --token " + value,
		"sshpass -p " + value + " ssh host",
		"mysql -p" + value,
		"curl -u alice:" + value + " https://api.example",
		"op --session " + value + " item list",
		"vault login " + value,
		"echo " + value + " | docker login --password-stdin",
		"gh auth login --with-token <<< " + value,
		"aws configure set aws_secret_access_key " + value,
	} {
		store := NewAnalyticsStore(nil)
		store.RecordFromResult(
			classifier.PermissionRequestPayload{ToolName: "Bash", ToolInput: map[string]interface{}{"command": command}},
			classifier.ClassificationResult{}, "s", "", 0, "claude")

		assert.NotContains(t, storedText(recordedEntry(t, store)), value, command)
	}
}
