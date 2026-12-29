package tymux

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLostSessions(t *testing.T) {
	t.Parallel()
	a, b := SessionRef{ID: "1", Name: "a"}, SessionRef{ID: "2", Name: "b"}
	before := SessionSnapshot{DaemonPID: 10, Sessions: []SessionRef{a, b}}

	for name, tc := range map[string]struct {
		after SessionSnapshot
		want  []SessionRef
	}{
		"all survive":          {SessionSnapshot{DaemonPID: 10, Sessions: []SessionRef{a, b}}, nil},
		"one gone":             {SessionSnapshot{DaemonPID: 10, Sessions: []SessionRef{a}}, []SessionRef{b}},
		"daemon gone":          {SessionSnapshot{}, []SessionRef{a, b}},
		"daemon replaced":      {SessionSnapshot{DaemonPID: 11, Sessions: []SessionRef{a, b}}, []SessionRef{a, b}},
		"new pid unrecorded":   {SessionSnapshot{Sessions: []SessionRef{a, b}}, nil},
		"new session appeared": {SessionSnapshot{DaemonPID: 10, Sessions: []SessionRef{a, b, {ID: "3"}}}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, LostSessions(before, tc.after))
		})
	}
}

func TestResolveDaemonAddr_AcceptsTheBareFormPanesInherit(t *testing.T) {
	t.Setenv("TYMUXD_ADDR", "127.0.0.1:7999")
	assert.Equal(t, "http://127.0.0.1:7999", resolveDaemonAddr())
}
