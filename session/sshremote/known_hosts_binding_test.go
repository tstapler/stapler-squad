package sshremote

import "testing"

// A trusted key vouches for one identity (kind, target, command). EnforceBinding forgets the key
// when the identity changed by any route, such as a hand edit of config.json.
func TestEnforceBinding_should_ForgetTheKey_When_TheBindingChanged(t *testing.T) {
	t.Parallel()
	s := newTestKnownHostsStore(t)
	const host = "[stdio.dev-1.invalid]:22"
	if err := s.TrustBound(host, newTestHostKey(t), "binding-a"); err != nil {
		t.Fatalf("TrustBound: %v", err)
	}

	kept, err := s.EnforceBinding(host, "binding-a")
	if err != nil || !kept {
		t.Fatalf("same binding: kept=%v err=%v, want kept", kept, err)
	}
	if ok, _ := s.IsHostTrusted(host); !ok {
		t.Fatal("key must stay trusted under an unchanged binding")
	}

	kept, err = s.EnforceBinding(host, "binding-b")
	if err != nil || kept {
		t.Fatalf("changed binding: kept=%v err=%v, want forgotten", kept, err)
	}
	if ok, _ := s.IsHostTrusted(host); ok {
		t.Fatal("key must be forgotten once the binding changed")
	}
}

// A key written without a binding (plain Trust) cannot prove which identity it vouched for, so a
// bound lookup treats it as untrusted rather than silently inheriting it.
func TestEnforceBinding_should_ForgetAnUnboundKey(t *testing.T) {
	t.Parallel()
	s := newTestKnownHostsStore(t)
	const host = "[stdio.dev-1.invalid]:22"
	if err := s.Trust(host, newTestHostKey(t)); err != nil {
		t.Fatalf("Trust: %v", err)
	}
	kept, err := s.EnforceBinding(host, "binding-a")
	if err != nil || kept {
		t.Fatalf("unbound key: kept=%v err=%v, want forgotten", kept, err)
	}
}

func TestEnforceBinding_should_ReportNotKept_When_NothingIsTrusted(t *testing.T) {
	t.Parallel()
	s := newTestKnownHostsStore(t)
	kept, err := s.EnforceBinding("[stdio.none.invalid]:22", "x")
	if err != nil || kept {
		t.Fatalf("kept=%v err=%v, want not kept", kept, err)
	}
}

func TestTrustBound_should_KeepVerifyingTheKey(t *testing.T) {
	t.Parallel()
	s := newTestKnownHostsStore(t)
	const host = "[stdio.dev-1.invalid]:22"
	key := newTestHostKey(t)
	if err := s.TrustBound(host, key, "binding-a"); err != nil {
		t.Fatalf("TrustBound: %v", err)
	}
	if err := s.Verify(host, key); err != nil {
		t.Fatalf("a bound entry must still verify: %v", err)
	}
}
