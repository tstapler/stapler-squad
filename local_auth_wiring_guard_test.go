package main

import (
	_ "embed"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/testutil/srctext"
)

//go:embed local_auth.go
var localAuthSource string

// Without this call, signing out does not end that sign-in's pushes.
func TestLocalAuth_should_BindPushSubscriptionsToSessions(t *testing.T) {
	t.Parallel()
	if !strings.Contains(srctext.Uncommented(localAuthSource), "srv.SetPushSessionRegistry(sessions)") {
		t.Fatal("local_auth.go no longer binds the session registry")
	}
}
