package middleware

import (
	"net/http"
	"net/url"
	"path"
	"strings"
)

// maxNextPathLen bounds the redirect target a client can make us echo back.
const maxNextPathLen = 2048

// safeNextPath is a copy of server/auth's safeNextPath: layering forbids middleware importing
// server/auth (tools/bzl/scoping/boundaries.txt: server/middleware !server/auth). A drift test in
// package server runs one vector table through both. It returns next only if it is a same-origin absolute path that
// cannot loop through the login page or smuggle a second origin; anything else becomes "/".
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
	candidate := next
	for round := 0; ; round++ {
		if unsafeNextForm(candidate) {
			return root
		}
		if round == 2 {
			break
		}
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

func unsafeNextForm(s string) bool {
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") {
		return true
	}
	for _, c := range s {
		if c == '\\' || c < 0x20 || c == 0x7f {
			return true
		}
	}
	p := s
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	p = path.Clean(p)
	return p == "/login" || strings.HasPrefix(p, "/login/") || p == "/auth" || strings.HasPrefix(p, "/auth/")
}

// loginRedirectLocation is where an unauthenticated navigation goes: the login page, carrying the
// requested path and query as an encoded next when it is safe to return to.
func loginRedirectLocation(r *http.Request) string {
	next := safeNextPath(r.URL.RequestURI())
	if next == "/" {
		return "/login"
	}
	return "/login?next=" + url.QueryEscape(next)
}
