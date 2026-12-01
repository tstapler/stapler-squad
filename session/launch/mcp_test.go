package launch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/pkg/localtoken"
	"github.com/tstapler/stapler-squad/session/launchcmd"
)

const (
	testMCPProof = MCPProofValuePrefix + "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	testMCPURL   = "http://localhost:8543/mcp"
	testToken    = "s3cret-token"
)

func readMCPConfigHeaders(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var cfg struct {
		MCPServers map[string]struct {
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	require.NoError(t, json.Unmarshal(data, &cfg))
	return cfg.MCPServers["stapler-squad"].Headers
}

func requirePerm(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, want, info.Mode().Perm(), path)
}

// mcpArgs flattens the typed flag/value pair back to the strings asserted below.
func mcpArgs(f launchcmd.Flag, v launchcmd.Literal) (string, string) { return f.Name(), string(v) }

func TestClaudeMCPConfigArgs_should_UseFileRoute_When_ProofPresentWithoutToken(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	in := Input{SessionUUID: "uuid-proof"}

	flag, val := mcpArgs(claudeMCPConfigArgsWithCredentials(in, testMCPURL, dir, mcpCredentials{Proof: testMCPProof}))

	require.Equal(t, "--mcp-config", flag)
	assert.NotContains(t, val, testMCPProof, "proof must not reach argv")
	path := strings.Trim(val, "'")
	assert.Equal(t, filepath.Join(dir, "mcp", "uuid-proof.json"), path)
	requirePerm(t, path, 0o600)
	requirePerm(t, filepath.Dir(path), 0o700)
	headers := readMCPConfigHeaders(t, path)
	assert.Equal(t, testMCPProof, headers[MCPProofHeader])
	assert.Equal(t, "uuid-proof", headers["X-Stapler-Session-UUID"])
	assert.NotContains(t, headers, "Authorization")
}

func TestClaudeMCPConfigArgs_should_FailClosed_When_ConfigFileCannotBeWritten(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	// A regular file where the mcp directory must be makes every write fail.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "mcp"), []byte("not a dir"), 0o600))
	in := Input{SessionUUID: "uuid-fail"}

	_, val := mcpArgs(claudeMCPConfigArgsWithCredentials(in, testMCPURL, dir, mcpCredentials{Token: testToken, Proof: testMCPProof}))

	assert.NotContains(t, val, testMCPProof)
	assert.NotContains(t, val, testToken)
	assert.NotContains(t, val, "Authorization")
	assert.NotContains(t, val, MCPProofHeader)
	assert.Contains(t, val, "uuid-fail", "the unauthenticated session UUID header still travels inline")
}

// The session UUID names the config file, so an unsafe one gets no file at all.
func TestClaudeMCPConfigArgs_should_WriteNoFile_When_UUIDIsNotAFileName(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	in := Input{SessionUUID: "../escape"}

	_, val := mcpArgs(claudeMCPConfigArgsWithCredentials(in, testMCPURL, dir, mcpCredentials{Token: testToken}))

	assert.NotContains(t, val, testToken)
	assert.Contains(t, val, testMCPURL, "inline config")
	assert.NoFileExists(t, filepath.Join(dir, "escape.json"))
	assert.NoDirExists(t, filepath.Join(dir, MCPConfigDirName))
}

func TestClaudeMCPConfigArgs_should_OmitProofHeader_When_NoProviderWired(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	in := Input{SessionUUID: "uuid-noprov"}

	_, val := mcpArgs(claudeMCPConfigArgsWithToken(in, testMCPURL, dir, ""))
	assert.NotContains(t, val, MCPProofHeader)

	_, val = mcpArgs(claudeMCPConfigArgsWithToken(in, testMCPURL, dir, testToken))
	assert.NotContains(t, readMCPConfigHeaders(t, strings.Trim(val, "'")), MCPProofHeader)
}

// Without a local token the config stays inline JSON.
func TestClaudeMCPConfigArgs_HTTPFormat(t *testing.T) {
	envtest.NewIsolatedStateDir(t)

	flag, val := mcpArgs(claudeMCPConfigArgs(Input{SessionUUID: "test-uuid-123"}, testMCPURL))

	assert.Equal(t, "--mcp-config", flag)
	assert.JSONEq(t, `{"mcpServers":{"stapler-squad":{"type":"http","url":"`+testMCPURL+`","headers":{"X-Stapler-Session-UUID":"test-uuid-123"}}}}`, val)
}

// With a local API token the config moves to a 0600 file so the token never
// reaches argv; the argument carries only the path.
func TestClaudeMCPConfigArgs_should_KeepTokenOutOfArgv_When_TokenPresent(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	in := Input{SessionUUID: "uuid-tok"}

	_, val := mcpArgs(claudeMCPConfigArgsWithToken(in, testMCPURL, dir, testToken))

	assert.NotContains(t, val, testToken, "token must not reach argv")
	path := strings.Trim(val, "'")
	requirePerm(t, path, 0o600)
	assert.Equal(t, "Bearer "+testToken, readMCPConfigHeaders(t, path)["Authorization"])
}

func TestClaudeMCPConfigArgs_should_ReadTokenFromConfigDir_When_TokenFileExists(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	token, err := localtoken.LoadOrCreate(localtoken.Path(dir))
	require.NoError(t, err)

	_, val := mcpArgs(claudeMCPConfigArgs(Input{SessionUUID: "uuid-disk"}, testMCPURL))

	assert.NotContains(t, val, token)
	assert.Equal(t, "Bearer "+token, readMCPConfigHeaders(t, strings.Trim(val, "'"))["Authorization"])
}

// Not parallel: the proof provider is process-global.
func TestMCPProofHeaderValue_should_NotConsultTheProvider_When_UUIDIsUnsafe(t *testing.T) {
	var asked []string
	SetMCPProofProvider(func(sessionUUID string) (string, bool) {
		asked = append(asked, sessionUUID)
		return testMCPProof, true
	})
	t.Cleanup(func() { SetMCPProofProvider(nil) })

	assert.Empty(t, mcpProofHeaderValue("../escape"))
	assert.Equal(t, testMCPProof, mcpProofHeaderValue("safe-uuid"))
	assert.Equal(t, []string{"safe-uuid"}, asked)

	SetMCPProofProvider(nil)
	assert.Empty(t, mcpProofHeaderValue("safe-uuid"), "a nil provider means no proof")
}

func TestRedactMCPProofs_should_ReplaceOnlyProofValues(t *testing.T) {
	t.Parallel()
	in := "header X-Stapler-Session-Proof: " + testMCPProof + " tail; sha256 " + strings.Repeat("ab", 32)
	got := RedactMCPProofs(in)
	assert.NotContains(t, got, testMCPProof)
	assert.Contains(t, got, "X-Stapler-Session-Proof: [redacted-proof] tail")
	assert.Contains(t, got, strings.Repeat("ab", 32), "plain 64-hex digests are untouched")
}

func TestValidMCPSessionUUID_should_RejectPathTraversal(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "a/b", `a\b`, "..", "x..y"} {
		assert.False(t, ValidMCPSessionUUID(bad), bad)
	}
	assert.True(t, ValidMCPSessionUUID("7c1e0a62-1f4d-4a5b-8f10-0123456789ab"))
}
