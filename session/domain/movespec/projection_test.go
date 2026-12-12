package movespec

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const goodUUID = "7f3c2a10-1111-4222-8333-944455556666"

func validProjection() InstanceProjection {
	return InstanceProjection{
		SessionUUID: goodUUID,
		Title:       "fix login",
		Branch:      "claudesquad/fix-login",
		ProgramKind: ProgramClaude,
		CreatedAt:   time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC),
	}
}

func TestInstanceProjection_should_ExposeNoCommandOrHostLocalField_When_FieldsEnumerated(t *testing.T) {
	t.Parallel()
	forbidden := map[string]bool{
		"Program": true, "LaunchCommand": true, "Path": true, "ExistingWorktree": true, "TmuxPrefix": true,
		"TmuxTitle": true, "TymuxSessionID": true, "Backend": true, "MCPServerURL": true, "HistoryFilePath": true,
		"ClonedRepoPath": true, "MainRepoPath": true, "WorkflowID": true, "ProjectID": true, "AutoYes": true,
		"AutoApprove": true, "AutonomousMode": true, "WorkingDir": true, "WorktreePath": true, "RepoPath": true,
	}
	typ := reflect.TypeOf(InstanceProjection{})
	for i := 0; i < typ.NumField(); i++ {
		require.Falsef(t, forbidden[typ.Field(i).Name], "InstanceProjection must not carry %s", typ.Field(i).Name)
	}
}

func TestDecodeProjection_should_RejectUnknownField_When_ExtraKeyPresent(t *testing.T) {
	t.Parallel()
	raw := `{"session_uuid":"` + goodUUID + `","title":"a","branch":"b","program_kind":"claude","extra":1,"created_at":"2026-12-10T10:00:00Z"}`
	_, err := DecodeProjection([]byte(raw))
	require.ErrorIs(t, err, ErrInvalidProjection)
	require.Contains(t, err.Error(), `unknown field "extra"`)
}

func TestDecodeProjection_should_RejectHostLocalKeys_When_BundleSmugglesCommand(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"program", "launch_command", "path", "existing_worktree", "auto_yes", "mcp_server_url"} {
		raw := `{"session_uuid":"` + goodUUID + `","title":"a","branch":"b","program_kind":"claude","` + key + `":"x","created_at":"2026-12-10T10:00:00Z"}`
		_, err := DecodeProjection([]byte(raw))
		require.ErrorIs(t, err, ErrInvalidProjection, key)
	}
}

func TestValidate_should_ReturnInvalidTitle_When_TitleHasNewlineOrIsBlank(t *testing.T) {
	t.Parallel()
	for _, title := range []string{"a\nb", "a\x00b", "   ", "", strings.Repeat("x", 201)} {
		p := validProjection()
		p.Title = title
		require.ErrorIs(t, p.Validate(), ErrInvalidTitle, "%q", title)
	}
}

func TestValidate_should_RejectUnsafeBranch_When_NameBreaksCheckRefFormat(t *testing.T) {
	t.Parallel()
	for _, b := range []string{"", "-rf", "a..b", "a b", "a~b", "a^b", "a:b", "a?b", "a*b", "a[b", "a\\b", "/a", "a/", "a//b", "a.", "a/.hidden", "a.lock", "a/b.lock/c", "@", "a@{b", "a\nb"} {
		require.ErrorIs(t, ValidateBranchName(b), ErrInvalidBranch, "%q", b)
	}
	for _, b := range []string{"main", "claudesquad/fix-login", "feature/a.b-c_d", "v1.2.3"} {
		require.NoError(t, ValidateBranchName(b), b)
	}
}

func TestValidate_should_RejectBadFields_When_AnyFieldIsOutsideItsAllowList(t *testing.T) {
	t.Parallel()
	cases := map[string]func(*InstanceProjection){
		"kind":     func(p *InstanceProjection) { p.ProgramKind = "bash -c evil" },
		"type":     func(p *InstanceProjection) { p.SessionType = "weird" },
		"sha":      func(p *InstanceProjection) { p.BaseCommitSHA = "nothex" },
		"conv":     func(p *InstanceProjection) { p.ClaudeConversationID = "../x" },
		"tag":      func(p *InstanceProjection) { p.Tags = []string{"ok", "bad\ntag"} },
		"tags":     func(p *InstanceProjection) { p.Tags = make([]string, 33) },
		"prurl":    func(p *InstanceProjection) { p.PullRequestURLs = []string{"file:///etc/passwd"} },
		"category": func(p *InstanceProjection) { p.Category = "a\nb" },
		"note":     func(p *InstanceProjection) { p.Note = strings.Repeat("n", 9<<10) },
		"owner":    func(p *InstanceProjection) { p.GitHubOwner = "a\x00" },
	}
	for name, mutate := range cases {
		p := validProjection()
		mutate(&p)
		require.ErrorIs(t, p.Validate(), ErrInvalidProjection, name)
	}
}

func TestValidate_should_ReturnInvalidSessionUUID_When_UUIDIsTraversal(t *testing.T) {
	t.Parallel()
	p := validProjection()
	p.SessionUUID = "../../x"
	require.ErrorIs(t, p.Validate(), ErrInvalidSessionUUID)
}

func TestProjection_should_RoundTrip_When_FieldsAreValid(t *testing.T) {
	t.Parallel()
	p := validProjection()
	p.Prompt = "line one\nline two"
	p.Tags = []string{"a", "b"}
	p.PullRequestURLs = []string{"https://example.com/o/r/pull/1"}
	p.ClaudeConversationID = goodUUID
	raw, err := p.Encode()
	require.NoError(t, err)
	got, err := DecodeProjection(raw)
	require.NoError(t, err)
	require.Equal(t, p, got)
}

func TestDecodeProjection_should_RejectTrailingDataAndOversize(t *testing.T) {
	t.Parallel()
	raw, err := validProjection().Encode()
	require.NoError(t, err)
	_, err = DecodeProjection(append(raw, []byte(` {"x":1}`)...))
	require.ErrorIs(t, err, ErrInvalidProjection)
	_, err = DecodeProjection(make([]byte, MaxProjectionBytes+1))
	require.ErrorIs(t, err, ErrInvalidProjection)
}

func TestProgramKind_should_RefuseUnsupported_When_NotMovable(t *testing.T) {
	t.Parallel()
	require.NoError(t, ProgramClaude.RequireMovable())
	require.ErrorIs(t, ProgramUnsupported.RequireMovable(), ErrUnsupportedProgram)
	require.ErrorIs(t, ProgramKind("nope").RequireMovable(), ErrUnsupportedProgram)
	require.True(t, ProgramClaude.CarriesClaudeTranscript())
	require.False(t, ProgramPi.CarriesClaudeTranscript())
}
