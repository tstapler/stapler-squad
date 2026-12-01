package approvals

import (
	"context"
	"fmt"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/domainage"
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

// checkDomains looks every domain up, waiting for RDAP; it stops at the first new one.
func checkDomains(ctx context.Context, checker *domainage.DomainAgeChecker, command string) domainFindings {
	var found domainFindings
	if checker == nil || command == "" {
		return found
	}
	for _, domain := range domainage.ExtractDomainsFromCommand(command) {
		isNew, err := checker.IsNewlyRegistered(ctx, domain)
		if err != nil {
			log.Warn("[ApprovalHandler] domain age check error", "domain", domain, "err", err)
			found.unverified = domain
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
