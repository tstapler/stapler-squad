package auth

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// web-app/src/lib/auth/__tests__/safeNextPath.test.ts is a hand-mirror of this table; keep both in step.
func TestSafeNextPath_ShouldReturnRoot_When_VectorIsLoopInjectionOrOverlong(t *testing.T) {
	t.Parallel()
	vectors := []string{
		"",
		"evil",
		"/auth/local-login?code=c9",
		"/login",
		"/login/x",
		"/login?x=1",
		"%2Flogin",
		"/auth/status",
		"/auth",
		"//evil.example.test",
		`/\evil.example.test`,
		`/a\b`,
		"/a%5Cb",
		"/%2f%2fevil.example.test",
		"/a\r\nSet-Cookie: x=1",
		"/a\tb",
		"/a\x00b",
		"/" + strings.Repeat("a", 3000),
		"https://evil.example.test",
		"javascript:alert(1)",
		"/%252fLogin",
		"/%2561uth/status",
		"/x/../login",
		"/./login",
		"/%2e/login",
		"/x/%2e%2e/login",
		"/login#frag",
		"/auth#frag",
		"/login%23x",
		"/a/../auth/status",
		"/%6cogin?%",
		"/%6cogin?q=%zz",
		"/%2fauth?%2",
		"/%zz",
		"/a#%",
		"/a?%zz#%",
	}
	for _, v := range vectors {
		assert.Equal(t, "/", safeNextPath(v), "vector %q", v)
	}
}

func TestSafeNextPath_ShouldPreservePath_When_SessionsAbcWithQuery(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"/sessions/abc?tab=diff", "/backlog?item=1", "/", "/Login", "/authx", "/search?q=100%", "/%ff"} {
		assert.Equal(t, ok, safeNextPath(ok), ok)
	}
}
