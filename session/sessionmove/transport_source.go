package sessionmove

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// stepTransportRequest records the transports the operator asked for, so a move re-driven after
// a restart (which carries no StartOptions) keeps the same candidates.
const stepTransportRequest = "transport_request"

// failedStageCleanupBudget bounds the best-effort cleanup of a transport whose Stage failed.
const failedStageCleanupBudget = 10 * time.Second

// CodeTransportUnstageFailed is the warning code for a failed transport whose cleanup also
// failed; final cleanup retries it.
const CodeTransportUnstageFailed = "code_transport_unstage_failed"

// CodeTransportFallback is the warning code for a transport that failed and was replaced.
const CodeTransportFallback = "code_transport_fallback"

func (s *Service) recordTransportRequest(ctx context.Context, id movespec.MoveID, names []string) error {
	_, err := s.recordOnce(ctx, id, stepTransportRequest, func() ([]byte, error) { return json.Marshal(names) })
	return err
}

// requestedNames returns the candidates recorded at StartMove; a move with no record (started
// by an older binary) uses origin only.
func (s *Service) requestedNames(ctx context.Context, id movespec.MoveID) ([]string, error) {
	step, found, err := s.Store.GetStep(ctx, id, stepTransportRequest)
	if err != nil {
		return nil, err
	}
	if !found {
		return []string{TransportOrigin}, nil
	}
	var names []string
	if err := json.Unmarshal(step.Body, &names); err != nil {
		return nil, err
	}
	return names, nil
}

// planTransports keeps the candidates both ends can use, in order. A candidate the target did not
// offer is unusable, except origin, which an older target never reports.
func (s *Service) planTransports(ctx context.Context, names []string, offers []TransportOffer) (transportPlan, error) {
	plan := transportPlan{Rejected: map[string]string{}}
	for _, name := range names {
		offer, ok := offerByName(offers, name)
		if !ok && name == TransportOrigin {
			offer, ok = TransportOffer{Name: name, Available: true}, true
		}
		switch {
		case !ok:
			plan.Rejected[name] = "the target did not offer it"
			continue
		case !offer.Available:
			plan.Rejected[name] = "target: " + nonEmpty(offer.Reason, "unavailable")
			continue
		}
		t, known := s.transport(name)
		if !known {
			plan.Rejected[name] = "not registered on this host"
			continue
		}
		if err := t.Usable(ctx, offer); err != nil {
			plan.Rejected[name] = "source: " + err.Error()
			continue
		}
		plan.Usable = append(plan.Usable, offer)
	}
	if len(plan.Usable) == 0 {
		return plan, errors.New(rejectedSummary(plan.Rejected))
	}
	return plan, nil
}

func rejectedSummary(rejected map[string]string) string {
	parts := make([]string, 0, len(rejected))
	for name, why := range rejected {
		parts = append(parts, name+": "+why)
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}

func nonEmpty(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

func hasCheck(checks []Check, id string) bool {
	for _, c := range checks {
		if c.ID == id {
			return true
		}
	}
	return false
}

func (s *Service) loadPlan(ctx context.Context, id movespec.MoveID) (transportPlan, error) {
	step, found, err := s.Store.GetStep(ctx, id, stepTransportPlan)
	if err != nil {
		return transportPlan{}, err
	}
	if !found {
		return transportPlan{Usable: []TransportOffer{{Name: TransportOrigin, Available: true}}}, nil
	}
	var plan transportPlan
	return plan, json.Unmarshal(step.Body, &plan)
}

// ensureStaged stages the code once, trying the planned transports in order, and records which
// one carried it. A transport that fails is cleaned up best-effort and reported as a warning
// before the next is tried; when every transport fails the errors are joined.
func (s *Service) ensureStaged(ctx context.Context, rec movespec.MoveRecord, q quiesceRecord) (chosenTransport, error) {
	body, err := s.recordOnce(ctx, rec.ID, stepTransport, func() ([]byte, error) {
		plan, err := s.loadPlan(ctx, rec.ID)
		if err != nil {
			return nil, err
		}
		var errs []error
		var tried []string
		for i, offer := range plan.Usable {
			t, ok := s.transport(offer.Name)
			if !ok {
				errs = append(errs, fmt.Errorf("%s: not registered", offer.Name))
				continue
			}
			res, err := t.Stage(ctx, StageInput{MoveID: rec.ID, SessionUUID: rec.SessionUUID, Tip: q.TipSHA, Offer: offer, PackOut: s.packPath(rec.ID)})
			if err == nil {
				return json.Marshal(chosenTransport{Name: offer.Name, PackInBundle: res.PackInBundle, Tried: tried})
			}
			errs = append(errs, fmt.Errorf("%s: %w", offer.Name, err))
			tried = append(tried, offer.Name)
			s.discardFailedStage(ctx, rec.ID, offer.Name, t)
			if i+1 < len(plan.Usable) && s.OnWarning != nil {
				s.OnWarning(MoveWarning{MoveID: rec.ID, Code: CodeTransportFallback, Detail: fmt.Sprintf("%s failed (%v); trying %s", offer.Name, err, plan.Usable[i+1].Name)})
			}
		}
		return nil, fmt.Errorf("publish move code: %w", errors.Join(errs...))
	})
	if err != nil {
		return chosenTransport{}, err
	}
	var ct chosenTransport
	return ct, json.Unmarshal(body, &ct)
}

func (s *Service) discardFailedStage(ctx context.Context, id movespec.MoveID, name string, t CodeTransport) {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), failedStageCleanupBudget)
	defer cancel()
	if err := t.Unstage(cctx, id); err != nil && s.OnWarning != nil {
		s.OnWarning(MoveWarning{MoveID: id, Code: CodeTransportUnstageFailed, Detail: fmt.Sprintf("cleaning up failed %s staging: %v", name, err)})
	}
}

// chosen returns the recorded transport; found is false when staging never completed.
func (s *Service) chosen(ctx context.Context, id movespec.MoveID) (chosenTransport, bool) {
	step, found, err := s.Store.GetStep(ctx, id, stepTransport)
	if err != nil || !found {
		return chosenTransport{Name: TransportOrigin}, false
	}
	var ct chosenTransport
	if json.Unmarshal(step.Body, &ct) != nil || ct.Name == "" {
		return chosenTransport{Name: TransportOrigin}, false
	}
	return ct, true
}

func (s *Service) loadChosen(ctx context.Context, id movespec.MoveID) chosenTransport {
	ct, _ := s.chosen(ctx, id)
	return ct
}

// unstage removes what the move's transports left behind: the chosen one and every earlier
// candidate that failed. A move whose staging was never recorded is treated as origin, which is
// what every move was before transports existed.
func (s *Service) unstage(ctx context.Context, id movespec.MoveID) error {
	ct, _ := s.chosen(ctx, id)
	var errs []error
	for _, name := range append([]string{ct.Name}, ct.Tried...) {
		t, ok := s.transport(name)
		if !ok {
			errs = append(errs, fmt.Errorf("%w: %q", ErrUnknownTransport, name))
			continue
		}
		if err := t.Unstage(ctx, id); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}
