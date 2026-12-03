package importer

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/registry"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// commitMu serializes the collision-check-then-create critical section in
// CommitImportExternalSession (CheckPathNotAlreadyManaged followed by
// CreateManagedInstance) across concurrent commit calls for the same
// process. Without this, two concurrent commits for the same path can both
// pass the collision check before either has persisted its Instance,
// resulting in two managed Instances for one path.
var commitMu sync.Mutex

// ErrTmuxSessionNotFound is returned when a candidate names a tmux session
// that is no longer present on the tmux server at commit time. The
// candidate's TmuxSession is later reused verbatim to run "tmux
// kill-session -t <name>", so it must be validated against a real,
// currently-existing session rather than trusted as client-supplied data.
var ErrTmuxSessionNotFound = errors.New("commit import: candidate's tmux session no longer exists")

// ErrCorrelationDrifted is returned when a fresh CorrelateCandidate result
// (re-run at commit time) disagrees with the CorrelationResult the caller
// echoed back from PreviewImportExternalSession (Task 1.2.1f). Something
// about the candidate's history file(s) changed between preview and
// commit (e.g. a new conversation started, an ambiguous set resolved to a
// single file). Callers must map this onto connect.CodeFailedPrecondition
// and ask the client to re-preview.
var ErrCorrelationDrifted = errors.New("import commit: correlation result changed since preview -- please re-preview")

// ErrDisambiguationChoiceInvalid is returned when disambiguation_choice is
// non-empty but does not name one of the FRESH correlation result's
// Candidates by ConversationUUID. Deliberately re-validated against the
// fresh result, never the caller-supplied expected_correlation, so a
// disambiguation choice can never be replayed against a stale candidate
// set.
var ErrDisambiguationChoiceInvalid = errors.New("import commit: disambiguation_choice does not match any candidate in the fresh correlation result")

// ErrAmbiguousWithoutChoice is returned when the fresh correlation result is
// Ambiguous but the caller supplied no disambiguation_choice.
var ErrAmbiguousWithoutChoice = errors.New("import commit: correlation is ambiguous and no disambiguation_choice was supplied")

// CommitImportParams holds everything CommitImportExternalSession needs to
// persist a managed Instance for an external candidate, start it resumed,
// and suspend the original process.
type CommitImportParams struct {
	Detector     *claudeproc.HistoryFileDetector
	Storage      session.InstanceStore
	Registry     *registry.Registry
	Linker       *HistoryLinker
	Suspended    *SuspendedProcessStore
	AliveChecker AliveChecker
	TmuxQuerier  tmux.SocketQuerier

	Candidate            ExternalSessionCandidate
	ExpectedCorrelation  CorrelationResult
	DisambiguationChoice string
	OriginalPID          int32
	OriginalCreateTimeMs int64

	// TmuxServerSocket, when non-empty, isolates the committed instance's
	// tmux server via the -L flag (see InstanceOptions.TmuxServerSocket).
	// Empty (the production default) uses the shared default tmux server.
	// Tests that exercise the real Start() path should set this to a unique
	// per-test socket (matching instance_cold_restore_test.go's
	// coldRestoreSocket pattern) to avoid contending with every other test's
	// tmux operations on the single shared server under parallel CI load.
	TmuxServerSocket string
}

// CommitImportResult is the domain-level outcome of a successful commit.
type CommitImportResult struct {
	Instance *instance.Instance
	// FreshCreateTimeMs is the caller-supplied OriginalCreateTimeMs, echoed
	// back for the caller to mint a fresh PIDIdentity in the RPC response
	// (per import.proto's doc comment on
	// CommitImportExternalSessionResponse.pid_identity). Trustworthy because
	// startAndSuspend re-verifies OriginalPID/OriginalCreateTimeMs against
	// the live process (via AliveChecker) immediately before suspending it
	// -- it is not a fresh OS re-read taken at this point.
	FreshCreateTimeMs int64
}

// CommitImportExternalSession re-runs correlation fresh (never trusting the
// caller-supplied ExpectedCorrelation), resolves the conversation UUID to
// resume, persists a managed Instance, registers it with HistoryLinker,
// starts it resumed, and finally suspends the original process -- in that
// order, so the original process only stops writing once the resumed
// session is confirmed up and running.
//
// On any failure after the Instance has been persisted, the Instance is
// compensating-deleted before returning (Story 1.2.3) so no partial/orphan
// row is left behind. On any failure before suspension, the original
// process is never touched.
func CommitImportExternalSession(ctx context.Context, params CommitImportParams) (CommitImportResult, error) {
	if params.Storage == nil {
		return CommitImportResult{}, fmt.Errorf("commit import: Storage is required")
	}
	if params.Detector == nil {
		return CommitImportResult{}, fmt.Errorf("commit import: Detector is required")
	}

	fresh, err := CorrelateCandidate(params.Detector, params.Candidate)
	if err != nil {
		return CommitImportResult{}, fmt.Errorf("commit import: correlation failed: %w", err)
	}

	resumeUUID, err := resolveResumeUUID(fresh, params.ExpectedCorrelation, params.DisambiguationChoice)
	if err != nil {
		return CommitImportResult{}, err
	}

	if params.Candidate.TmuxSession != "" {
		if params.TmuxQuerier == nil {
			return CommitImportResult{}, fmt.Errorf("commit import: TmuxQuerier is required when candidate names a tmux session")
		}
		liveSessions, err := params.TmuxQuerier.ListSessions(params.Candidate.SocketPath)
		if err != nil {
			return CommitImportResult{}, fmt.Errorf("commit import: failed to list tmux sessions: %w", err)
		}
		if !liveSessions[params.Candidate.TmuxSession] {
			return CommitImportResult{}, ErrTmuxSessionNotFound
		}
	}

	commitMu.Lock()
	instance, err := func() (*instance.Instance, error) {
		defer commitMu.Unlock()

		if err := CheckPathNotAlreadyManaged(params.Candidate.Path, params.Storage); err != nil {
			return nil, err
		}

		title := importInstanceTitle(params.Candidate)
		cfg := config.LoadConfig()
		return CreateManagedInstance(ctx, CreateManagedInstanceParams{
			Options: instance.InstanceOptions{
				Title:            title,
				Path:             params.Candidate.Path,
				Program:          params.Candidate.Program,
				SessionType:      domain.SessionTypeDirectory,
				TmuxServerSocket: params.TmuxServerSocket,
				// Backend consults the session-name override map
				// (tymux-bundled-integration Epic 4.4.3) so a canary override
				// applies through this restore-from-state path too; there's no
				// per-request override concept here.
				Backend: proccontract.ResolveSessionBackendForTitle(cfg, title, ""),
			},
			Storage:  params.Storage,
			Registry: params.Registry,
			ResumeID: resumeUUID,
		})
	}()
	if err != nil {
		return CommitImportResult{}, fmt.Errorf("commit import: %w", err)
	}

	// From here on, any failure must compensating-delete the persisted
	// Instance (Story 1.2.3) before returning.
	if err := startAndSuspend(ctx, params, instance); err != nil {
		if delErr := params.Storage.DeleteInstance(instance.Title); delErr != nil {
			return CommitImportResult{}, fmt.Errorf("%w (compensating delete also failed: %v)", err, delErr)
		}
		return CommitImportResult{}, err
	}

	if params.Linker != nil {
		params.Linker.AddInstance(instance)
	}

	freshCreateTimeMs := params.OriginalCreateTimeMs

	return CommitImportResult{Instance: instance, FreshCreateTimeMs: freshCreateTimeMs}, nil
}

// resolveResumeUUID re-validates the fresh correlation result and returns
// the conversation UUID to resume, implementing both the correlation-drift
// guard (Task 1.2.1f) and the disambiguation double-check (Task 1.2.1b).
func resolveResumeUUID(fresh, expected CorrelationResult, disambiguationChoice string) (string, error) {
	if fresh.Kind != expected.Kind {
		return "", ErrCorrelationDrifted
	}

	switch fresh.Kind {
	case CorrelationNotFound:
		return "", nil
	case CorrelationResolved:
		if fresh.UUID != expected.UUID {
			return "", ErrCorrelationDrifted
		}
		if disambiguationChoice != "" {
			return "", fmt.Errorf("commit import: disambiguation_choice must be empty when correlation is resolved")
		}
		return fresh.UUID, nil
	case CorrelationAmbiguous:
		if disambiguationChoice == "" {
			return "", ErrAmbiguousWithoutChoice
		}
		for _, c := range fresh.Candidates {
			if c.ConversationUUID == disambiguationChoice {
				return disambiguationChoice, nil
			}
		}
		return "", ErrDisambiguationChoiceInvalid
	default:
		return "", fmt.Errorf("commit import: unhandled correlation kind %v", fresh.Kind)
	}
}

// startAndSuspend starts the newly-created instance resumed, then persists
// a SuspendedProcessRecord and SIGSTOPs the original process. If starting
// fails, the original process is never suspended. If persisting the
// suspended-process record fails, the original process is also never
// suspended (we must not freeze a process we can't durably remember to
// unfreeze). If suspension itself fails after the record was persisted, the
// record is removed again so a subsequent restart doesn't try to resume a
// process that was never actually stopped.
func startAndSuspend(_ context.Context, params CommitImportParams, instance *instance.Instance) error {
	if err := instance.Start(false); err != nil {
		return fmt.Errorf("commit import: failed to start resumed instance: %w", err)
	}

	if params.OriginalPID <= 0 {
		// No original process to suspend (e.g. candidate had no PID) --
		// nothing further to do.
		return nil
	}

	// Re-verify the original process's identity immediately before
	// suspending it, mirroring KillExternalOriginalProcess's re-verification
	// on the kill path. Without this, a PID reuse in the window between
	// preview/commit and this call would suspend an unrelated process that
	// happens to now hold params.OriginalPID.
	if params.AliveChecker == nil {
		return fmt.Errorf("commit import: AliveChecker is required to suspend original process")
	}
	if !params.AliveChecker.IsAlive(params.OriginalPID, params.OriginalCreateTimeMs) {
		return fmt.Errorf("commit import: original process %d is no longer the same process (PID reuse or process exited)", params.OriginalPID)
	}

	if params.Suspended != nil {
		record := SuspendedProcessRecord{
			PID:          params.OriginalPID,
			CreateTimeMs: params.OriginalCreateTimeMs,
			Candidate:    params.Candidate,
			InstanceID:   instance.Title,
		}
		if err := params.Suspended.Add(record); err != nil {
			return fmt.Errorf("commit import: failed to persist suspended-process record: %w", err)
		}
	}

	if err := SuspendOriginalProcess(params.OriginalPID); err != nil {
		if params.Suspended != nil {
			_ = params.Suspended.Remove(instance.Title)
		}
		return fmt.Errorf("commit import: failed to suspend original process: %w", err)
	}

	return nil
}

// importInstanceTitle derives a Title for the managed Instance from the
// candidate. Uses the candidate's tmux session name when available (it's
// already unique within the tmux server), falling back to a PID-qualified
// name otherwise.
func importInstanceTitle(candidate ExternalSessionCandidate) string {
	if candidate.TmuxSession != "" {
		return candidate.TmuxSession
	}
	return fmt.Sprintf("imported-%d", candidate.PID)
}
