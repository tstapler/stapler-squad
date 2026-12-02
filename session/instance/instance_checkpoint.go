package instance

// instance_checkpoint.go contains checkpoint creation, forking, and retrieval methods.
// The Checkpoint, CheckpointList types and newCheckpointID are defined in checkpoint.go.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/canonical"
	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/scrollback"
	"github.com/tstapler/stapler-squad/session/tagging"
)

// CreateCheckpoint captures a named state bookmark for this session.
// scrollbackSeq should be the current scrollback high-water mark (from ScrollbackManager);
// pass 0 if the caller does not have access to scrollback state.
// Thread-safe: routed through the actor mailbox.
// Returns an error if the instance is not started.
func (i *Instance) CreateCheckpoint(label string, scrollbackSeq uint64) (*domain.Checkpoint, error) {
	return sendSyncValue(i, func(s *instanceState) (*domain.Checkpoint, error) {
		return createCheckpointLocked(s, label, scrollbackSeq)
	})
}

// createCheckpointLocked is the actor-safe body of CreateCheckpoint.
// I/O-heavy adapter work is done before any field mutation (same discipline as the
// old "before stateMutex" comment in the public method).
func createCheckpointLocked(s *instanceState, label string, scrollbackSeq uint64) (*domain.Checkpoint, error) { //nolint:gocognit // pre-existing complexity; only the Checkpoint type qualifier changed in the domain lowering
	i := s.inst
	if !i.started.Load() {
		return nil, fmt.Errorf("cannot create checkpoint on unstarted instance '%s'", i.Title)
	}

	// Perform I/O-heavy adapter import BEFORE mutating any fields.
	cpID := newCheckpointID()
	var canonicalTurnIndex int
	var canonicalPath string

	adapter := i.HistoryRegistry().Resolve(i.Program)

	if adapter != nil {
		if turns, err := adapter.Import(context.Background(), i); err == nil {
			canonicalTurnIndex = len(turns)
			if configDir, err := config.GetConfigDir(); err == nil {
				// i.Title is caller-controlled (CreateSession's request Title field
				// flows into it with no character restrictions — see
				// server/services/session_service.go), so it must be contained
				// under configDir before use as a directory component: an
				// unvalidated ".."-laden title could otherwise make cpDir resolve
				// outside configDir entirely. Same baseDir-containment pattern as
				// server/services/workspacedb/database_service.go.
				cpDir := filepath.Join(configDir, i.Title, "checkpoints")
				if rel, relErr := filepath.Rel(configDir, cpDir); relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
					log.Warn("checkpoint: rejecting session title that escapes config dir", "session", i.Title)
				} else if err := os.MkdirAll(cpDir, 0700); err == nil {
					cpPath := filepath.Join(cpDir, cpID+".jsonl")
					if f, err := os.Create(cpPath); err == nil { // #nosec G304 -- cpDir verified contained under configDir above
						var writeErr error
						for _, turn := range turns {
							if b, err := json.Marshal(turn); err == nil {
								if _, werr := f.Write(b); werr != nil {
									writeErr = werr
									break
								}
								if _, werr := f.Write([]byte("\n")); werr != nil {
									writeErr = werr
									break
								}
							}
						}
						if closeErr := f.Close(); closeErr != nil && writeErr == nil {
							writeErr = closeErr
						}
						if writeErr != nil {
							// A silently-truncated file here would later be read back as
							// this checkpoint's canonical transcript (see the CanonicalPath
							// restore path below), so a write/close failure must not leave
							// canonicalPath pointing at it.
							log.Warn("checkpoint: failed writing canonical transcript file", "session", i.Title, "path", cpPath, "err", writeErr)
							_ = os.Remove(cpPath)
						} else {
							canonicalPath = cpPath
						}
					}
				}
			}
		}
	}

	// Collect git SHA — gracefully empty if no worktree.
	gitSHA, _ := i.gitManager.GetCurrentCommitSHA()

	// Conversation UUID — empty if not yet linked.
	convUUID := ""
	if i.claudeSession != nil {
		convUUID = i.claudeSession.ConversationUUID
	}

	// Count non-empty lines in history file for accurate fork truncation later.
	// Uses bufio.NewReader instead of bufio.Scanner to avoid the 64 KB
	// MaxScanTokenSize limit — Claude tool results and image blocks can exceed it.
	var convLineCount uint64
	if i.HistoryFilePath != "" {
		if f, err := os.Open(i.HistoryFilePath); err == nil {
			defer f.Close()
			reader := bufio.NewReader(f)
			for {
				line, readErr := reader.ReadBytes('\n')
				if len(bytes.TrimSpace(line)) > 0 {
					convLineCount++
				}
				if readErr != nil {
					if readErr != io.EOF {
						log.Warn("createcheckpoint: error reading history file", "err", readErr)
					}
					break
				}
			}
		}
	}

	cp := domain.Checkpoint{
		ID:                 cpID,
		SessionID:          i.Title,
		Label:              label,
		ScrollbackSeq:      scrollbackSeq,
		ClaudeConvUUID:     convUUID,
		ConvLineCount:      convLineCount,
		GitCommitSHA:       gitSHA,
		Timestamp:          time.Now().UTC(),
		CanonicalTurnIndex: canonicalTurnIndex,
		CanonicalPath:      canonicalPath,
	}

	// i.mu guards the write + buildSnapshot together: legacy setters (MarkViewed
	// & co.) mutate other fields directly under i.mu.Lock() from outside the
	// actor — see runActor's doc comment in actor.go for the full explanation.
	i.mu.Lock()
	i.Checkpoints = append(i.Checkpoints, cp)
	i.ActiveCheckpoint = cp.ID
	snap := BuildSnapshot(i)
	i.mu.Unlock()
	i.snapshot.Store(snap)

	return &cp, nil
}

// ForkFromCheckpoint creates a new, unstarted Instance that is an independent branch of i,
// seeded from the state captured at the checkpoint identified by checkpointID.
func (i *Instance) ForkFromCheckpoint(checkpointID, newTitle string, configDir string) (*Instance, error) {
	cp := i.Checkpoints.FindByID(checkpointID)
	if cp == nil {
		return nil, fmt.Errorf("checkpoint %q not found on session %q", checkpointID, i.Title)
	}
	if newTitle == "" {
		return nil, fmt.Errorf("newTitle must not be empty")
	}

	newConvUUID := ""
	var turns []canonical.CanonicalTurn
	hasCanonicalForked := false

	if cp.CanonicalPath != "" && cp.CanonicalTurnIndex > 0 {
		if f, err := os.Open(cp.CanonicalPath); err == nil {
			defer f.Close()
			dec := json.NewDecoder(f)
			for {
				var turn canonical.CanonicalTurn
				if err := dec.Decode(&turn); err == io.EOF {
					break
				} else if err != nil {
					log.Warn("forkfromcheckpoint: failed to decode canonical turn", "err", err)
					break
				}
				turns = append(turns, turn)
			}
			if len(turns) >= cp.CanonicalTurnIndex {
				hasCanonicalForked = true
				newConvUUID = newCheckpointID()
			}
		}
	}

	// If we couldn't load canonical turns, fall back to legacy ForkClaudeConversation if applicable
	if !hasCanonicalForked && cp.ConvLineCount > 0 && cp.ClaudeConvUUID != "" && i.HistoryFilePath != "" {
		historyDir := filepath.Dir(i.HistoryFilePath)
		uuidStr, err := claudeproc.ForkClaudeConversation(i.HistoryFilePath, cp.ConvLineCount, historyDir)
		if err != nil {
			log.Warn("forkfromcheckpoint: skipping conversation fork", "err", err)
		} else {
			newConvUUID = uuidStr
		}
	}

	// Fork scrollback. i.Title and newTitle are session titles, which reach
	// here from RPC request fields (CreateSessionRequest.Title,
	// ForkSessionRequest.NewTitle) without a guarantee of path-separator-free
	// content -- ForkSession's handler rejects ".."/path separators in
	// newTitle, but i.Title belongs to a session created earlier through a
	// path that doesn't enforce that, so both are re-validated here before
	// they become path components, rather than relying on the caller.
	srcScrollback := filepath.Join(configDir, i.Title, "scrollback.jsonl")
	dstScrollback := filepath.Join(configDir, newTitle, "scrollback.jsonl")
	if !isPathUnderDir(srcScrollback, configDir) || !isPathUnderDir(dstScrollback, configDir) {
		log.Warn("forkfromcheckpoint: skipping scrollback fork: title escapes config dir",
			"src_title", i.Title, "new_title", newTitle)
	} else if err := scrollback.ForkScrollback(srcScrollback, cp.ScrollbackSeq, dstScrollback); err != nil {
		log.Warn("forkfromcheckpoint: skipping scrollback fork", "err", err)
	}

	// Build the new instance.
	cfg := config.LoadConfig()
	opts := InstanceOptions{
		Title:      newTitle,
		Path:       i.Path,
		WorkingDir: i.WorkingDir,
		Program:    i.Program,
		AutoYes:    i.AutoYes,
		Category:   i.Category,
		Tags:       slices.DeleteFunc(slices.Clone(i.Tags), tagging.IsReservedTag), // a fork is not a server-run session
		ResumeId:   newConvUUID,
		// Backend consults the session-name override map (tymux-bundled-integration
		// Epic 4.4.3) so a canary override applies through this restore-from-state
		// path too; there's no per-request override concept here.
		Backend: proccontract.ResolveSessionBackendForTitle(cfg, newTitle, ""),
	}

	newInst, err := NewInstance(opts)
	if err != nil {
		return nil, fmt.Errorf("fork from checkpoint: create instance: %w", err)
	}

	// Export canonical turns if successfully parsed
	if hasCanonicalForked {
		newInst.mu.Lock()
		if newInst.claudeSession == nil {
			newInst.claudeSession = &domain.ClaudeSessionData{}
		}
		newInst.claudeSession.ConversationUUID = newConvUUID
		newInst.claudeSession.ProjectName = newInst.Title
		newInst.mu.Unlock()

		adapter := newInst.HistoryRegistry().Resolve(newInst.Program)

		if adapter != nil {
			turnsToExport := turns[:cp.CanonicalTurnIndex]
			if err := adapter.Export(context.Background(), turnsToExport, newInst); err != nil {
				log.Warn("forkfromcheckpoint: failed to export canonical turns", "err", err)
			}
		}
	}

	// Attach a git worktree branched from the checkpoint SHA.
	if i.gitManager.HasWorktree() && cp.GitCommitSHA != "" {
		branchName := "fork/" + newTitle
		wt, _, err := git.NewGitWorktreeFromCommitSHA(i.Path, newTitle, branchName, cp.GitCommitSHA)
		if err != nil {
			log.Warn("forkfromcheckpoint: skipping git worktree", "err", err)
		} else {
			newInst.gitManager.SetWorktree(wt)
		}
	}

	newInst.ForkedFromID = i.Title

	return newInst, nil
}

// isPathUnderDir reports whether path is equal to, or a descendant of, dir.
// Used to contain title-derived scrollback paths (see ForkFromCheckpoint)
// within the trusted config directory before any file operation touches them.
func isPathUnderDir(path, dir string) bool {
	cleanPath := filepath.Clean(path)
	cleanDir := filepath.Clean(dir)
	if cleanPath == cleanDir {
		return true
	}
	rel, err := filepath.Rel(cleanDir, cleanPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

// GetCheckpoints returns a snapshot copy of the checkpoint list, safe for
// concurrent reads from outside the instance's lock domain.
func (i *Instance) GetCheckpoints() domain.CheckpointList {
	i.mu.RLock()
	defer i.mu.RUnlock()
	cp := make(domain.CheckpointList, len(i.Checkpoints))
	copy(cp, i.Checkpoints)
	return cp
}
