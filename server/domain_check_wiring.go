package server

import (
	"os"
	"strings"

	"github.com/tstapler/stapler-squad/server/services/approvals"
	"github.com/tstapler/stapler-squad/server/services/domainage"
)

// DomainAgeCheckEnv opts back in to newly-registered-domain escalation. It is off by
// default: the checker escalates any command whose hosts it cannot parse (heredocs,
// `gh run watch`, `pgrep` loops), which made unrelated commands prompt constantly.
const DomainAgeCheckEnv = "STAPLER_SQUAD_DOMAIN_AGE_CHECK"

func domainAgeCheckEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(DomainAgeCheckEnv))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// wireDomainChecker shares one checker (and RDAP cache) between the approval handler
// and the PreToolUse IPC classifier, or wires neither when the toggle is off; a nil
// checker disables both paths.
func wireDomainChecker(h *approvals.ApprovalHandler, hook *hookIPCState, sessions liveInstanceFinder) {
	if !domainAgeCheckEnabled() {
		return
	}
	checker := domainage.NewDomainAgeChecker(true)
	h.SetDomainChecker(checker)
	hook.setDomainChecker(checker, sessions)
}
