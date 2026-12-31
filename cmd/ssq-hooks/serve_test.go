package main

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseServeFlags_should_ListenOnLoopbackOnly_When_NoHostIsGiven(t *testing.T) {
	t.Parallel()

	addr, _ := parseServeFlags([]string{"--port", "0", "--db", "x.db"})
	ln, err := net.Listen("tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	assert.True(t, ln.Addr().(*net.TCPAddr).IP.IsLoopback(), "bound %s", ln.Addr())
}

func TestParseServeFlags_should_UseTheGivenHost_When_OptedIn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"every interface": {[]string{"--host", "", "--db", "x.db"}, ":8544"},
		"one address":     {[]string{"--host", "0.0.0.0", "--port", "9", "--db", "x.db"}, "0.0.0.0:9"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			addr, db := parseServeFlags(tc.args)
			assert.Equal(t, tc.want, addr)
			assert.Equal(t, "x.db", db)
		})
	}
}
