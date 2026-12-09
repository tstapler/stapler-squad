package github

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// tokenPattern matches credentials that can appear in an upstream error body.
var tokenPattern = regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=-]+|token\s+gh[pousr]_[A-Za-z0-9]+|gh[pousr]_[A-Za-z0-9_]+|github_pat_[A-Za-z0-9_]+|basic\s+[A-Za-z0-9+/=]{8,}|x-access-token:[^@\s]+@`)

// redactedSnippet returns body with credentials masked and whitespace
// collapsed, capped to maxBytes without splitting a UTF-8 rune. Redaction runs
// before truncation so a token cut by the cap cannot survive as a prefix.
func redactedSnippet(body []byte, maxBytes int) string {
	s := strings.Join(strings.Fields(string(body)), " ")
	s = tokenPattern.ReplaceAllString(s, "[REDACTED]")
	if len(s) <= maxBytes {
		return s
	}
	s = s[:maxBytes]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
