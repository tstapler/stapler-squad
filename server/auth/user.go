package auth

import "github.com/go-webauthn/webauthn/webauthn"

// singleUser represents the single local user for stapler-squad.
// stapler-squad is a single-user application; all registered passkeys belong
// to the same implicit "owner" account.
const ownerUserID = "stapler-squad-owner"

// localUser implements webauthn.User for the single owner account.
type localUser struct {
	store *CredentialStore
	// scoped limits WebAuthnCredentials to rpID's credentials ("" meaning LAN
	// and legacy ones) instead of every stored credential.
	scoped bool
	rpID   string
}

func newLocalUser(store *CredentialStore) *localUser {
	return &localUser{store: store}
}

// newLocalUserForRP is a user whose credentials are only those registered for
// rpID, so a ceremony on one origin never offers another origin's credentials.
func newLocalUserForRP(store *CredentialStore, rpID string) *localUser {
	return &localUser{store: store, scoped: true, rpID: rpID}
}

func (u *localUser) WebAuthnID() []byte {
	return []byte(ownerUserID)
}

func (u *localUser) WebAuthnName() string {
	return "owner"
}

func (u *localUser) WebAuthnDisplayName() string {
	return "Stapler Squad Owner"
}

func (u *localUser) WebAuthnCredentials() []webauthn.Credential {
	if u.scoped {
		return u.store.GetCredentialsForRP(u.rpID)
	}
	return u.store.GetCredentials()
}
