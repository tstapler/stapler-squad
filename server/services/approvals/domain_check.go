package approvals

import (
	"context"
	"fmt"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/domainage"
	"github.com/tstapler/stapler-squad/session/instance"
)

// domainFindings is what the age check says about the domains a command names. A
// request with either field set must not be allowed without a person.
type domainFindings struct {
	newDomain  string // registered within the threshold
	unverified string // age could not be determined
}

// newDomainResult is the escalation for a recently registered domain.
func newDomainResult(checker *domainage.DomainAgeChecker, domain string) classifier.ClassificationResult {
	threshDays := int(checker.NewDomainThreshold().Hours() / 24)
	return domainResult(fmt.Sprintf("Domain %q was registered within the last %d days — possible phishing or supply-chain risk.", domain, threshDays))
}

func unverifiedDomainResult(domain string) classifier.ClassificationResult {
	return domainResult(fmt.Sprintf("The registration age of domain %q could not be verified; confirm it before allowing.", domain))
}

func domainResult(reason string) classifier.ClassificationResult {
	return classifier.ClassificationResult{
		Decision:  classifier.Escalate,
		RiskLevel: classifier.RiskHigh,
		RuleID:    classifier.RuleIDNewDomainCheck,
		RuleName:  "New Domain Check",
		Reason:    reason,
	}
}

// interactiveSession reports whether id names a live Stapler Squad session running
// Claude's TUI rather than "-p". A prompt nobody can answer is a denial there, so
// every other caller keeps the earlier domain handling.
func interactiveSession(finder liveSessionFinder, id string) bool {
	if finder == nil || id == "" {
		return false
	}
	inst := finder.FindLiveInstance(id)
	return inst != nil && !instance.IsOneShot(inst) && !inst.Snapshot().OneShot
}

// checkDomains looks every domain up, waiting for RDAP; it stops at the first new
// one. When not interactive it extracts as before and ignores failed lookups.
func checkDomains(ctx context.Context, checker *domainage.DomainAgeChecker, command string, interactive bool) domainFindings {
	var found domainFindings
	if checker == nil || command == "" {
		return found
	}
	extract := domainage.ExtractDomainsLegacy
	if interactive {
		extract = domainage.ExtractDomainsFromCommand
	}
	for _, domain := range extract(command) {
		isNew, err := checker.IsNewlyRegistered(ctx, domain)
		if err != nil {
			log.Warn("[ApprovalHandler] domain age check error", "domain", domain, "err", err)
			if interactive {
				found.unverified = domain
			}
			continue
		}
		if isNew {
			found.newDomain = domain
			break
		}
	}
	return found
}

// cachedDomainEscalation never waits on the network: a domain without a cached
// answer is escalated while its lookup runs in the background.
func cachedDomainEscalation(checker *domainage.DomainAgeChecker, command string) (classifier.ClassificationResult, bool) {
	var unverified string
	for _, domain := range domainage.ExtractDomainsFromCommand(command) {
		isNew, known := checker.Cached(domain)
		switch {
		case isNew:
			return newDomainResult(checker, domain), true
		case !known:
			checker.Prefetch(domain)
			unverified = domain
		}
	}
	if unverified == "" {
		return classifier.ClassificationResult{}, false
	}
	return unverifiedDomainResult(unverified), true
}
