package completionreview

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

func TestCompletionReviewer_should_RedactSecrets_When_ItemTextContainsThem(t *testing.T) {
	t.Parallel()
	// Assembled at run time so the fixtures are not themselves secret-shaped in source.
	token := "ghp_" + strings.Repeat("A1b2", 9)
	awsKey := "AKIA" + strings.Repeat("Q7", 8)
	keyBody := strings.Repeat("MIIEowIBAAKCAQEA", 3)
	pem := "-----BEGIN RSA " + "PRIVATE KEY-----\n" + keyBody + "\n-----END RSA " + "PRIVATE KEY-----"

	var prompt string
	r := newTestReviewer(t, func(_ context.Context, _, user string) (string, error) {
		prompt = user
		return "", nil
	}, &fakeMemoryStore{})
	acs, err := domain.SerializeAcCriteria([]domain.AcCriterion{{Text: "login works with password=hunter2hunter2", Status: "done"}})
	require.NoError(t, err)
	item := richCompletionItem(t, "item-1")
	item.Title = "rotate " + token
	// The second token straddles the 2000-byte description limit.
	head := "use " + awsKey + "\n" + pem + "\n"
	item.Description = head + strings.Repeat("x", 1988-len(head)) + " " + token
	item.AcceptanceCriteria = acs
	item.Notes = "export API_TOKEN=s3cretvalue123"

	r.review(context.Background(), item)

	require.NotEmpty(t, prompt)
	for _, secret := range []string{token, token[:10], awsKey, keyBody, "hunter2hunter2", "s3cretvalue123"} {
		assert.NotContains(t, prompt, secret)
	}
	assert.Contains(t, prompt, "login works with", "only the secret is removed, not the criterion")
}
