package launch

// mcp.go holds the per-session MCP credential plumbing of ADR-007 rule 0: the
// proof is delivered only through 0600 files, never argv and never the tmux
// environment. The minting side lives in server/services (McpProofs); session
// reaches it through the injected provider because server/services imports
// session.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/localtoken"
	"github.com/tstapler/stapler-squad/session/launchcmd"
)

const (
	// MCPConfigDirName holds the per-session MCP config files (0700 directory).
	MCPConfigDirName = "mcp"
	// MCPProofsDirName holds one proof file per session (0700 directory); the
	// stdio proxy and OpenCode's {file:} substitution read it.
	MCPProofsDirName = "mcp-proofs"
	// MCPProofHeader is the request header that carries the proof.
	MCPProofHeader = "X-Stapler-Session-Proof"
	// MCPProofValuePrefix starts every proof value, so the best-effort output
	// redaction matches proofs and not arbitrary 64-hex strings.
	MCPProofValuePrefix = "ssqmcp1."

	mcpServerName      = "stapler-squad"
	mcpDirMode         = 0o700
	mcpFileMode        = 0o600
	mcpProofRedaction  = "[redacted-proof]"
	opencodeConfigEnv  = "OPENCODE_CONFIG"
	opencodeConfigName = ".opencode.json"
)

// IsAgentRequest reports whether h carries an agent-session identity, verified or not.
func IsAgentRequest(h http.Header) bool {
	return strings.TrimSpace(h.Get("X-Stapler-Session-UUID")) != "" || h.Get(MCPProofHeader) != ""
}

var mcpProofValuePattern = regexp.MustCompile(regexp.QuoteMeta(MCPProofValuePrefix) + `[0-9a-f]{64}`)

// RedactMCPProofs replaces every proof value in s. Best effort, not a boundary
// (ADR-007 rule 0): it only covers the tools that call it.
func RedactMCPProofs(s string) string {
	return mcpProofValuePattern.ReplaceAllString(s, mcpProofRedaction)
}

// ValidMCPSessionUUID reports whether uuid is safe to use as a file name.
func ValidMCPSessionUUID(uuid string) bool {
	return uuid != "" && !strings.ContainsAny(uuid, `/\`) && !strings.Contains(uuid, "..")
}

// MCPProofFilePath is where a session's proof is kept for the stdio proxy.
func MCPProofFilePath(configDir, sessionUUID string) string {
	return filepath.Join(configDir, MCPProofsDirName, sessionUUID)
}

// MCPProofFilePresent reports whether the session has a proof file.
func MCPProofFilePresent(configDir, sessionUUID string) bool {
	if !ValidMCPSessionUUID(sessionUUID) {
		return false
	}
	info, err := os.Stat(MCPProofFilePath(configDir, sessionUUID))
	return err == nil && info.Mode().IsRegular()
}

// mcpProofProvider mints a session's proof header value; nil (boot window,
// unit tests) or ok=false means no proof is emitted.
var mcpProofProvider atomic.Pointer[func(sessionUUID string) (string, bool)]

// SetMCPProofProvider installs the process-wide source of per-session MCP
// proofs (ADR-007 rule 0), wired from server because session cannot import
// server/services. Process-wide rather than per session so every launch path
// (create, resume, restart) sees it without per-call-site wiring; nil, or a
// provider returning ok=false, means no proof is emitted.
func SetMCPProofProvider(fn func(sessionUUID string) (headerValue string, ok bool)) {
	if fn == nil {
		mcpProofProvider.Store(nil)
		return
	}
	mcpProofProvider.Store(&fn)
}

// mcpProofHeaderValue returns the session's proof, or "" when none is available.
func mcpProofHeaderValue(sessionUUID string) string {
	p := mcpProofProvider.Load()
	if p == nil || !ValidMCPSessionUUID(sessionUUID) {
		return ""
	}
	value, ok := (*p)(sessionUUID)
	if !ok {
		return ""
	}
	return value
}

// resolveMCPServerURL returns the MCP server URL for this launch: the provider's, or
// in.MCPURLFallback when no provider is wired or it resolves empty.
func resolveMCPServerURL(in Input) string {
	if in.MCPURLProvider != nil {
		if url := (*in.MCPURLProvider)(); url != "" {
			return url
		}
	}
	return in.MCPURLFallback
}

func marshalMCPServerConfig(url string, headers map[string]string) string {
	cfg, err := json.Marshal(map[string]any{"mcpServers": map[string]any{mcpServerName: map[string]any{
		"type": "http", "url": url, "headers": headers,
	}}})
	if err != nil { // unreachable: only strings
		return "{}"
	}
	return string(cfg)
}

// writeMCPConfigFile writes data to <configDir>/mcp/<name>, 0600 in a 0700
// directory (permissions are re-asserted: WriteFile keeps an old file's mode).
func writeMCPConfigFile(configDir, name string, data []byte) (string, error) {
	dir := filepath.Join(configDir, MCPConfigDirName)
	if err := os.MkdirAll(dir, mcpDirMode); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, mcpDirMode); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, mcpFileMode); err != nil {
		return "", err
	}
	if err := os.Chmod(path, mcpFileMode); err != nil {
		return "", err
	}
	return path, nil
}

// mcpCredentials are the secrets a session's MCP config may carry.
type mcpCredentials struct {
	Token string // local API token (require_local_auth); "" when none
	Proof string // per-session proof header value; "" when none
}

// claudeMCPConfigArgs returns the --mcp-config flag and its shell-quoted JSON value.
// Uses the Streamable HTTP transport (type "http") pointing at mcpURL, with the
// session UUID passed as a request header. The server middleware at /mcp extracts
// X-Stapler-Session-UUID and injects it into the request context for tool handlers.
// Both "http" and "streamable-http" are accepted by the Claude CLI for --mcp-config.
//
// When the local API token exists (require_local_auth), the config carries an
// Authorization header and is written to a 0600 file whose path is passed instead
// of the JSON, so the token never appears in the process's argv.
func claudeMCPConfigArgs(in Input, mcpURL string) (launchcmd.Flag, launchcmd.Literal) {
	dir, err := config.GetConfigDir()
	if err != nil {
		dir = ""
	}
	token := ""
	if dir != "" {
		token = localtoken.FromConfigDir(dir)
	}
	return claudeMCPConfigArgsWithToken(in, mcpURL, dir, token)
}

// SessionMCPConfig returns the --mcp-config value connecting a headless claude run to mcpURL as
// sessionUUID, with that session's credentials (as a 0600 file path when it carries any).
func SessionMCPConfig(sessionUUID, mcpURL string) string {
	_, value := claudeMCPConfigArgs(Input{SessionUUID: sessionUUID}, mcpURL)
	return string(value)
}

// claudeMCPConfigArgsWithToken adds the session's MCP proof (when a provider is
// wired) to the credentials; see claudeMCPConfigArgsWithCredentials.
func claudeMCPConfigArgsWithToken(in Input, mcpURL, configDir, token string) (launchcmd.Flag, launchcmd.Literal) {
	return claudeMCPConfigArgsWithCredentials(in, mcpURL, configDir, mcpCredentials{Token: token, Proof: mcpProofHeaderValue(in.SessionUUID)})
}

// claudeMCPConfigArgsWithCredentials builds the --mcp-config flag. Secrets
// (the local API token, the session proof) are written only to a 0600 file
// whose path is the argument. The inline fallback never carries a secret: when
// the file cannot be written the session launches without them (its identity
// is then unverified and the five identity-gated tools refuse it, fail closed).
func claudeMCPConfigArgsWithCredentials(in Input, mcpURL, configDir string, creds mcpCredentials) (launchcmd.Flag, launchcmd.Literal) {
	public := map[string]string{"X-Stapler-Session-UUID": in.SessionUUID}
	secret := map[string]string{"X-Stapler-Session-UUID": in.SessionUUID}
	if creds.Token != "" {
		secret["Authorization"] = "Bearer " + creds.Token
	}
	if creds.Proof != "" {
		secret[MCPProofHeader] = creds.Proof
	}
	flag := launchcmd.MustFlag("--mcp-config")
	inline := func() (launchcmd.Flag, launchcmd.Literal) {
		return flag, launchcmd.Literal(marshalMCPServerConfig(mcpURL, public))
	}
	if len(secret) == len(public) {
		return inline()
	}
	if configDir == "" || !ValidMCPSessionUUID(in.SessionUUID) {
		log.Warn("mcp config: no usable config dir for a credential-bearing config; launching without credentials")
		return inline()
	}
	path, err := writeMCPConfigFile(configDir, in.SessionUUID+".json", []byte(marshalMCPServerConfig(mcpURL, secret)))
	if err != nil {
		log.Warn("mcp config: could not write credential-bearing config file; launching without credentials", "err", err)
		return inline()
	}
	return flag, launchcmd.Literal(path)
}

// opencodeMCPEnv returns the OPENCODE_CONFIG assignment for an OpenCode
// launch, or false when no verified credential can be delivered. The proof
// stays in the 0600 proof file; the per-session config references it with
// OpenCode's {file:} substitution and only the config's path is in the
// command (spike S5, Task 0.5e).
func opencodeMCPEnv(in Input) (launchcmd.EnvVar, bool) {
	configDir, err := config.GetConfigDir()
	if err != nil || mcpProofHeaderValue(in.SessionUUID) == "" || !MCPProofFilePresent(configDir, in.SessionUUID) {
		return launchcmd.EnvVar{}, false
	}
	mcpURL := resolveMCPServerURL(in)
	if mcpURL == "" {
		return launchcmd.EnvVar{}, false
	}
	headers := map[string]string{
		"X-Stapler-Session-UUID": in.SessionUUID,
		MCPProofHeader:           "{file:" + MCPProofFilePath(configDir, in.SessionUUID) + "}",
	}
	if token := localtoken.FromConfigDir(configDir); token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	cfg, err := json.Marshal(map[string]any{"mcp": map[string]any{mcpServerName: map[string]any{
		"type": "remote", "url": mcpURL, "enabled": true, "headers": headers,
	}}})
	if err != nil { // unreachable: only strings
		return launchcmd.EnvVar{}, false
	}
	path, err := writeMCPConfigFile(configDir, in.SessionUUID+opencodeConfigName, cfg)
	if err != nil {
		log.Warn("mcp config: could not write OpenCode config; launching without a verified credential", "err", err)
		return launchcmd.EnvVar{}, false
	}
	env, err := launchcmd.NewEnvVar(opencodeConfigEnv, path)
	return env, err == nil
}
