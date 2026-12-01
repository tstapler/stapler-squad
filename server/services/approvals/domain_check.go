package approvals

import (
	"context"
	"fmt"
	"sync"
	"time"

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
	if domain == domainage.Unverified {
		return domainResult("The hosts this command contacts could not be determined from its text; confirm it before allowing.")
	}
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

const (
	// maxCheckedDomains bounds the lookups one command can start; the rest are unverified.
	maxCheckedDomains = 8
)

// domainBudget bounds the whole domain phase of one request, well under the hook timeout.
const domainBudget = 10 * time.Second

// checkDomains looks the command's domains up, waiting for RDAP. Interactive sessions
// look them up together within domainBudget and treat failures as unverified; others
// extract as before, one at a time, and ignore failed lookups.
func checkDomains(ctx context.Context, checker *domainage.DomainAgeChecker, command string, interactive bool) domainFindings {
	if checker == nil || command == "" {
		return domainFindings{}
	}
	if interactive {
		return checkDomainsTogether(ctx, checker, domainage.ExtractDomainsFromCommand(command), domainBudget)
	}
	var found domainFindings
	for _, domain := range domainage.ExtractDomainsLegacy(command) {
		isNew, err := checker.IsNewlyRegistered(ctx, domain)
		if err != nil {
			log.Warn("[ApprovalHandler] domain age check error", "domain", domain, "err", err)
			continue
		}
		if isNew {
			found.newDomain = domain
			break
		}
	}
	return found
}

// checkDomainsTogether starts every lookup at once; the checker lets only a few run
// at a time, and anything unfinished at budget counts as unverified.
func checkDomainsTogether(ctx context.Context, checker *domainage.DomainAgeChecker, domains []string, budget time.Duration) domainFindings {
	var found domainFindings
	if len(domains) > maxCheckedDomains {
		found.unverified = domains[maxCheckedDomains]
		domains = domains[:maxCheckedDomains]
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	type outcome struct {
		isNew bool
		err   error
	}
	outcomes := make([]outcome, len(domains))
	var wg sync.WaitGroup
	for i, domain := range domains {
		wg.Go(func() {
			outcomes[i].isNew, outcomes[i].err = checker.IsNewlyRegistered(ctx, domain)
		})
	}
	wg.Wait()
	for i, o := range outcomes {
		switch {
		case o.err != nil:
			log.Warn("[ApprovalHandler] domain age check error", "domain", domains[i], "err", o.err)
			found.unverified = domains[i]
		case o.isNew && found.newDomain == "":
			found.newDomain = domains[i]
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
