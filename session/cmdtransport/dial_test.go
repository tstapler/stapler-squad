package cmdtransport

import (
	"strings"
	"testing"
)

func TestSSHWArgv(t *testing.T) {
	t.Parallel()
	got := strings.Join(SSHWArgv(nil, "dev.example.com", 2222, "dev-box"), " ")
	if want := "ssh -W dev.example.com:2222 -- dev-box"; got != want {
		t.Fatalf("argv = %q, want %q", got, want)
	}
	got = strings.Join(SSHWArgv([]string{"-F", "/c"}, "::1", 22, "a"), " ")
	if want := "ssh -F /c -W [::1]:22 -- a"; got != want {
		t.Fatalf("argv = %q, want %q", got, want)
	}
}
