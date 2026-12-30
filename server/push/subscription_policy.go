package push

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/log"
)

const (
	maxSubscriptions     = 20
	maxSubscribeBodySize = 8 * 1024
)

// pushHostSuffixes and pushHosts are the browser vendors' push services.
var (
	pushHostSuffixes = []string{".push.apple.com", ".push.services.mozilla.com", ".notify.windows.com"}
	pushHosts        = []string{"fcm.googleapis.com"}
)

var (
	errEndpointNotAllowed   = errors.New("endpoint is not a browser push service")
	errTooManySubscriptions = errors.New("too many push subscriptions; remove one first")
)

// pushHTTPClient never follows redirects, so an allowed host cannot forward a push elsewhere.
var pushHTTPClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// validateEndpoint accepts only https URLs of a known browser push service.
func validateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return errEndpointNotAllowed
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range pushHosts {
		if host == h {
			return nil
		}
	}
	for _, suffix := range pushHostSuffixes {
		if strings.HasSuffix(host, suffix) {
			return nil
		}
	}
	return errEndpointNotAllowed
}

// Registration says who registered a subscription. A SessionRef row is removed with that
// sign-in; a Local row came from a listener that needs no sign-in. A row with neither is
// sent to only while no listener requires one.
type Registration struct {
	SessionRef string `json:"session_ref,omitempty"`
	RPID       string `json:"rp_id,omitempty"`
	Local      bool   `json:"local,omitempty"`
}

type storedSubscription struct {
	PushSubscription
	Registration
}

// SessionRegistry is the sign-in session store subscriptions are bound to.
type SessionRegistry interface {
	// SessionRef identifies the live session behind a cookie token.
	SessionRef(token string) (ref, rpID string, ok bool)
	// OnRevoke calls fn when sessions are ended by logout or revocation, not by expiry.
	OnRevoke(fn func(match func(ref, rpID string) bool))
}

func subscriptionID(endpoint string) string {
	hash := sha256.Sum256([]byte(endpoint))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

// BindSessions removes a sign-in's subscriptions when it is revoked.
func (ps *PushService) BindSessions(reg SessionRegistry) {
	reg.OnRevoke(ps.removeRevoked)
}

// RequireSignedInSubscriptions stops sends to rows that carry no Registration. One-way:
// call it once any listener requires a credential.
func (ps *PushService) RequireSignedInSubscriptions() { ps.signInRequired.Store(true) }

// Register stores a validated subscription with its origin.
func (ps *PushService) Register(sub PushSubscription, from Registration) (string, error) {
	if err := ps.checkEndpoint(sub.Endpoint); err != nil {
		return "", err
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()

	subID := subscriptionID(sub.Endpoint)
	if _, known := ps.subscriptions[subID]; !known && len(ps.subscriptions) >= maxSubscriptions && !ps.evictUnboundLocked() {
		return "", errTooManySubscriptions
	}
	ps.subscriptions[subID] = storedSubscription{PushSubscription: sub, Registration: from}
	ps.saveSubscriptions()
	return subID, nil
}

// evictUnboundLocked drops one row nothing vouches for, to make room for a new device.
func (ps *PushService) evictUnboundLocked() bool {
	for id, s := range ps.subscriptions {
		if s.SessionRef == "" && !s.Local {
			delete(ps.subscriptions, id)
			return true
		}
	}
	return false
}

func (ps *PushService) removeRevoked(match func(ref, rpID string) bool) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	removed := 0
	for id, s := range ps.subscriptions {
		if s.SessionRef != "" && match(s.SessionRef, s.RPID) {
			delete(ps.subscriptions, id)
			removed++
		}
	}
	if removed > 0 {
		ps.saveSubscriptions()
		log.Info("removed push subscriptions of revoked sign-ins", "count", removed)
	}
}

// recipients are the subscriptions a notification may be sent to now.
func (ps *PushService) recipients() []PushSubscription {
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	signInRequired := ps.signInRequired.Load()
	subs := make([]PushSubscription, 0, len(ps.subscriptions))
	for _, s := range ps.subscriptions {
		if signInRequired && s.SessionRef == "" && !s.Local {
			continue
		}
		if err := ps.checkEndpoint(s.Endpoint); err != nil {
			continue
		}
		subs = append(subs, s.PushSubscription)
	}
	return subs
}
