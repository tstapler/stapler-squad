package credkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/jules"
	"github.com/tstapler/stapler-squad/log"
)

// ---------------------------------------------------------------------------
// Core types
// ---------------------------------------------------------------------------

// Credential holds resolved auth material for one provider.
// Exactly one of APIKey or BearerToken will be non-empty for a valid credential.
type Credential struct {
	// Provider identifies the AI provider: "anthropic", "google", "openai".
	Provider string

	// APIKey is a long-lived API key (set via developer console or env var).
	// Used in Anthropic's x-api-key header or as a query param for Gemini.
	APIKey string

	// BearerToken is a short-lived OAuth access token obtained via CLI login.
	// Used in Authorization: Bearer <token> headers.
	BearerToken string

	// ExpiresAt is when BearerToken expires. Zero means unknown / no expiry.
	ExpiresAt time.Time

	// IsADC signals that the caller should use Google Application Default
	// Credentials (golang.org/x/oauth2/google.FindDefaultCredentials) rather
	// than setting an Authorization header directly. Only set by
	// AgyCredentialSource when falling back to gcloud ADC.
	IsADC bool

	// Source records where this credential came from, for logs and diagnostics.
	// E.g. "env:ANTHROPIC_API_KEY", "cli_oauth:~/.claude/.credentials.json".
	Source string
}

// IsValid returns true when the credential carries usable auth material.
func (c Credential) IsValid() bool {
	return c.APIKey != "" || c.BearerToken != "" || c.IsADC
}

// AnthropicAuthHeader returns the value of the x-api-key header for Anthropic
// API calls. Returns ("", false) when the credential cannot be used directly
// as an API key (e.g. OAuth tokens use a Bearer header instead).
func (c Credential) AnthropicAuthHeader() (key, value string, ok bool) {
	if c.APIKey != "" {
		return "x-api-key", c.APIKey, true
	}
	if c.BearerToken != "" {
		return "Authorization", "Bearer " + c.BearerToken, true
	}
	return "", "", false
}

// GoogleAuthHeader returns the Authorization header value for Google/Gemini
// REST calls. Returns ("", false) when the credential is ADC-based (the caller
// must obtain a token via the Google SDK instead).
func (c Credential) GoogleAuthHeader() (key, value string, ok bool) {
	if c.BearerToken != "" {
		return "Authorization", "Bearer " + c.BearerToken, true
	}
	// APIKey for Gemini is passed as ?key= query param, not a header.
	return "", "", false
}

// ---------------------------------------------------------------------------
// CredentialSource interface
// ---------------------------------------------------------------------------

// CredentialSource resolves auth material for a named provider.
// Implementations must be safe to call concurrently.
type CredentialSource interface {
	// Name returns a human-readable identifier used in log and error messages.
	Name() string

	// Resolve attempts to load a credential for the given provider.
	// Returns (zero, false, nil) when this source has no credential —
	// not an error. Returns (zero, false, err) on an unexpected I/O failure.
	Resolve(ctx context.Context, provider string) (Credential, bool, error)
}

// ---------------------------------------------------------------------------
// CredentialChain — priority fallback across multiple sources
// ---------------------------------------------------------------------------

// ErrNoCredential is wrapped by CredentialChain.Resolve when no source has a
// credential, so callers can tell "not configured" from a transient failure.
var ErrNoCredential = errors.New("no credential found")

// ErrCredentialExpired is wrapped when a source holds an expired credential.
// It is transient (Claude Code refreshes it), so it is not ErrNoCredential.
var ErrCredentialExpired = errors.New("credential expired")

// CredentialChain tries each source in order, returning the first valid
// credential. It is the central entry point used by ProviderLimitsClient
// and all AI clients.
type CredentialChain struct {
	sources []CredentialSource
	// lastSourceErr holds each source's last error text so an unchanged,
	// persistent failure logs at Warn once and then at Debug.
	lastSourceErr sync.Map // "provider|source" -> string
}

// NewDefaultChain returns a chain with the standard priority order:
//  1. Environment variable (highest priority — always wins)
//  2. Jules keychain (after env so JULES_API_KEY still wins for scripted/CI use)
//  3. Config file explicit entry
//  4. Claude CLI OAuth file (~/.claude/.credentials.json)
//  5. Antigravity OAuth file (~/.gemini/oauth_creds.json), then gcloud ADC
func NewDefaultChain(cfg *config.Config) *CredentialChain {
	return &CredentialChain{sources: []CredentialSource{
		&EnvVarCredentialSource{},
		&JulesCredentialSource{tokens: jules.NewKeyringTokenSource()},
		&ConfigFileCredentialSource{cfg: cfg},
		&ClaudeOAuthCredentialSource{},
		&AgyCredentialSource{},
	}}
}

// NewChain creates a chain from an explicit ordered list of sources.
// Useful in tests and for custom priority overrides.
func NewChain(sources ...CredentialSource) *CredentialChain {
	return &CredentialChain{sources: sources}
}

// SetJulesTokenSource rewires this chain's JulesCredentialSource onto tokens,
// replacing whatever *jules.KeyringTokenSource NewDefaultChain constructed
// for it. server/dependencies.go calls this once at startup so the chain
// shares the single *jules.KeyringTokenSource wired into the Jules
// client/poller quartet, rather than resolving the same OS keychain entry
// through a second, independent cache/circuit-breaker/singleflight-group —
// see jules/keychain.go's KeyringTokenSource doc comment for why only one
// instance may exist per process. A no-op if no JulesCredentialSource is in
// the chain (e.g. a test-built chain via NewChain).
func (c *CredentialChain) SetJulesTokenSource(tokens JulesKeyringTokenSource) {
	for _, src := range c.sources {
		if jcs, ok := src.(*JulesCredentialSource); ok {
			jcs.tokens = tokens
		}
	}
}

// Resolve walks the chain and returns the first valid credential for provider.
// Returns an error only when no source produced a valid credential.
func (c *CredentialChain) Resolve(ctx context.Context, provider string) (Credential, error) {
	var tried []string
	sourceFailed, expired := false, false
	for _, src := range c.sources {
		cred, ok, err := src.Resolve(ctx, provider)
		if err != nil {
			sourceFailed = true
			expired = expired || errors.Is(err, ErrCredentialExpired)
			c.logSourceError(src, provider, err)
			tried = append(tried, src.Name()+"(err)")
			continue
		}
		if ok && cred.IsValid() {
			c.lastSourceErr.Delete(provider + "|" + src.Name())
			log.Debug("resolved credential", "provider", provider, "source", cred.Source)
			return cred, nil
		}
		tried = append(tried, src.Name())
	}
	if sourceFailed {
		// A source error may be transient, so don't report "not configured".
		if expired {
			return Credential{}, fmt.Errorf("%w: no credential resolved for provider %q (tried: %s)", ErrCredentialExpired, provider, strings.Join(tried, ", "))
		}
		return Credential{}, fmt.Errorf("no credential resolved for provider %q (tried: %s)", provider, strings.Join(tried, ", "))
	}
	return Credential{}, fmt.Errorf(
		"%w for provider %q (tried: %s)",
		ErrNoCredential, provider, strings.Join(tried, ", "),
	)
}

func (c *CredentialChain) logSourceError(src CredentialSource, provider string, err error) {
	prev, seen := c.lastSourceErr.Swap(provider+"|"+src.Name(), err.Error())
	if seen && prev == err.Error() {
		log.Debug("credential source error (unchanged)", "source", src.Name(), "provider", provider, "err", err)
		return
	}
	log.Warn("credential source error", "source", src.Name(), "provider", provider, "err", err)
}

// ---------------------------------------------------------------------------
// 1. EnvVarCredentialSource
// ---------------------------------------------------------------------------

// providerEnvVars maps provider names to their canonical environment variables.
var providerEnvVars = map[string][]string{
	"anthropic": {"ANTHROPIC_API_KEY"},
	"google":    {"GEMINI_API_KEY", "GOOGLE_API_KEY"},
	"openai":    {"OPENAI_API_KEY"},
	"jules":     {"JULES_API_KEY"},
}

// EnvVarCredentialSource reads API keys from environment variables.
// This is the highest-priority source in the default chain.
type EnvVarCredentialSource struct{}

func (s *EnvVarCredentialSource) Name() string { return "env" }

func (s *EnvVarCredentialSource) Resolve(_ context.Context, provider string) (Credential, bool, error) {
	vars, ok := providerEnvVars[provider]
	if !ok {
		return Credential{}, false, nil
	}
	for _, envKey := range vars {
		val := os.Getenv(envKey)
		if val != "" {
			return Credential{
				Provider: provider,
				APIKey:   val,
				Source:   "env:" + envKey,
			}, true, nil
		}
	}
	return Credential{}, false, nil
}

// ---------------------------------------------------------------------------
// 2. ConfigFileCredentialSource
// ---------------------------------------------------------------------------

// ConfigFileCredentialSource reads API keys explicitly set in config.json.
// Uses the existing config.AnthropicAPIKey field.
type ConfigFileCredentialSource struct {
	cfg *config.Config
}

func (s *ConfigFileCredentialSource) Name() string { return "config" }

func (s *ConfigFileCredentialSource) Resolve(_ context.Context, provider string) (Credential, bool, error) {
	switch provider {
	case "anthropic":
		if s.cfg.AnthropicAPIKey == "" {
			return Credential{}, false, nil
		}
		return Credential{
			Provider: provider,
			APIKey:   s.cfg.AnthropicAPIKey,
			Source:   "config:anthropicApiKey",
		}, true, nil
	}
	return Credential{}, false, nil
}

// ---------------------------------------------------------------------------
// 3. ClaudeOAuthCredentialSource — reads ~/.claude/.credentials.json
// ---------------------------------------------------------------------------

// claudeCredentials mirrors the structure of ~/.claude/.credentials.json.
// Claude Code stores an OAuth access+refresh token pair when the user logs in
// via browser (Claude Pro/Max subscription). There is no API key in this flow.
type claudeCredentials struct {
	ClaudeAiOAuth *struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
		ExpiresAt    int64  `json:"expiresAt"` // Unix milliseconds
		TokenType    string `json:"tokenType"`
	} `json:"claudeAiOauth"`
}

// ClaudeOAuthCredentialSource reads the OAuth token written by Claude Code
// at ~/.claude/.credentials.json. This is the credential used by users with
// a Claude subscription who have never set ANTHROPIC_API_KEY.
type ClaudeOAuthCredentialSource struct {
	// HomeDirOverride overrides os.UserHomeDir() — used in tests.
	HomeDirOverride string
}

func (s *ClaudeOAuthCredentialSource) Name() string { return "claude_oauth" }

func (s *ClaudeOAuthCredentialSource) Resolve(_ context.Context, provider string) (Credential, bool, error) {
	if provider != "anthropic" {
		return Credential{}, false, nil
	}

	home := s.HomeDirOverride
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return Credential{}, false, fmt.Errorf("claude oauth: home dir: %w", err)
		}
	}

	path := filepath.Join(home, ".claude", ".credentials.json")
	// #nosec G304 -- path is home dir (os.UserHomeDir, or a test-only override) plus a
	// literal well-known suffix; never derived from network/RPC input.
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Credential{}, false, nil // not installed / not logged in
	}
	if err != nil {
		return Credential{}, false, fmt.Errorf("claude oauth: read %s: %w", path, err)
	}

	var creds claudeCredentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return Credential{}, false, fmt.Errorf("claude oauth: parse %s: %w", path, err)
	}
	if creds.ClaudeAiOAuth == nil || creds.ClaudeAiOAuth.AccessToken == "" {
		return Credential{}, false, nil
	}

	expiresAt := time.UnixMilli(creds.ClaudeAiOAuth.ExpiresAt)
	if creds.ClaudeAiOAuth.ExpiresAt > 0 && time.Now().After(expiresAt) {
		// Expired is a transient, present-but-unusable state (Claude Code refreshes it),
		// so report an error: Resolve must not call it "not configured" and stop polling.
		return Credential{}, false, fmt.Errorf("claude oauth: access token expired at %s: %w", expiresAt.Format(time.RFC3339), ErrCredentialExpired)
	}

	return Credential{
		Provider:    "anthropic",
		BearerToken: creds.ClaudeAiOAuth.AccessToken,
		ExpiresAt:   expiresAt,
		Source:      "cli_oauth:~/.claude/.credentials.json",
	}, true, nil
}

// ---------------------------------------------------------------------------
// 4. AgyCredentialSource — reads ~/.gemini/oauth_creds.json + gcloud ADC
// ---------------------------------------------------------------------------

// geminiOAuthCreds mirrors ~/.gemini/oauth_creds.json written by `agy auth login`.
type geminiOAuthCreds struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiryDate   int64  `json:"expiry_date"` // Unix milliseconds
	Scope        string `json:"scope"`
	TokenType    string `json:"token_type"`
}

// gcloudADCCreds mirrors ~/.config/gcloud/application_default_credentials.json.
// type "authorized_user" means the user ran `gcloud auth application-default login`.
type gcloudADCCreds struct {
	Type         string `json:"type"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`
	Account      string `json:"account"`
}

// AgyCredentialSource resolves Google/Gemini credentials for Antigravity users.
// It tries sources in this order:
//  1. ~/.gemini/oauth_creds.json (written by `agy auth login`)
//  2. ~/.config/gcloud/application_default_credentials.json (gcloud ADC)
//
// When the ADC path is selected, Credential.IsADC is set to true — the caller
// must use golang.org/x/oauth2/google.FindDefaultCredentials rather than
// setting an Authorization header manually.
type AgyCredentialSource struct {
	// HomeDirOverride overrides os.UserHomeDir() — used in tests.
	HomeDirOverride string
}

func (s *AgyCredentialSource) Name() string { return "agy_oauth" }

func (s *AgyCredentialSource) Resolve(_ context.Context, provider string) (Credential, bool, error) {
	if provider != "google" {
		return Credential{}, false, nil
	}

	home := s.HomeDirOverride
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return Credential{}, false, fmt.Errorf("agy oauth: home dir: %w", err)
		}
	}

	// --- Source 1: ~/.gemini/oauth_creds.json ---
	agyPath := filepath.Join(home, ".gemini", "oauth_creds.json")
	if cred, ok, err := s.resolveAgyOAuth(agyPath); ok || err != nil {
		return cred, ok, err
	}

	// --- Source 2: gcloud ADC ---
	adcPath := filepath.Join(home, ".config", "gcloud", "application_default_credentials.json")
	return s.resolveGcloudADC(adcPath)
}

func (s *AgyCredentialSource) resolveAgyOAuth(path string) (Credential, bool, error) {
	// #nosec G304 -- path is always agyPath from Resolve() above: home dir plus a literal
	// well-known suffix, never derived from network/RPC input.
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Credential{}, false, nil
	}
	if err != nil {
		return Credential{}, false, fmt.Errorf("agy oauth: read %s: %w", path, err)
	}

	var creds geminiOAuthCreds
	if err := json.Unmarshal(data, &creds); err != nil {
		return Credential{}, false, fmt.Errorf("agy oauth: parse %s: %w", path, err)
	}
	if creds.AccessToken == "" {
		return Credential{}, false, nil
	}

	expiresAt := time.UnixMilli(creds.ExpiryDate)
	if creds.ExpiryDate > 0 && time.Now().After(expiresAt) {
		log.Debug("agy oauth: access token expired", "expired_at", expiresAt)
		// Future: exchange creds.RefreshToken for a new access token here.
		return Credential{}, false, nil
	}

	return Credential{
		Provider:    "google",
		BearerToken: creds.AccessToken,
		ExpiresAt:   expiresAt,
		Source:      "cli_oauth:~/.gemini/oauth_creds.json",
	}, true, nil
}

func (s *AgyCredentialSource) resolveGcloudADC(path string) (Credential, bool, error) {
	// #nosec G304 -- path is always adcPath from Resolve() above: home dir plus a literal
	// well-known suffix, never derived from network/RPC input.
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Credential{}, false, nil
	}
	if err != nil {
		return Credential{}, false, fmt.Errorf("gcloud adc: read %s: %w", path, err)
	}

	var creds gcloudADCCreds
	if err := json.Unmarshal(data, &creds); err != nil {
		return Credential{}, false, fmt.Errorf("gcloud adc: parse %s: %w", path, err)
	}
	// Only "authorized_user" type has a usable refresh token.
	if creds.Type != "authorized_user" || creds.RefreshToken == "" {
		return Credential{}, false, nil
	}

	return Credential{
		Provider: "google",
		IsADC:    true, // caller must use google SDK, not manual Bearer header
		Source:   "gcloud_adc:~/.config/gcloud/application_default_credentials.json",
	}, true, nil
}

// ---------------------------------------------------------------------------
// 5. JulesCredentialSource — reads the Jules API key from the OS keychain
// ---------------------------------------------------------------------------

// JulesKeyringTokenSource is the subset of *jules.KeyringTokenSource this
// package depends on, so tests can inject a stub without touching the real
// OS keychain.
type JulesKeyringTokenSource interface {
	APIKey(ctx context.Context) (jules.JulesAPIKey, error)
}

// JulesCredentialSource resolves the Jules API key for provider "jules" by
// delegating to a jules.KeyringTokenSource (OS-keychain-backed, per
// project_plans/google-jules-integration/implementation/plan.md Epic 1.2).
// It is a no-op for every other provider.
type JulesCredentialSource struct {
	tokens JulesKeyringTokenSource
}

func (s *JulesCredentialSource) Name() string { return "jules_keychain" }

func (s *JulesCredentialSource) Resolve(ctx context.Context, provider string) (Credential, bool, error) {
	if provider != "jules" {
		return Credential{}, false, nil
	}

	key, err := s.tokens.APIKey(ctx)
	if err != nil {
		if errors.Is(err, jules.ErrJulesNotConfigured) {
			return Credential{}, false, nil // feature off, not an error to surface
		}
		return Credential{}, false, fmt.Errorf("jules keychain: %w", err)
	}

	return Credential{
		Provider: "jules",
		APIKey:   string(key),
		Source:   "jules_keychain",
	}, true, nil
}
