package movespec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Projection field caps. They bound what a peer can make the target store.
const (
	MaxProjectionBytes = 1 << 20
	maxTitleRunes      = 200
	maxBranchBytes     = 255
	maxCategoryRunes   = 64
	maxNoteBytes       = 8 << 10
	maxPromptBytes     = 64 << 10
	maxTags            = 32
	maxTagRunes        = 64
	maxPRURLs          = 16
	maxURLBytes        = 512
	maxIdentRunes      = 100
	shaHexLen          = 40
)

// InstanceProjection is the only record shape a bundle carries. It is an allow-list
// of data-only fields derived from the session record; host-local and executable
// fields (program text, paths, tmux names, backend, MCP URL, privilege flags) are
// absent by construction and recomputed on the target. A reflection test fails if
// one is added.
type InstanceProjection struct {
	SessionUUID          SessionUUID `json:"session_uuid"`
	Title                string      `json:"title"`
	Branch               string      `json:"branch"`
	BaseCommitSHA        string      `json:"base_commit_sha,omitempty"`
	Category             string      `json:"category,omitempty"`
	Note                 string      `json:"note,omitempty"`
	Prompt               string      `json:"prompt,omitempty"`
	Tags                 []string    `json:"tags,omitempty"`
	SessionType          string      `json:"session_type,omitempty"`
	ProgramKind          ProgramKind `json:"program_kind"`
	ClaudeConversationID string      `json:"claude_conversation_id,omitempty"`
	GitHubOwner          string      `json:"github_owner,omitempty"`
	GitHubRepo           string      `json:"github_repo,omitempty"`
	GitHubHost           string      `json:"github_host,omitempty"`
	PullRequestURLs      []string    `json:"pull_request_urls,omitempty"`
	IsExpanded           bool        `json:"is_expanded,omitempty"`
	CreatedAt            time.Time   `json:"created_at"`
}

// allowedSessionTypes mirrors domain.SessionType values; "" is the default type.
var allowedSessionTypes = map[string]bool{
	"": true, "directory": true, "new_worktree": true, "existing_worktree": true,
	"new_project": true, "one_off": true,
}

// DecodeProjection strictly decodes and validates a projection: unknown fields,
// trailing data and oversize input are rejected.
func DecodeProjection(raw []byte) (InstanceProjection, error) {
	var p InstanceProjection
	if len(raw) > MaxProjectionBytes {
		return p, fmt.Errorf("%w: %d bytes exceeds cap", ErrInvalidProjection, len(raw))
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return InstanceProjection{}, fmt.Errorf("%w: %v", ErrInvalidProjection, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return InstanceProjection{}, fmt.Errorf("%w: trailing data", ErrInvalidProjection)
	}
	if err := p.Validate(); err != nil {
		return InstanceProjection{}, err
	}
	return p, nil
}

// Encode marshals a validated projection.
func (p InstanceProjection) Encode() ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(p)
}

// Validate checks every field against its allow-list or cap.
func (p InstanceProjection) Validate() error {
	if _, err := ParseSessionUUID(p.SessionUUID.String()); err != nil {
		return err
	}
	if err := validateTitle(p.Title); err != nil {
		return err
	}
	if err := ValidateBranchName(p.Branch); err != nil {
		return err
	}
	if p.BaseCommitSHA != "" && !isHexSHA(p.BaseCommitSHA) {
		return fmt.Errorf("%w: base commit sha", ErrInvalidProjection)
	}
	if !p.ProgramKind.Valid() {
		return fmt.Errorf("%w: program kind %q", ErrInvalidProjection, p.ProgramKind)
	}
	if !allowedSessionTypes[p.SessionType] {
		return fmt.Errorf("%w: session type %q", ErrInvalidProjection, p.SessionType)
	}
	if p.ClaudeConversationID != "" {
		if _, err := ParseSessionUUID(p.ClaudeConversationID); err != nil {
			return fmt.Errorf("%w: conversation id", ErrInvalidProjection)
		}
	}
	return p.validateFreeText()
}

func (p InstanceProjection) validateFreeText() error {
	if err := textField("category", p.Category, maxCategoryRunes*utf8.UTFMax, false); err != nil {
		return err
	}
	if err := textField("note", p.Note, maxNoteBytes, true); err != nil {
		return err
	}
	if err := textField("prompt", p.Prompt, maxPromptBytes, true); err != nil {
		return err
	}
	for _, ident := range []string{p.GitHubOwner, p.GitHubRepo, p.GitHubHost} {
		if utf8.RuneCountInString(ident) > maxIdentRunes || hasControl(ident, false) {
			return fmt.Errorf("%w: github identity", ErrInvalidProjection)
		}
	}
	if len(p.Tags) > maxTags {
		return fmt.Errorf("%w: too many tags", ErrInvalidProjection)
	}
	for _, t := range p.Tags {
		if t == "" || utf8.RuneCountInString(t) > maxTagRunes || hasControl(t, false) {
			return fmt.Errorf("%w: tag", ErrInvalidProjection)
		}
	}
	if len(p.PullRequestURLs) > maxPRURLs {
		return fmt.Errorf("%w: too many pull request urls", ErrInvalidProjection)
	}
	for _, u := range p.PullRequestURLs {
		if len(u) > maxURLBytes || hasControl(u, false) || !(strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")) {
			return fmt.Errorf("%w: pull request url", ErrInvalidProjection)
		}
	}
	return nil
}

func textField(name, v string, maxBytes int, allowNewlines bool) error {
	if len(v) > maxBytes || !utf8.ValidString(v) || hasControl(v, allowNewlines) {
		return fmt.Errorf("%w: %s", ErrInvalidProjection, name)
	}
	return nil
}

// hasControl reports whether s has a control character; newline and tab are
// tolerated only when allowWhitespace is set (free-text fields).
func hasControl(s string, allowWhitespace bool) bool {
	for _, r := range s {
		if allowWhitespace && (r == '\n' || r == '\t' || r == '\r') {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func validateTitle(t string) error {
	if strings.TrimSpace(t) == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > maxTitleRunes || hasControl(t, false) {
		return ErrInvalidTitle
	}
	return nil
}

func isHexSHA(s string) bool {
	if len(s) != shaHexLen && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// ValidateBranchName applies git check-ref-format rules for a branch name, and
// refuses a leading dash so the name can never be read as an option.
func ValidateBranchName(b string) error {
	if b == "" || len(b) > maxBranchBytes || !utf8.ValidString(b) {
		return fmt.Errorf("%w: length or encoding", ErrInvalidBranch)
	}
	if b == "@" || strings.HasPrefix(b, "-") || strings.HasPrefix(b, "/") || strings.HasSuffix(b, "/") ||
		strings.HasSuffix(b, ".") || strings.Contains(b, "..") || strings.Contains(b, "//") || strings.Contains(b, "@{") {
		return fmt.Errorf("%w: %q", ErrInvalidBranch, b)
	}
	for _, r := range b {
		if unicode.IsControl(r) || r == ' ' || strings.ContainsRune("~^:?*[\\", r) {
			return fmt.Errorf("%w: character %q", ErrInvalidBranch, r)
		}
	}
	for _, comp := range strings.Split(b, "/") {
		if strings.HasPrefix(comp, ".") || strings.HasSuffix(comp, ".lock") {
			return fmt.Errorf("%w: component %q", ErrInvalidBranch, comp)
		}
	}
	return nil
}
