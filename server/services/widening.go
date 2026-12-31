package services

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/sessiondefaults"
)

// modelSuffixRE is the one argument a registered program may carry: what
// session.ResolveExecutorProgram appends for a workflow's model.
var modelSuffixRE = regexp.MustCompile(`^ --model [A-Za-z0-9][A-Za-z0-9._:\[\]-]*( --effort [a-z]+)?$`)

// isRegisteredAgentProgram accepts the empty (default) program, the built-in agents and
// owner-saved programs. A shell or a free-form command line is not one.
func isRegisteredAgentProgram(program string) bool {
	name, rest := program, ""
	if i := strings.IndexByte(program, ' '); i >= 0 {
		name, rest = program[:i], program[i:]
	}
	if rest != "" && !modelSuffixRE.MatchString(rest) {
		return false
	}
	if name == "" {
		return rest == ""
	}
	matches := func(p config.ProgramConfig) bool { return p.ID == name || p.Command == name }
	if name != "bash" && slices.ContainsFunc(sessiondefaults.BuiltInPrograms(), matches) {
		return true
	}
	return slices.ContainsFunc(config.LoadConfig().SessionDefaults.Programs, func(p config.ProgramConfig) bool {
		return p.ID == program || p.Command == program
	})
}

// createWidens reports whether a session request asks for more than a plain agent session.
func createWidens(m *sessionv1.CreateSessionRequest) bool {
	return m.GetAutoApprove() || m.GetAutoYes() ||
		!slices.Contains([]string{"", "default", "plan"}, m.GetPermissionMode()) ||
		m.GetCliFlags() != "" || len(m.GetExtraArgs()) > 0 || len(m.GetEnvVars()) > 0 ||
		m.GetAllowedTools() != "" || !isRegisteredAgentProgram(m.GetProgram())
}

func (s *SessionService) authorizeCreate(ctx context.Context, m *sessionv1.CreateSessionRequest) error {
	if !createWidens(m) {
		return nil
	}
	return s.requireOwnerToLoosen(ctx, "create a session with extra permissions")
}

// authorizeUpdate covers the two UpdateSession fields that change how a session is launched.
func (s *SessionService) authorizeUpdate(ctx context.Context, m *sessionv1.UpdateSessionRequest, autoApproved bool, program string) error {
	approves := m.AutoApprove != nil && m.GetAutoApprove() && !autoApproved
	switches := m.Program != nil && m.GetProgram() != program && !isRegisteredAgentProgram(m.GetProgram())
	if !approves && !switches {
		return nil
	}
	return s.requireOwnerToLoosen(ctx, "give a session extra permissions")
}
