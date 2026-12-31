package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/gofrs/flock"
)

const credentialFileName = "passkeys.json"

// CredentialStore persists WebAuthn credentials to disk as JSON.
// Thread-safe via a mutex for in-process coordination and a file lock for
// multi-process safety (though stapler-squad runs as a single process).
type CredentialStore struct {
	mu       sync.RWMutex
	filePath string
	data     credentialData
}

type credentialData struct {
	Credentials []storedCredential `json:"credentials"`
}

// storedCredential is a JSON-serialisable wrapper around webauthn.Credential.
// DisplayName, CreatedAt, and LastUsedAt are additive fields: existing records
// without them will zero-value gracefully on load.
type storedCredential struct {
	ID              []byte                 `json:"id"`
	PublicKey       []byte                 `json:"public_key"`
	AttestationType string                 `json:"attestation_type"`
	Authenticator   webauthn.Authenticator `json:"authenticator"`
	DisplayName     string                 `json:"display_name,omitempty"`
	CreatedAt       time.Time              `json:"created_at,omitempty"`
	LastUsedAt      *time.Time             `json:"last_used_at,omitempty"`
	// RPID is the proxy RP ID the credential was registered on. Empty for LAN
	// credentials and for every record written before the field existed.
	RPID string `json:"rp_id,omitempty"`
}

// StoredCredentialInfo is the public view of a stored credential for the HTTP API.
type StoredCredentialInfo struct {
	ID          string     `json:"id"`
	DisplayName string     `json:"display_name"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	SignCount   uint32     `json:"sign_count"`
	// RPID labels the address the passkey belongs to; empty for LAN and legacy credentials.
	RPID string `json:"rp_id,omitempty"`
}

// NewCredentialStore creates or loads the credential store from the workspace
// config directory.
func NewCredentialStore() (*CredentialStore, error) {
	configDir, err := config.GetConfigDir()
	if err != nil {
		return nil, fmt.Errorf("get config dir: %w", err)
	}

	return NewCredentialStoreAt(filepath.Join(configDir, credentialFileName))
}

// NewCredentialStoreAt creates or loads a credential store backed by filePath.
func NewCredentialStoreAt(filePath string) (*CredentialStore, error) {
	cs := &CredentialStore{filePath: filePath}

	if err := cs.load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("load credential store: %w", err)
	}

	return cs, nil
}

// HasCredentials reports whether any passkeys are registered.
func (cs *CredentialStore) HasCredentials() bool {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	return len(cs.data.Credentials) > 0
}

// HasCredentialsForRP reports whether any credential is registered for rpID
// ("" selecting LAN and legacy ones).
func (cs *CredentialStore) HasCredentialsForRP(rpID string) bool {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	for _, sc := range cs.data.Credentials {
		if sc.RPID == rpID {
			return true
		}
	}
	return false
}

// GetCredentials returns a copy of all stored credentials.
func (cs *CredentialStore) GetCredentials() []webauthn.Credential {
	return cs.credentialsWhere(func(storedCredential) bool { return true })
}

// GetCredentialsForRP returns the credentials registered for rpID. An empty
// rpID selects the LAN and legacy credentials, which never carry an RPID.
func (cs *CredentialStore) GetCredentialsForRP(rpID string) []webauthn.Credential {
	return cs.credentialsWhere(func(sc storedCredential) bool { return sc.RPID == rpID })
}

func (cs *CredentialStore) credentialsWhere(keep func(storedCredential) bool) []webauthn.Credential {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	creds := make([]webauthn.Credential, 0, len(cs.data.Credentials))
	for _, sc := range cs.data.Credentials {
		if !keep(sc) {
			continue
		}
		creds = append(creds, webauthn.Credential{
			ID:              sc.ID,
			PublicKey:       sc.PublicKey,
			AttestationType: sc.AttestationType,
			Authenticator:   sc.Authenticator,
		})
	}
	return creds
}

// AddCredential persists a new credential atomically.
// displayName is stored as-is; callers may pass an empty string. rpID is the
// proxy RP ID the credential belongs to, or "" for a LAN credential.
func (cs *CredentialStore) AddCredential(cred webauthn.Credential, displayName, rpID string) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	cs.data.Credentials = append(cs.data.Credentials, storedCredential{
		ID:              cred.ID,
		PublicKey:       cred.PublicKey,
		AttestationType: cred.AttestationType,
		Authenticator:   cred.Authenticator,
		DisplayName:     displayName,
		CreatedAt:       time.Now().UTC(),
		RPID:            rpID,
	})

	return cs.save()
}

// UpdateCredential updates the sign count and last-used timestamp of an existing credential.
func (cs *CredentialStore) UpdateCredential(cred webauthn.Credential) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	for i, sc := range cs.data.Credentials {
		if bytes.Equal(sc.ID, cred.ID) {
			cs.data.Credentials[i].Authenticator = cred.Authenticator
			now := time.Now().UTC()
			cs.data.Credentials[i].LastUsedAt = &now
			return cs.save()
		}
	}
	return fmt.Errorf("credential %x not found", cred.ID)
}

// ListCredentials returns credential metadata for all stored credentials.
func (cs *CredentialStore) ListCredentials() []StoredCredentialInfo {
	return cs.listWhere(func(storedCredential) bool { return true })
}

// ListCredentialsForRP is ListCredentials limited to rpID ("" selecting LAN and
// legacy credentials).
func (cs *CredentialStore) ListCredentialsForRP(rpID string) []StoredCredentialInfo {
	return cs.listWhere(func(sc storedCredential) bool { return sc.RPID == rpID })
}

func (cs *CredentialStore) listWhere(keep func(storedCredential) bool) []StoredCredentialInfo {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	out := make([]StoredCredentialInfo, 0, len(cs.data.Credentials))
	for _, sc := range cs.data.Credentials {
		if !keep(sc) {
			continue
		}
		var createdAt *time.Time
		if !sc.CreatedAt.IsZero() {
			t := sc.CreatedAt
			createdAt = &t
		}
		out = append(out, StoredCredentialInfo{
			ID:          fmt.Sprintf("%x", sc.ID),
			DisplayName: sc.DisplayName,
			CreatedAt:   createdAt,
			LastUsedAt:  sc.LastUsedAt,
			SignCount:   sc.Authenticator.SignCount,
			RPID:        sc.RPID,
		})
	}
	return out
}

// RemoveCredential removes a credential by ID.
func (cs *CredentialStore) RemoveCredential(credID []byte) error {
	_, err := cs.RemoveCredentialReportingRP(credID)
	return err
}

// RemoveCredentialReportingRP removes a credential by ID and returns the RP ID
// it was registered under ("" for LAN and legacy ones).
func (cs *CredentialStore) RemoveCredentialReportingRP(credID []byte) (string, error) {
	return cs.removeWhere(credID, func(storedCredential) bool { return true })
}

// RemoveCredentialForRP removes a credential by ID only if it belongs to rpID
// ("" meaning LAN and legacy credentials); another RP's credential reports
// "not found", exactly like a missing one.
func (cs *CredentialStore) RemoveCredentialForRP(credID []byte, rpID string) error {
	_, err := cs.removeWhere(credID, func(sc storedCredential) bool { return sc.RPID == rpID })
	return err
}

func (cs *CredentialStore) removeWhere(credID []byte, allowed func(storedCredential) bool) (string, error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	for i, sc := range cs.data.Credentials {
		if bytes.Equal(sc.ID, credID) && allowed(sc) {
			cs.data.Credentials = append(cs.data.Credentials[:i], cs.data.Credentials[i+1:]...)
			return sc.RPID, cs.save()
		}
	}
	return "", fmt.Errorf("credential %x not found", credID)
}

// CredentialCount returns the number of registered passkeys.
func (cs *CredentialStore) CredentialCount() int {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	return len(cs.data.Credentials)
}

func (cs *CredentialStore) load() error {
	lock := flock.New(cs.filePath + ".lock")
	if err := lock.RLock(); err != nil {
		return fmt.Errorf("acquire read lock: %w", err)
	}
	defer lock.Unlock() //nolint:errcheck

	data, err := os.ReadFile(cs.filePath)
	if err != nil {
		return err
	}

	return json.Unmarshal(data, &cs.data)
}

func (cs *CredentialStore) save() error {
	if err := os.MkdirAll(filepath.Dir(cs.filePath), 0700); err != nil {
		return fmt.Errorf("create dir: %w", err)
	}

	lock := flock.New(cs.filePath + ".lock")
	if err := lock.Lock(); err != nil {
		return fmt.Errorf("acquire write lock: %w", err)
	}
	defer lock.Unlock() //nolint:errcheck

	data, err := json.MarshalIndent(cs.data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal credentials: %w", err)
	}

	tmp := cs.filePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}

	if err := os.Rename(tmp, cs.filePath); err != nil {
		return fmt.Errorf("rename to final path: %w", err)
	}

	log.Info("auth: saved passkey credentials", "count", len(cs.data.Credentials))
	return nil
}
