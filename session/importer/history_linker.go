package importer

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/linkdata/deadlock"
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/programkind"
)

const (
	historyLinkerPollInterval     = 5 * time.Second
	historyLinkerBackoffBase      = 5 * time.Second
	historyLinkerBackoffMax       = 5 * time.Minute
	historyLinkerBackoffThreshold = 3  // start backing off after this many consecutive misses
	historyLinkerParkThreshold    = 10 // stop polling entirely; rely on fsnotify from here
	historyLinkerRescanInterval   = 30 * time.Second
)

// sessionBackoff tracks per-session retry state for sessions that haven't linked yet.
type sessionBackoff struct {
	consecutiveMisses int
	nextRetry         time.Time
	parked            bool // true once misses ≥ historyLinkerParkThreshold; only ScanAll() unparks
}

// HistoryLinker is a background service that correlates running sessions with
// their Claude JSONL history files. It populates Instance.claudeSession.ConversationUUID
// and Instance.HistoryFilePath when a conversation file is detected.
//
// Claude Code's live-session record (see followLiveRecord) is authoritative and is
// checked for every running session on every scan, linked or not. Remote sessions
// write their records and transcripts on another host and are not linked. Without one,
// detection uses two complementary paths:
//   - Polling (every 5 s): scans all running sessions via proc_pidinfo open-files
//   - fsnotify (fast path): watcher callback fires as soon as a new JSONL is created
//
// Both paths call the same correlateSession helper, which is idempotent.
// Sessions that repeatedly yield no JSONL file are throttled via exponential
// backoff to reduce subprocess spawn rate on idle worktrees.
type HistoryLinker struct {
	detector *claudeproc.HistoryFileDetector
	watcher  *HistoryFileWatcher

	mu             deadlock.RWMutex
	instances      []*instance.Instance
	backoffs       map[string]*sessionBackoff
	extraCallbacks []func(string) // additional per-file callbacks (e.g. TokenStore)

	// claimMu guards only the claim commit: re-checking that the chosen
	// conversation is still unclaimed and writing it to the session. Detection
	// I/O (pane PID, open files, directory scans) runs outside it, so two new
	// sessions in one directory still can't both take the same unclaimed file
	// but unrelated sessions no longer queue behind each other's I/O.
	claimMu deadlock.Mutex

	// rescanned holds when each file last forced a rescan (see recentlyRescanned).
	rescanned map[string]time.Time

	// scanFlight coalesces concurrent ScanAll calls (see ScanAll).
	scanFlight scanCoalescer

	runWG sync.WaitGroup // tracks the run goroutine launched by Start; see Wait
}

// NewHistoryLinkerFromRealInspector creates a HistoryLinker backed by the real
// gopsutil-based process inspector and an fsnotify watcher on ~/.claude/projects/
// (redirected into the isolated config dir under test isolation).
// This is the production constructor; use NewHistoryLinker in tests.
func NewHistoryLinkerFromRealInspector() *HistoryLinker {
	detector := claudeproc.NewHistoryFileDetectorWithRealInspector()

	homeDir, err := os.UserHomeDir()
	if err != nil {
		log.Warn("HistoryLinker: failed to get home dir, watcher disabled", "err", err)
		return &HistoryLinker{
			detector:  detector,
			instances: make([]*instance.Instance, 0),
			backoffs:  make(map[string]*sessionBackoff),
		}
	}
	// Under test isolation this resolves inside the isolated config dir rather
	// than the operator's real ~/.claude/projects, so booting a real server in
	// a test doesn't recursively watch that large tree. Same helper (and same
	// directory) as the TokenStore/ArtifactExtractor side in
	// server.BuildRuntimeDeps.
	watchDir, err := config.ResolveClaudeHistoryDir(homeDir, config.IsIsolatedInstance())
	if err != nil {
		log.Warn("HistoryLinker: failed to resolve history watch dir, watcher disabled", "err", err)
		return &HistoryLinker{
			detector:  detector,
			instances: make([]*instance.Instance, 0),
			backoffs:  make(map[string]*sessionBackoff),
		}
	}

	// Build the linker first so the watcher callback can close over it.
	hl := &HistoryLinker{
		detector:  detector,
		instances: make([]*instance.Instance, 0),
		backoffs:  make(map[string]*sessionBackoff),
	}
	hl.watcher = NewHistoryFileWatcher(watchDir, hl.handleHistoryFileEvent)
	return hl
}

// handleHistoryFileEvent is the watcher callback. It force-rescans all sessions
// only when the write can change a link (see rescanNeeded): a new conversation
// (e.g. after /clear) or a non-live owner's file while a session awaits a link.
// Every append to a live session's own file would otherwise re-check every
// session's pane PID and open files.
func (hl *HistoryLinker) handleHistoryFileEvent(filePath string) {
	if hl.rescanNeeded(filePath) && !hl.recentlyRescanned(filePath, time.Now()) {
		hl.ScanAll()
	}
	hl.notifyFileCallbacks(filePath)
}

// recentlyRescanned throttles rescans per file. A session in a shared directory can
// stay unlinked for good, which would otherwise rescan everything on every append.
func (hl *HistoryLinker) recentlyRescanned(filePath string, now time.Time) bool {
	hl.mu.Lock()
	defer hl.mu.Unlock()
	if last, ok := hl.rescanned[filePath]; ok && now.Sub(last) < historyLinkerRescanInterval {
		return true
	}
	if hl.rescanned == nil {
		hl.rescanned = make(map[string]time.Time)
	}
	hl.rescanned[filePath] = now
	return false
}

// notifyFileCallbacks runs the extra callbacks (e.g. TokenStore for token usage
// tracking, ArtifactExtractor) for filePath. Callers must hold no linker locks.
func (hl *HistoryLinker) notifyFileCallbacks(filePath string) {
	hl.mu.RLock()
	cbs := hl.extraCallbacks
	hl.mu.RUnlock()
	for _, cb := range cbs {
		cb(filePath)
	}
}

// rescanNeeded reports whether a write to filePath (<conversation-uuid>.jsonl)
// can change any link. It cannot only when a live (active, unarchived) session
// owns the conversation (just the owner appending) and no live session is still
// waiting for a link (a live Claude session with no conversation yet). A non-live owner proves nothing, and a waiting session
// may be the one that resumed an already-claimed conversation, which only the
// pane-PID fast path in ScanAll can link. Assumes a resumed conversation is
// appended in place rather than copied to a new file; if Claude Code copies, the
// unclaimed-file branch already covers it.
func (hl *HistoryLinker) rescanNeeded(filePath string) bool {
	uuid := strings.TrimSuffix(filepath.Base(filePath), ".jsonl")
	if uuid == "" {
		return true
	}
	if strings.HasPrefix(uuid, "agent-") {
		return false // a subagent transcript names no conversation, so it cannot change a link
	}
	claimedByLive, awaitingLink := false, false
	for _, inst := range hl.Instances() {
		snap := inst.Snapshot()
		live := snap.Status == domain.Active && snap.ArchivedAt == nil
		if !inst.HasClaudeSession() {
			// isClaude reads config from disk, so only evaluate it for the
			// few live unlinked sessions. A parked session still counts: the
			// rescan is its only wake-up besides the poll's backoff expiry.
			awaitingLink = awaitingLink || (live && programkind.IsClaude(snap.Program))
			continue
		}
		if live && inst.GetClaudeConversationUUID() == uuid {
			claimedByLive = true
		}
	}
	return !claimedByLive || awaitingLink
}

// RegisterFileCallback registers a callback that receives the file path whenever
// a JSONL history file is created or modified. Used to wire the TokenStore into
// the existing fsnotify infrastructure without creating a second watcher.
func (hl *HistoryLinker) RegisterFileCallback(cb func(filePath string)) {
	hl.mu.Lock()
	defer hl.mu.Unlock()
	hl.extraCallbacks = append(hl.extraCallbacks, cb)
}

// Instances returns a snapshot of the currently monitored instances.
// Used by shutdown hooks that need the live set (including externally added sessions).
func (hl *HistoryLinker) Instances() []*instance.Instance {
	hl.mu.RLock()
	defer hl.mu.RUnlock()
	snap := make([]*instance.Instance, len(hl.instances))
	copy(snap, hl.instances)
	return snap
}

// NewHistoryLinker creates a HistoryLinker backed by the given detector and watcher.
// Call SetInstances (or AddInstance) to register sessions before starting.
func NewHistoryLinker(detector *claudeproc.HistoryFileDetector, watcher *HistoryFileWatcher) *HistoryLinker {
	return &HistoryLinker{
		detector:  detector,
		watcher:   watcher,
		instances: make([]*instance.Instance, 0),
		backoffs:  make(map[string]*sessionBackoff),
	}
}

// SetInstances replaces the full instance list.
func (hl *HistoryLinker) SetInstances(instances []*instance.Instance) {
	hl.mu.Lock()
	defer hl.mu.Unlock()
	hl.instances = instances
}

// AddInstance adds a single instance for monitoring. A no-op if an instance
// with the same ID is already registered: callers may legitimately invoke
// this more than once for the same instance (e.g. wireCallbacks runs on every
// loadInstancesWithWiring call, including the ListSessions fallback), and an
// unguarded append would leave duplicate entries in hl.instances, causing
// correlateSession to run twice per poll tick for the same session.
func (hl *HistoryLinker) AddInstance(instance *instance.Instance) {
	hl.mu.Lock()
	defer hl.mu.Unlock()
	for _, existing := range hl.instances {
		if existing.MatchesID(instance.Title) {
			return
		}
	}
	hl.instances = append(hl.instances, instance)
}

// RemoveInstance stops monitoring the named instance.
func (hl *HistoryLinker) RemoveInstance(title string) {
	hl.mu.Lock()
	defer hl.mu.Unlock()
	filtered := make([]*instance.Instance, 0, len(hl.instances))
	for _, inst := range hl.instances {
		if !inst.MatchesID(title) {
			filtered = append(filtered, inst)
		}
	}
	hl.instances = filtered
	delete(hl.backoffs, title)
}

// Start performs an initial synchronous scan and then runs a background poll
// loop until ctx is cancelled. The fsnotify watcher is also started here so
// that new JSONL files trigger instant correlation.
func (hl *HistoryLinker) Start(ctx context.Context) {
	// Force-scan on startup: re-check already-linked sessions in case the UUID
	// changed while the service was down (e.g., user ran /clear before restart).
	hl.ScanAll()

	// Register watcher callback for fast-path detection.
	if hl.watcher != nil {
		if err := hl.watcher.Start(ctx); err != nil {
			log.Warn("HistoryLinker: failed to start watcher", "err", err)
		}
	}

	hl.runWG.Go(func() { hl.run(ctx) })
}

// Wait blocks until the goroutines Start launched (the poll loop and the file
// watcher) have exited. Call it after cancelling Start's ctx.
func (hl *HistoryLinker) Wait() {
	hl.runWG.Wait()
	if hl.watcher != nil {
		<-hl.watcher.Stopped()
	}
}

// run is the polling loop goroutine.
func (hl *HistoryLinker) run(ctx context.Context) {
	ticker := time.NewTicker(historyLinkerPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hl.scanAllSessions()
		}
	}
}

// ScanAll triggers an immediate correlation pass over all monitored instances,
// including those already linked to a UUID. Exported for use by HistoryFileWatcher
// callbacks and called on startup. Resets backoffs and force-rechecks all sessions
// so that UUID changes (e.g., /clear creating a new conversation) are detected
// promptly rather than waiting for the next cold restore.
func (hl *HistoryLinker) ScanAll() {
	hl.scanFlight.do(hl.scanAllOnce)
}

func (hl *HistoryLinker) scanAllOnce() {
	// Hold the write lock for both the backoff clear and the snapshot so there
	// is no window where a concurrent AddInstance call adds an instance that is
	// missed by the snapshot while the backoffs map is already cleared.
	hl.mu.Lock()
	for k := range hl.backoffs {
		delete(hl.backoffs, k)
	}
	snapshot := make([]*instance.Instance, len(hl.instances))
	copy(snapshot, hl.instances)
	hl.mu.Unlock()

	hl.correlateAll(snapshot, true)
}

// scanAllSessions is the polling-loop variant: apart from the live-record check,
// it skips already-linked sessions to avoid proc_pidinfo calls on every 5 s tick.
func (hl *HistoryLinker) scanAllSessions() {
	hl.mu.RLock()
	snapshot := make([]*instance.Instance, len(hl.instances))
	copy(snapshot, hl.instances)
	hl.mu.RUnlock()

	hl.correlateAll(snapshot, false)
}

// correlateAll reads Claude's live records once and correlates each instance,
// guessing from history files only for those no record speaks for.
func (hl *HistoryLinker) correlateAll(instances []*instance.Instance, force bool) {
	records := hl.detector.LiveSessions()
	var unrecorded []*instance.Instance
	// Every recorded link is committed before any guess, so a guess cannot take
	// the conversation another session's process has just switched to.
	for _, inst := range instances {
		if hl.followLiveRecord(inst, records) {
			hl.mu.Lock()
			delete(hl.backoffs, inst.Title)
			hl.mu.Unlock()
			continue
		}
		unrecorded = append(unrecorded, inst)
	}
	for _, inst := range unrecorded {
		hl.correlateSession(inst, force)
	}
}

// followLiveRecord links inst to the conversation its running Claude process
// reports, which follows /clear and /resume even in a shared directory. It
// returns true when such a record exists, even if nothing could be linked yet
// (a new conversation has no transcript until its first message), because a
// path guess would then be wrong. Remote sessions never match; a backend without a
// pane PID (tymux) matches by the session UUID in the process environment.
func (hl *HistoryLinker) followLiveRecord(inst *instance.Instance, records []claudeproc.LiveSession) bool {
	snap := inst.Snapshot()
	if len(records) == 0 || snap.Status != domain.Active || snap.ArchivedAt != nil || inst.IsRemote() {
		return false
	}
	var rec claudeproc.LiveSession
	var ok bool
	if pid, err := inst.Terminal().GetPanePID(); err == nil {
		rec, ok = hl.detector.MatchPane(records, pid, inst.GetTmuxSessionName())
	} else {
		rec, ok = hl.detector.MatchSession(records, snap.UUID)
	}
	// Checked after the match because it reads config from disk. It stops another
	// agent's nested `claude -p` from being taken for that session's conversation.
	if !ok || (snap.Program != "" && !programkind.IsClaude(snap.Program)) {
		return false
	}
	// Until the process is restarted, it still reports the conversation the user
	// cleared, and may go on appending to it.
	if cleared, at := inst.ClearedConversation(); rec.SessionID == cleared && rec.StartedAt <= at.UnixMilli() {
		return true
	}
	info, found := hl.detector.Transcript(rec)
	if !found {
		return true
	}
	hl.commitLiveLink(inst, info, rec.StartedAt)
	return true
}

// correlateSession detects a history file for inst and updates its fields if found.
//
// When force=false (polling loop), already-linked sessions are skipped to avoid
// unnecessary proc_pidinfo calls. Unlinked sessions are throttled via exponential
// backoff.
//
// When force=true (fsnotify-triggered or startup scan), already-linked sessions are
// re-checked so that UUID changes from /clear are detected and stored promptly. This
// ensures cold restores use the correct --resume UUID rather than a stale pre-/clear one.
func (hl *HistoryLinker) correlateSession(inst *instance.Instance, force bool) {
	// Local panes and history files say nothing about a process on another host.
	if inst.IsRemote() {
		return
	}
	alreadyLinked := inst.HasClaudeSession()

	// In non-force polling mode, skip already-linked sessions for performance.
	if !force && alreadyLinked {
		return
	}

	now := time.Now()

	// Backoff only applies to sessions not yet linked (force bypasses it entirely).
	if !alreadyLinked && !force {
		hl.mu.RLock()
		bo := hl.backoffs[inst.Title]
		suppressed := bo != nil && (bo.parked || now.Before(bo.nextRetry))
		hl.mu.RUnlock()
		if suppressed {
			return
		}
	}

	info, viaPath := hl.detectLink(inst, alreadyLinked)
	if info != nil {
		info = hl.commitLink(inst, info, viaPath, alreadyLinked)
	}

	if info == nil {
		// Only record a miss for sessions not yet linked: the backoff mechanism
		// is an optimisation for sessions that never got a UUID. For already-linked
		// sessions where detection temporarily fails, we keep the stored UUID.
		// A candidate lost at commit (claimed by a sibling meanwhile) counts as a miss.
		if !alreadyLinked && !inst.HasClaudeSession() {
			log.Debug("HistoryLinker: no JSONL found", "session", inst.Title, "path", inst.Path)
			hl.recordMiss(inst.Title, now)
		}
		return
	}

	// Clear backoff for newly-linked sessions so they are re-checked promptly.
	if !alreadyLinked {
		hl.mu.Lock()
		delete(hl.backoffs, inst.Title)
		hl.mu.Unlock()
	}
}

// detectLink runs the slow detection (tmux pane PID, open files, directory
// scans) without holding any HistoryLinker lock. viaPath reports that the result
// came from the claim-sensitive path fallback and must be re-validated at commit.
func (hl *HistoryLinker) detectLink(inst *instance.Instance, alreadyLinked bool) (info *claudeproc.HistoryFileInfo, viaPath bool) {
	var err error

	// Fast path: inspect open files of the live tmux pane process.
	pid, pidErr := inst.Terminal().GetPanePID()
	if pidErr == nil {
		info, err = hl.detector.Detect(pid)
		if err != nil {
			log.Warn("HistoryLinker: detect error", "session", inst.Title, "pid", pid, "err", err)
		}
	}

	// Fallback: scan the project directory by path (works after reboot / tmux kill).
	// Use the effective root dir (worktree path for worktree sessions) so we look in
	// the right ~/.claude/projects/ subdirectory, not the base repository path.
	//
	// Archived sessions write nothing, so any path guess for one is wrong. A linked
	// session may move to a newer file (/clear) only while its process is running.
	snap := inst.Snapshot()
	follow := snap.Status == domain.Active && pidErr == nil
	if info == nil && snap.ArchivedAt == nil {
		if effectivePath := inst.GetEffectiveRootDir(); effectivePath != "" {
			info, err = hl.detectUnclaimedByPath(inst, effectivePath, !alreadyLinked, follow)
			if err != nil {
				log.Warn("HistoryLinker: path-based detect error", "session", inst.Title, "err", err)
			}
			viaPath = info != nil
		}
	}
	return info, viaPath
}

// commitLiveLink is commitLink for a live record: the instance refuses a
// conversation cleared since the caller looked.
func (hl *HistoryLinker) commitLiveLink(inst *instance.Instance, info *claudeproc.HistoryFileInfo, startedAtMs int64) {
	prevPath := inst.Snapshot().HistoryFilePath
	hl.claimMu.Lock()
	logLinkChange(inst, info, inst.HasClaudeSession())
	inst.SetLiveHistoryInfo(info.ConversationUUID, info.HistoryFilePath, time.UnixMilli(startedAtMs))
	hl.claimMu.Unlock()
	if path := inst.Snapshot().HistoryFilePath; path != "" && path != prevPath {
		hl.notifyFileCallbacks(path)
	}
}

// commitLink publishes info to inst under claimMu and returns what was
// committed, or nil if nothing was. A path-derived choice was made against a
// claimed-set read taken before the lock, so it is re-checked here: if a
// sibling claimed that conversation in the meantime, the selection is redone
// under the lock (rare; costs one directory scan). Pane-PID results are
// authoritative and committed as-is, as before, even over a link a concurrent
// correlation just made (the old global lock made the later one overwrite it).
// A path-derived guess for a never-linked session that was linked meanwhile is
// dropped, so a stale guess cannot overwrite the newer link.
func (hl *HistoryLinker) commitLink(inst *instance.Instance, info *claudeproc.HistoryFileInfo, viaPath, alreadyLinked bool) *claudeproc.HistoryFileInfo {
	prevPath := inst.Snapshot().HistoryFilePath
	committed := hl.commitLinkLocked(inst, info, viaPath, alreadyLinked)
	// A file written before the link existed produces no later event, so hand
	// it to the callbacks (artifact scan) now that it has an owner.
	if committed != nil && committed.HistoryFilePath != prevPath {
		hl.notifyFileCallbacks(committed.HistoryFilePath)
	}
	return committed
}

func (hl *HistoryLinker) commitLinkLocked(inst *instance.Instance, info *claudeproc.HistoryFileInfo, viaPath, alreadyLinked bool) *claudeproc.HistoryFileInfo {
	hl.claimMu.Lock()
	defer hl.claimMu.Unlock()
	if viaPath && !alreadyLinked && inst.HasClaudeSession() {
		return nil
	}
	// A session's own link stands even if another record claims it too.
	ownLink := alreadyLinked && info.ConversationUUID == inst.GetClaudeConversationUUID()
	if viaPath && !ownLink && hl.claimedByOther(inst, info.ConversationUUID) {
		redo, err := hl.detectUnclaimedByPath(inst, inst.GetEffectiveRootDir(), !alreadyLinked, true)
		if err != nil {
			log.Warn("HistoryLinker: path-based re-detect error", "session", inst.Title, "err", err)
		}
		if redo == nil {
			return nil
		}
		info = redo
	}
	logLinkChange(inst, info, alreadyLinked)
	inst.SetHistoryInfo(info.ConversationUUID, info.HistoryFilePath)
	return info
}

// logLinkChange logs only when a link is new or its UUID changes (e.g. after
// /clear): correlateSession runs on every poll/force-rescan, so an unconditional
// log would re-announce the same unchanged link on every tick.
func logLinkChange(inst *instance.Instance, info *claudeproc.HistoryFileInfo, alreadyLinked bool) {
	if alreadyLinked {
		cs := inst.GetClaudeSession()
		if cs != nil && cs.ConversationUUID != info.ConversationUUID {
			log.Info("HistoryLinker: updating session UUID after conversation change",
				"session", inst.Title, "old_uuid", cs.ConversationUUID, "new_uuid", info.ConversationUUID)
			log.ForSession(inst.Title).Info("UUID linked by HistoryLinker", "conv_uuid", info.ConversationUUID, "path", info.HistoryFilePath)
		}
		return
	}
	log.Info("HistoryLinker: linked session to conversation UUID",
		"session", inst.Title, "conv_uuid", info.ConversationUUID)
	log.ForSession(inst.Title).Info("UUID linked by HistoryLinker", "conv_uuid", info.ConversationUUID, "path", info.HistoryFilePath)
}

// claimedByOther reports whether a monitored instance other than inst is linked
// to the conversation.
func (hl *HistoryLinker) claimedByOther(inst *instance.Instance, uuid string) bool {
	for _, other := range hl.Instances() {
		if other != inst && other.GetClaudeConversationUUID() == uuid {
			return true
		}
	}
	return false
}

// detectUnclaimedByPath is DetectByPath minus conversations linked to another
// monitored instance. In a shared directory a newer file cannot be attributed, so:
// a linked session only re-finds its own (likewise when follow is false), and a
// never-linked one takes nothing while another unlinked session could own the file,
// else follows claudeproc.PickAdoptable. Returns nil, nil when nothing qualifies.
func (hl *HistoryLinker) detectUnclaimedByPath(inst *instance.Instance, path string, neverLinked, follow bool) (*claudeproc.HistoryFileInfo, error) {
	shared, unlinkedSharer := hl.directorySharers(inst, path)
	if neverLinked && unlinkedSharer {
		return nil, nil //nolint:nilnil
	}

	candidates, err := hl.detector.DetectAllByPath(path)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}

	if !neverLinked && (shared || !follow) {
		own := inst.GetClaudeConversationUUID()
		for i := range candidates {
			if candidates[i].ConversationUUID == own {
				return &candidates[i], nil
			}
		}
		return nil, nil //nolint:nilnil
	}

	claimed := make(map[string]bool)
	for _, other := range hl.Instances() {
		if other == inst {
			continue
		}
		if uuid := other.GetClaudeConversationUUID(); uuid != "" {
			claimed[uuid] = true
		}
	}
	// A cleared conversation is off limits, unless a live record has linked it again since.
	if cleared, _ := inst.ClearedConversation(); cleared != inst.GetClaudeConversationUUID() {
		claimed[cleared] = true
	}
	unclaimed := candidates[:0]
	for _, c := range candidates {
		if claimed[c.ConversationUUID] {
			log.Debug("HistoryLinker: skipping conversation owned by another session",
				"session", inst.Title, "conv_uuid", c.ConversationUUID)
			continue
		}
		unclaimed = append(unclaimed, c)
	}

	var picked *claudeproc.HistoryFileInfo
	switch {
	case neverLinked:
		picked = claudeproc.PickAdoptable(unclaimed, path, inst.AdoptionFilter(shared))
	case len(unclaimed) > 0:
		picked = &unclaimed[0]
	}
	// inst has no record of its own here, so a running conversation is someone else's.
	// Refused after picking: dropping it earlier would turn an ambiguous choice into a guess.
	if picked != nil && picked.ConversationUUID != inst.GetClaudeConversationUUID() && hl.detector.IsRunning(picked.ConversationUUID) {
		return nil, nil //nolint:nilnil
	}
	return picked, nil
}

// directorySharers reports whether another unarchived instance that may run Claude
// writes to dir's history folder, and whether one of them is still unlinked.
func (hl *HistoryLinker) directorySharers(inst *instance.Instance, dir string) (shared, unlinked bool) {
	key := claudeproc.ClaudeProjectDirName(filepath.Clean(dir))
	for _, other := range hl.Instances() {
		snap := other.Snapshot()
		if other == inst || snap.ArchivedAt != nil ||
			claudeproc.ClaudeProjectDirName(filepath.Clean(other.GetEffectiveRootDir())) != key ||
			(snap.Program != "" && !programkind.IsClaude(snap.Program)) {
			continue
		}
		shared = true
		unlinked = unlinked || !other.HasClaudeSession()
	}
	return shared, unlinked
}

// recordMiss increments the miss counter for a session and schedules the next
// retry using exponential backoff, starting after historyLinkerBackoffThreshold
// consecutive misses. Once historyLinkerParkThreshold is reached, the session is
// parked: polling stops entirely until ScanAll() is called (e.g., by fsnotify).
func (hl *HistoryLinker) recordMiss(title string, now time.Time) {
	hl.mu.Lock()
	defer hl.mu.Unlock()
	bo := hl.backoffs[title]
	if bo == nil {
		bo = &sessionBackoff{}
		hl.backoffs[title] = bo
	}
	bo.consecutiveMisses++
	if bo.consecutiveMisses >= historyLinkerParkThreshold {
		bo.parked = true
		return
	}
	if bo.consecutiveMisses >= historyLinkerBackoffThreshold {
		exp := bo.consecutiveMisses - historyLinkerBackoffThreshold
		delay := time.Duration(float64(historyLinkerBackoffBase) * math.Pow(2, float64(exp)))
		if delay > historyLinkerBackoffMax {
			delay = historyLinkerBackoffMax
		}
		bo.nextRetry = now.Add(delay)
	}
}
