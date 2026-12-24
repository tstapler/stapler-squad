package claudeproc

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type envTree struct {
	fakeTree
	env map[int32][]string
}

func (e envTree) Environ(pid int32) ([]string, error) { return e.env[pid], nil }

func TestMatchSession(t *testing.T) {
	t.Parallel()
	mine := []string{"STAPLER_SESSION_UUID=u1"}
	// 200 is the session's claude, 300 a claude it started, 900 another process.
	tree := envTree{
		fakeTree: fakeTree{parents: map[int32]int32{200: 1, 300: 200, 900: 1}, tokens: map[int32]string{200: "5", 300: "7", 900: "8"}},
		env:      map[int32][]string{200: mine, 300: mine, 900: mine},
	}
	rec := func(pid int32, start, id, entry string) LiveSession {
		return LiveSession{PID: pid, ProcStart: start, SessionID: id, Entrypoint: entry}
	}
	for name, tc := range map[string]struct {
		records []LiveSession
		uuid    string
		want    string
	}{
		"nested claude ignored":        {[]LiveSession{rec(300, "7", liveB, "cli"), rec(200, "5", liveA, "cli")}, "u1", liveA},
		"child of a headless main run": {[]LiveSession{rec(300, "7", liveB, "cli"), rec(200, "5", liveA, "sdk-cli")}, "u1", ""},
		"two unrelated is a guess":     {[]LiveSession{rec(200, "5", liveA, "cli"), rec(900, "8", liveB, "cli")}, "u1", ""},
		"reused pid":                   {[]LiveSession{rec(200, "4", liveA, "cli")}, "u1", ""},
		"other session":                {[]LiveSession{rec(200, "5", liveA, "cli")}, "u2", ""},
		"no session uuid":              {[]LiveSession{rec(200, "5", liveA, "cli")}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := NewHistoryFileDetector(tree).MatchSession(tc.records, tc.uuid)
			assert.Equal(t, tc.want != "", ok)
			assert.Equal(t, tc.want, got.SessionID)
		})
	}
}
