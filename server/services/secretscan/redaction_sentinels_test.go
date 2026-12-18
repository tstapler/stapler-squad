package secretscan

import (
	"strings"
	"testing"
)

// The sentinels are persisted (analytics) and shown to models (prompts), so
// their literal values are part of the contract.
func TestRedactionSentinels_LiteralValues(t *testing.T) {
	t.Parallel()
	if RedactedSecret != "[REDACTED: secret detected]" {
		t.Errorf("RedactedSecret = %q", RedactedSecret)
	}
	if RedactedPrompt != "[REDACTED]" {
		t.Errorf("RedactedPrompt = %q", RedactedPrompt)
	}
}

func TestRedactForModel_should_RedactBearerAndBasicCredentials(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"Authorization: Bearer abcDEF0123456789abcdef012",
		"curl -H 'Authorization: Bearer eyJhbGciOi.payload.sig' https://x",
		"Authorization: Basic dXNlcjpwYXNzd29yZA==",
		`{"authorization":"Token abc123def456"}`,
		"bearer   abcdefgh12345678",
	} {
		got := RedactForModel(in)
		for _, secret := range []string{"abcDEF0123456789abcdef012", "eyJhbGciOi", "dXNlcjpwYXNzd29yZA", "abc123def456", "abcdefgh12345678"} {
			if strings.Contains(got, secret) {
				t.Errorf("RedactForModel(%q) = %q still holds %q", in, got, secret)
			}
		}
	}
	for _, prose := range []string{"the Bearer is short", "basic configuration and Basic authentication"} {
		if got := RedactForModel(prose); got != prose {
			t.Errorf("prose over-redacted: %q", got)
		}
	}
}
