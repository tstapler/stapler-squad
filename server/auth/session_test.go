package auth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestSessionManager_ShouldFollowInjectedClock_When_ValidatedAcross12hBoundary(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{t: time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)}
	sm := NewSessionManager("", WithClock(clock.Now))
	t.Cleanup(sm.Close)

	token, err := sm.CreateAuthSessionTTL(12*time.Hour, SessionMethodLocalCode)
	if err != nil {
		t.Fatalf("CreateAuthSessionTTL: %v", err)
	}
	if !sm.ValidateAuthSession(token) {
		t.Fatal("session should be valid at creation time")
	}
	clock.Advance(12 * time.Hour)
	if !sm.ValidateAuthSession(token) {
		t.Fatal("session should still be valid exactly at fixed+12h")
	}
	clock.Advance(time.Second)
	if sm.ValidateAuthSession(token) {
		t.Fatal("session should be expired after fixed+12h")
	}
}

func TestSessionManager_ShouldUseClockOnlyViaInjection_WhenGrepForTimeNow(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("session.go")
	if err != nil {
		t.Fatalf("read session.go: %v", err)
	}
	var hits []string
	for _, line := range strings.Split(string(src), "\n") {
		if strings.Contains(line, "time.Now") {
			hits = append(hits, strings.TrimSpace(line))
		}
	}
	if len(hits) != 1 || !strings.HasPrefix(hits[0], "now:") {
		t.Fatalf("time.Now must appear only in the default-clock assignment, got %q", hits)
	}
}

func TestSessionInfo_ShouldReturnMethodCreatedAndExpiry_WhenSessionLive(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{t: time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)}
	sm := NewSessionManager("", WithClock(clock.Now))
	t.Cleanup(sm.Close)

	token, err := sm.CreateAuthSessionTTL(12*time.Hour, SessionMethodLocalCode)
	if err != nil {
		t.Fatalf("CreateAuthSessionTTL: %v", err)
	}
	got, ok := sm.SessionInfo(token)
	want := SessionInfo{
		Method:    SessionMethodLocalCode,
		CreatedAt: time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC),
		ExpiresAt: time.Date(2026, 11, 25, 22, 0, 0, 0, time.UTC),
	}
	if !ok || got != want {
		t.Fatalf("SessionInfo = %+v, %v; want %+v, true", got, ok, want)
	}
}

func TestSessionInfo_ShouldReturnFalse_WhenRevokedOrExpired(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{t: time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)}
	sm := NewSessionManager("", WithClock(clock.Now))
	t.Cleanup(sm.Close)

	revoked, _ := sm.CreateAuthSessionTTL(time.Hour, SessionMethodPasskey)
	expired, _ := sm.CreateAuthSessionTTL(time.Minute, SessionMethodPasskey)
	sm.RevokeAuthSession(revoked)
	clock.Advance(2 * time.Minute)
	if _, ok := sm.SessionInfo(revoked); ok {
		t.Error("revoked session should not be reported")
	}
	if _, ok := sm.SessionInfo(expired); ok {
		t.Error("expired session should not be reported")
	}
	if _, ok := sm.SessionInfo("nope"); ok {
		t.Error("unknown token should not be reported")
	}
}

func TestSessionManager_ShouldLoadLegacyMethod_WhenRowHasNoOrBogusMethod(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{t: time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "auth-sessions.json")
	rows := `{"sessions":[` +
		`{"token":"t0","created_at":"2026-11-25T09:00:00Z","expires_at":"2026-11-26T09:00:00Z"},` +
		`{"token":"t1","method":"bogus","created_at":"2026-11-25T09:00:00Z","expires_at":"2026-11-26T09:00:00Z"},` +
		`{"token":"t2","method":"passkey","created_at":"2026-11-25T09:00:00Z","expires_at":"2026-11-26T09:00:00Z"}]}`
	if err := os.WriteFile(path, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	sm := NewSessionManager(path, WithClock(clock.Now))
	t.Cleanup(sm.Close)

	for tok, want := range map[string]SessionMethod{"t0": SessionMethodLegacy, "t1": SessionMethodLegacy, "t2": SessionMethodPasskey} {
		info, ok := sm.SessionInfo(tok)
		if !ok || info.Method != want {
			t.Errorf("%s: got %q, %v; want %q, true", tok, info.Method, ok, want)
		}
	}
	if got := SessionMethodLegacy.AuthMethod(); got != AuthMethodUnknown {
		t.Errorf("legacy AuthMethod = %q, want unknown", got)
	}
}

func TestSessionManager_ShouldLoadLegacyRowAsValidUntilExpiry_When_NoMethodField(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{t: time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "auth-sessions.json")
	row := `{"sessions":[{"token":"legacy","created_at":"2026-11-25T09:00:00Z","expires_at":"2026-11-25T11:00:00Z"}]}`
	if err := os.WriteFile(path, []byte(row), 0o600); err != nil {
		t.Fatal(err)
	}
	sm := NewSessionManager(path, WithClock(clock.Now))
	t.Cleanup(sm.Close)

	if !sm.ValidateAuthSession("legacy") {
		t.Error("legacy row should validate before expiry")
	}
	clock.Advance(2 * time.Hour)
	if sm.ValidateAuthSession("legacy") {
		t.Error("legacy row should be invalid after expiry")
	}
}

func TestMethodTypes_ShouldMatchAdr001Sets_WhenEnumeratingConstants(t *testing.T) {
	t.Parallel()
	stored := []SessionMethod{SessionMethodLocalCode, SessionMethodPasskey}
	wantStored := []string{"local_code", "passkey"}
	for i, m := range stored {
		if string(m) != wantStored[i] {
			t.Errorf("SessionMethod[%d] = %q, want %q", i, m, wantStored[i])
		}
	}
	derived := []AuthMethod{AuthMethodLocalCode, AuthMethodPasskey, AuthMethodToken, AuthMethodUnknown}
	wantDerived := []string{"local_code", "passkey", "token", "unknown"}
	for i, m := range derived {
		if string(m) != wantDerived[i] {
			t.Errorf("AuthMethod[%d] = %q, want %q", i, m, wantDerived[i])
		}
	}
	for _, m := range stored {
		if got := string(m.AuthMethod()); got != string(m) {
			t.Errorf("%q.AuthMethod() = %q, want identical string", m, got)
		}
	}
}

func TestSessionManager_ShouldPersistMethodAndStayDecodableByOldBinary_WhenFileBacked(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "auth-sessions.json")
	sm := NewSessionManager(path)
	t.Cleanup(sm.Close)
	token, err := sm.CreateAuthSessionTTL(time.Hour, SessionMethodLocalCode)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"method":"local_code"`) {
		t.Fatalf("method not persisted: %s", data)
	}

	// The pre-change on-disk shape, with no Method field.
	type oldSession struct {
		Token     string    `json:"token"`
		CreatedAt time.Time `json:"created_at"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	var old struct {
		Sessions []*oldSession `json:"sessions"`
	}
	if err := json.Unmarshal(data, &old); err != nil {
		t.Fatalf("old binary shape failed to decode: %v", err)
	}
	if len(old.Sessions) != 1 || old.Sessions[0].Token != token {
		t.Fatalf("old decode lost the token: %+v", old.Sessions)
	}
}
