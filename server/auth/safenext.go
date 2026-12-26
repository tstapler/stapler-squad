package auth

import (
	"net/url"
	"path"
	"strings"
)

// maxNextPathLen bounds the redirect target a client can make us echo back.
const maxNextPathLen = 2048

// safeNextPath returns next only if it is a same-origin absolute path that
// cannot loop through the login page or smuggle a second origin; anything else
// becomes "/". See ADR-006 decision 4.
func safeNextPath(next string) string {
	const root = "/"
	if next == "" || len(next) > maxNextPathLen || next[0] != '/' {
		return root
	}
	lower := strings.ToLower(next)
	for _, enc := range []string{"%2f%2f", "%5c", "%0d", "%0a"} {
		if strings.Contains(lower, enc) {
			return root
		}
	}
	// Check the raw value and up to two rounds of percent-decoding, so a
	// double-encoded "/login" or "//" cannot slip past a single decode.
	candidate := next
	for round := 0; ; round++ {
		if unsafeNextForm(candidate) {
			return root
		}
		if round == 2 {
			break
		}
		// Decode only the path: a stray "%" in the query must not end the loop
		// early, while a malformed escape in the path itself is rejected.
		head, tail := candidate, ""
		if i := strings.IndexAny(candidate, "?#"); i >= 0 {
			head, tail = candidate[:i], candidate[i:]
		}
		decoded, err := url.PathUnescape(head)
		if err != nil {
			return root
		}
		if decoded == head {
			break
		}
		candidate = decoded + tail
	}
	if u, err := url.Parse(next); err != nil || u.Host != "" || u.Scheme != "" {
		return root
	}
	return next
}

// unsafeNextForm reports whether one decoding round of a next value is a
// scheme-relative URL, contains a backslash or control character, or points at
// the login page or /auth/* (which would loop or re-trigger the exchange).
func unsafeNextForm(s string) bool {
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") {
		return true
	}
	for _, c := range s {
		if c == '\\' || c < 0x20 || c == 0x7f {
			return true
		}
	}
	return isLoopPath(cleanedPathOf(s))
}

// cleanedPathOf drops the query and fragment (both end the path) and resolves
// dot-segments, so "/x/../login" and "/login#f" compare as "/login".
func cleanedPathOf(s string) string {
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	return path.Clean(s)
}

func isLoopPath(p string) bool {
	return p == "/login" || strings.HasPrefix(p, "/login/") || p == "/auth" || strings.HasPrefix(p, "/auth/")
}
