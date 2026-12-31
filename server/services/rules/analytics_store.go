package rules

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/secretscan"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
)

// AnalyticsEntry records a single classification decision.
type AnalyticsEntry struct {
	ID             string    `json:"id"`
	Timestamp      time.Time `json:"timestamp"`
	SessionID      string    `json:"session_id"`
	ToolName       string    `json:"tool_name"`
	CommandPreview string    `json:"command_preview"` // first 200 chars
	Cwd            string    `json:"cwd"`
	// Decision: "auto_allow" | "auto_deny" | "escalate" | "manual_allow" | "manual_deny"
	Decision    string `json:"decision"`
	RiskLevel   string `json:"risk_level"`
	RuleID      string `json:"rule_id,omitempty"`
	RuleName    string `json:"rule_name,omitempty"`
	Reason      string `json:"reason,omitempty"`
	Alternative string `json:"alternative,omitempty"`
	DurationMs  int64  `json:"duration_ms"`
	ApprovalID  string `json:"approval_id,omitempty"`

	// AST-derived command categorization (Bash tool only).
	// CommandProgram is the primary executable being called (e.g., "git", "npm").
	CommandProgram string `json:"command_program,omitempty"`
	// CommandCategory groups CommandProgram into a high-level category (e.g., "vcs", "node").
	CommandCategory string `json:"command_category,omitempty"`
	// CommandSubcategory is the first positional subcommand (e.g., "commit" for "git commit").
	CommandSubcategory string `json:"command_subcommand,omitempty"`
	// PythonImports lists top-level module names imported in inline Python (-c) invocations.
	PythonImports []string `json:"python_imports,omitempty"`
	// Source identifies which agent's hook produced this request ("claude" or "pi").
	// Defaulted to "claude" by the caller (ApprovalHandler.HandlePermissionRequest) when
	// the wire payload omits it — see pi-support Epic 4.3.
	Source string `json:"source,omitempty"`
}

// ToolStat is a tool name with a count.
type ToolStat struct {
	ToolName string `json:"tool_name"`
	Count    int    `json:"count"`
}

// CommandStat is a command preview with a count.
type CommandStat struct {
	Preview  string `json:"preview"`
	ToolName string `json:"tool_name"`
	Count    int    `json:"count"`
}

// RuleStat is a rule with its trigger count.
type RuleStat struct {
	RuleID   string `json:"rule_id"`
	RuleName string `json:"rule_name"`
	Count    int    `json:"count"`
}

// ProgramStat is a command program with its category and usage count.
type ProgramStat struct {
	Program  string `json:"program"`
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// ImportStat is a Python module import with its usage count.
type ImportStat struct {
	Module string `json:"module"`
	Count  int    `json:"count"`
}

// SubcommandStat is a (program, subcommand) pair with its usage count.
// Subcommand may contain a space for two-level CLIs (e.g., "pr create" for gh).
type SubcommandStat struct {
	Program    string `json:"program"`
	Subcommand string `json:"subcommand"`
	Category   string `json:"category"`
	Count      int    `json:"count"`
}

// AnalyticsSummary aggregates decisions over a time window.
type AnalyticsSummary struct {
	TotalDecisions    int            `json:"total_decisions"`
	DecisionCounts    map[string]int `json:"decision_counts"`
	TopTools          []ToolStat     `json:"top_tools"`
	TopDeniedCommands []CommandStat  `json:"top_denied_commands"`
	TopTriggeredRules []RuleStat     `json:"top_triggered_rules"`
	// TopCommandPrograms lists the most frequently invoked programs via the Bash tool.
	TopCommandPrograms []ProgramStat `json:"top_command_programs"`
	// TopPythonImports lists the most frequently imported Python modules from inline (-c) invocations.
	TopPythonImports []ImportStat `json:"top_python_imports"`
	AutoApproveRate  float64      `json:"auto_approve_rate"`
	ManualReviewRate float64      `json:"manual_review_rate"`
	WindowStart      time.Time    `json:"window_start"`
	WindowEnd        time.Time    `json:"window_end"`

	// Coverage gap: decisions that escaped all rules (escalated with no rule_id).
	// These are prime candidates for new rules to reduce manual review.
	CoverageGapCount     int           `json:"coverage_gap_count"`
	CoverageGapRate      float64       `json:"coverage_gap_rate"` // percentage 0–100
	TopUncoveredTools    []ToolStat    `json:"top_uncovered_tools"`
	TopUncoveredPrograms []ProgramStat `json:"top_uncovered_programs"`

	// CommandSubcommandStats is the complete (program, subcommand) distribution — not
	// truncated to top-N. Use this for drill-down analysis such as "which gh subcommands
	// does Claude use most?" or "what sed patterns need rules?".
	CommandSubcommandStats []SubcommandStat `json:"command_subcommand_stats"`

	// EscalationReasonCounts breaks down escalations by category (classifier.EscalationCategory
	// string values) — no-match, explicit-rule, domain-age, secret-scan, unclassifiable.
	EscalationReasonCounts map[string]int `json:"escalation_reason_counts"`

	// RiskLevelCounts breaks down escalations by classifier.RiskLevel string value
	// ("low"/"medium"/"high"/"critical"), scoped to escalated decisions only — same scope as
	// EscalationReasonCounts, so the two breakdowns share a denominator.
	RiskLevelCounts map[string]int `json:"risk_level_counts"`
}

// AnalyticsBatchSink is the consumer-owned storage port used by the actor.
// Implementations must commit a batch atomically and treat duplicate IDs as
// idempotent.
type AnalyticsBatchSink interface {
	RecordAnalyticsBatch(context.Context, []domain.AnalyticsData) error
}

// AnalyticsStore writes AnalyticsEntry records asynchronously to SQLite and
// provides aggregations. One actor owns batching and is the only hook-analytics
// writer, keeping persistence completely off the classification response path.
type AnalyticsStore struct {
	storage *session.Storage
	sink    AnalyticsBatchSink
	ch      chan AnalyticsEntry
	dropped int64 // atomic counter for dropped or unflushed entries
	stopped atomic.Bool

	// flushDelay is the batch deadline; a field so a test can make size the
	// only flush trigger instead of racing a 2ms wall-clock timer.
	flushDelay time.Duration

	cancel   context.CancelFunc
	done     chan struct{}
	stopOnce sync.Once
}

const (
	analyticsBufferSize = 1000
	analyticsBatchSize  = 128
	// 2ms flushed ~1 row per transaction, so bursts of hook calls queued many
	// small SQLite writes (100-400ms "slow database query" warnings). Analytics
	// is off the response path, so a longer window costs only lag; a crash can lose up to this window of rows (graceful Stop drains).
	analyticsFlushDelay    = 250 * time.Millisecond
	analyticsWriteTimeout  = time.Second
	analyticsShutdownLimit = time.Second
)

// NewAnalyticsStore creates an AnalyticsStore backed by the given storage.
// Call Start() to begin the background flush goroutine.
func NewAnalyticsStore(storage *session.Storage) *AnalyticsStore {
	return newAnalyticsStore(storage, storage)
}

func newAnalyticsStore(storage *session.Storage, sink AnalyticsBatchSink) *AnalyticsStore {
	return &AnalyticsStore{
		storage: storage,
		sink:    sink,
		ch:      make(chan AnalyticsEntry, analyticsBufferSize),

		flushDelay: analyticsFlushDelay,
	}
}

// Start launches the background actor that coalesces entries by size or
// deadline. It stops when Stop is called or ctx is canceled.
func (s *AnalyticsStore) Start(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		defer s.stopped.Store(true)
		s.flush(ctx)
	}()
}

// Stop stops accepting records, requests a bounded drain, and joins the actor.
// Idempotent — safe to call multiple times or before Start.
func (s *AnalyticsStore) Stop() {
	s.stopOnce.Do(func() {
		s.stopped.Store(true)
		if s.cancel == nil {
			return
		}
		s.cancel()
		<-s.done
	})
}

// Record enqueues an analytics entry for async write. Non-blocking.
// If the buffer is full, the entry is dropped and the dropped counter incremented.
func (s *AnalyticsStore) Record(entry AnalyticsEntry) {
	if s == nil || s.stopped.Load() {
		return
	}
	if entry.ID == "" {
		entry.ID = uuid.New().String()
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now()
	}
	// Every writer passes here, so free text is redacted whoever built the entry.
	entry.CommandPreview = secretscan.RedactForModel(entry.CommandPreview)
	entry.Reason = secretscan.RedactForModel(entry.Reason)
	entry.Alternative = secretscan.RedactForModel(entry.Alternative)
	select {
	case s.ch <- entry:
	default:
		atomic.AddInt64(&s.dropped, 1)
		log.Warn("[AnalyticsStore] buffer full; dropped entry")
	}
}

// RecordFromResult builds and records an AnalyticsEntry from classification output.
// source identifies which agent's hook produced payload ("claude" or "pi") — callers are
// expected to have already defaulted it to "claude" when the wire payload omitted the field
// (see ApprovalHandler.HandlePermissionRequest), so this function never re-defaults it.
func (s *AnalyticsStore) RecordFromResult(payload classifier.PermissionRequestPayload, result classifier.ClassificationResult, sessionID, approvalID string, durationMs int64, source string) {
	cmd, _ := payload.ToolInput["command"].(string)
	filePath, _ := payload.ToolInput["file_path"].(string)
	safe := secretscan.RedactCommand(cmd)
	preview := safe.Text
	if preview == "" {
		preview = secretscan.RedactForModel(filePath)
	}
	if len(preview) > 200 {
		preview = preview[:200]
	}

	entry := AnalyticsEntry{
		SessionID:      sessionID,
		ToolName:       payload.ToolName,
		CommandPreview: preview,
		Cwd:            payload.Cwd,
		Decision:       decisionString(result.Decision),
		RiskLevel:      result.RiskLevel.Label(),
		RuleID:         result.RuleID,
		RuleName:       result.RuleName,
		Reason:         result.Reason,
		Alternative:    result.Alternative,
		DurationMs:     durationMs,
		ApprovalID:     approvalID,
		Source:         source,
	}

	// For Bash tool calls, extract which programs are being invoked.
	if payload.ToolName == "Bash" && cmd != "" {
		info := classifier.ParseBashCommand(cmd)
		entry.CommandProgram = safe.Part(info.Program)
		entry.CommandCategory = info.Category
		entry.CommandSubcategory = safe.Part(info.Subcommand)
		// For Python interpreter calls, also extract inline imports.
		if classifier.PythonPrograms[info.Program] {
			pyInfo := classifier.ParsePythonCommand(cmd)
			entry.PythonImports = pyInfo.Imports
		}
	}

	s.Record(entry)
}

// RecordManualDecision records a manual approve/deny decision for an approval.
func (s *AnalyticsStore) RecordManualDecision(approvalID, sessionID, toolName, cwd, decision string) {
	s.Record(AnalyticsEntry{
		SessionID:  sessionID,
		ToolName:   toolName,
		Cwd:        cwd,
		Decision:   decision, // "manual_allow" or "manual_deny"
		ApprovalID: approvalID,
	})
}

// DroppedCount returns the number of entries dropped due to buffer overflow.
func (s *AnalyticsStore) DroppedCount() int64 {
	return atomic.LoadInt64(&s.dropped)
}

// RecordTaggingRuleFire asynchronously records that a tagging rule matched, independent of
// whether the resulting tag survives suppression filtering. Fire-and-forget like
// RecordFromResult — callers (the tagging pipeline, holding an Instance's actor lock) must
// never block on this. Backed by a dedicated TaggingRuleFire table (not the buffered
// AnalyticsEntry channel/table, whose fields are approval/command-decision-specific), so
// writes go straight to storage in a detached goroutine rather than through s.ch/flush.
func (s *AnalyticsStore) RecordTaggingRuleFire(ruleID string) {
	go func() {
		if err := s.storage.RecordTaggingRuleFire(context.Background(), ruleID, time.Now()); err != nil {
			log.Warn("[AnalyticsStore] failed to record tagging rule fire", "rule_id", ruleID, "err", err)
		}
	}()
}

// GetTaggingRuleFireCounts returns the number of recorded fires per rule ID since the given
// instant (e.g. 7 days ago for the "Fires(7d)" UX column).
func (s *AnalyticsStore) GetTaggingRuleFireCounts(ctx context.Context, since time.Time) (map[string]int, error) {
	return s.storage.GetTaggingRuleFireCounts(ctx, since)
}

// analyticsDataToEntry maps a domain.AnalyticsData row to an AnalyticsEntry.
func analyticsDataToEntry(d domain.AnalyticsData) AnalyticsEntry {
	return AnalyticsEntry{
		ID:                 d.ID,
		Timestamp:          d.CreatedAt,
		SessionID:          d.SessionID,
		ToolName:           d.ToolName,
		CommandPreview:     d.CommandPreview,
		Cwd:                d.Cwd,
		Decision:           d.Decision,
		RiskLevel:          d.RiskLevel,
		RuleID:             d.RuleID,
		RuleName:           d.RuleName,
		Reason:             d.Reason,
		Alternative:        d.Alternative,
		DurationMs:         d.DurationMs,
		ApprovalID:         d.ApprovalID,
		CommandProgram:     d.CommandProgram,
		CommandCategory:    d.CommandCategory,
		CommandSubcategory: d.CommandSubcategory,
		PythonImports:      d.PythonImports,
	}
}

// LoadWindow reads entries from DB with timestamps >= since.
// Uses a DB-level WHERE clause via ListAnalyticsSince (AC-1).
func (s *AnalyticsStore) LoadWindow(ctx context.Context, since time.Time) ([]AnalyticsEntry, error) {
	data, err := s.storage.ListAnalyticsSince(ctx, since, 0)
	if err != nil {
		return nil, fmt.Errorf("list analytics since %s from DB: %w", since.Format(time.RFC3339), err)
	}

	entries := make([]AnalyticsEntry, 0, len(data))
	for _, d := range data {
		entries = append(entries, analyticsDataToEntry(d))
	}
	return entries, nil
}

// LoadProgramWindow loads analytics entries for a specific program in the given window.
// Used by GetProgramAnalytics RPC for trend computation.
func (s *AnalyticsStore) LoadProgramWindow(ctx context.Context, program string, since time.Time) ([]AnalyticsEntry, error) {
	data, err := s.storage.ListAnalyticsByProgramSince(ctx, program, since, 0)
	if err != nil {
		return nil, fmt.Errorf("list analytics by program %q since %s: %w", program, since.Format(time.RFC3339), err)
	}
	entries := make([]AnalyticsEntry, 0, len(data))
	for _, d := range data {
		entries = append(entries, analyticsDataToEntry(d))
	}
	return entries, nil
}

// GetSubcommandBreakdown returns per-(subcommand, decision) aggregate counts.
func (s *AnalyticsStore) GetSubcommandBreakdown(ctx context.Context, program string, since time.Time) ([]domain.SubcommandDecisionCount, error) {
	return s.storage.GetSubcommandBreakdown(ctx, program, since)
}

// ListRecentCommands returns up to n command_preview strings for (program, subcommand).
// Pass subcommand="" to match all subcommands.
func (s *AnalyticsStore) ListRecentCommands(ctx context.Context, program, subcommand string, since time.Time, n int) ([]string, error) {
	return s.storage.ListRecentCommandsByProgram(ctx, program, subcommand, since, n)
}

// ReclassifyGaps re-runs the current classifier against entries that were
// previously escalated with no matching rule (coverage gaps). Any entry that
// the current rules would now auto-allow or auto-deny has its Decision and
// RuleID updated in the returned copy — the underlying JSONL file is unchanged.
//
// Call this before ComputeSummary when you want coverage-gap metrics to reflect
// the CURRENT rule set rather than the rules that were active when the entry was
// recorded. This prevents historical gaps from artificially inflating the gap
// rate after new rules are added.
func ReclassifyGaps(entries []AnalyticsEntry, c classifier.Classifier) []AnalyticsEntry {
	result := make([]AnalyticsEntry, len(entries))
	copy(result, entries)
	for i, e := range result {
		if e.Decision != "escalate" || e.RuleID != "" {
			continue
		}
		// Build a minimal payload from the stored preview and tool name.
		payload := classifier.PermissionRequestPayload{
			ToolName: e.ToolName,
			ToolInput: map[string]interface{}{
				"command":   e.CommandPreview,
				"file_path": e.CommandPreview,
			},
		}
		r := c.Classify(payload, classifier.ClassificationContext{})
		if r.Decision == classifier.AutoAllow || r.Decision == classifier.AutoDeny {
			result[i].Decision = decisionString(r.Decision)
			result[i].RuleID = r.RuleID
			result[i].RuleName = r.RuleName
		}
	}
	return result
}

// ComputeSummary aggregates a slice of entries into an AnalyticsSummary.
// Pure function -- no I/O.
func ComputeSummary(entries []AnalyticsEntry) AnalyticsSummary {
	summary := AnalyticsSummary{
		DecisionCounts: make(map[string]int),
	}
	if len(entries) == 0 {
		return summary
	}

	summary.WindowStart = entries[0].Timestamp
	summary.WindowEnd = entries[0].Timestamp

	toolCounts := make(map[string]int)
	deniedCmds := make(map[string]CommandStat)
	ruleCounts := make(map[string]RuleStat)
	// program → {category, count} for Bash invocations
	programStats := make(map[string]ProgramStat)
	// module → count for Python inline imports
	importCounts := make(map[string]int)
	// coverage gap: tools/programs that escaped all rules (escalated with no rule_id)
	uncoveredToolCounts := make(map[string]int)
	uncoveredProgramStats := make(map[string]ProgramStat)
	// full (program, subcommand) distribution — keyed by "program\x00subcommand"
	subcommandStats := make(map[string]SubcommandStat)
	// escalation-reason breakdown: category → count
	escalationReasonCounts := make(map[string]int)
	// risk-level breakdown: classifier.RiskLevel string → count (same scope as
	// escalationReasonCounts, so both tables share a denominator)
	riskLevelCounts := make(map[string]int)

	for _, e := range entries {
		summary.TotalDecisions++
		summary.DecisionCounts[e.Decision]++
		toolCounts[e.ToolName]++

		if e.Timestamp.Before(summary.WindowStart) {
			summary.WindowStart = e.Timestamp
		}
		if e.Timestamp.After(summary.WindowEnd) {
			summary.WindowEnd = e.Timestamp
		}

		if e.Decision == "auto_deny" || e.Decision == "manual_deny" {
			key := e.ToolName + ":" + e.CommandPreview
			stat := deniedCmds[key]
			stat.Preview = e.CommandPreview
			stat.ToolName = e.ToolName
			stat.Count++
			deniedCmds[key] = stat
		}

		if e.RuleID != "" {
			stat := ruleCounts[e.RuleID]
			stat.RuleID = e.RuleID
			stat.RuleName = e.RuleName
			stat.Count++
			ruleCounts[e.RuleID] = stat
		}

		// Aggregate command program stats (Bash tool only).
		if e.CommandProgram != "" {
			stat := programStats[e.CommandProgram]
			stat.Program = e.CommandProgram
			stat.Category = e.CommandCategory
			stat.Count++
			programStats[e.CommandProgram] = stat
		}

		// Aggregate Python import stats.
		for _, mod := range e.PythonImports {
			importCounts[mod]++
		}

		// Aggregate (program, subcommand) pairs — full distribution, no top-N cap.
		if e.CommandProgram != "" && e.CommandSubcategory != "" {
			key := e.CommandProgram + "\x00" + e.CommandSubcategory
			stat := subcommandStats[key]
			stat.Program = e.CommandProgram
			stat.Subcommand = e.CommandSubcategory
			stat.Category = e.CommandCategory
			stat.Count++
			subcommandStats[key] = stat
		}

		// Coverage gap: escalated with no matching rule (fell through all rules).
		if e.Decision == "escalate" && e.RuleID == "" {
			summary.CoverageGapCount++
			uncoveredToolCounts[e.ToolName]++
			if e.CommandProgram != "" {
				stat := uncoveredProgramStats[e.CommandProgram]
				stat.Program = e.CommandProgram
				stat.Category = e.CommandCategory
				stat.Count++
				uncoveredProgramStats[e.CommandProgram] = stat
			}
		}

		// Escalation-reason breakdown: every escalate decision, plus the terminal
		// secret-scan auto-deny (which never reaches this loop via `escalate` since it's
		// an AutoDeny — see requirements.md's AC4 scope note). Broader than the
		// coverage-gap branch above (which only catches RuleID == ""): this must catch
		// all 5 categories.
		if e.Decision == "escalate" || (e.Decision == "auto_deny" && e.RuleID == classifier.RuleIDSecretScan) {
			cat := classifier.CategorizeEscalationRuleID(e.RuleID)
			escalationReasonCounts[string(cat)]++
			if e.RiskLevel != "" {
				riskLevelCounts[e.RiskLevel]++
			}
		}
	}

	// Build sorted top lists (top 10).
	summary.TopTools = topNTools(toolCounts, 10)
	summary.TopDeniedCommands = topNCommands(deniedCmds, 10)
	summary.TopTriggeredRules = topNRules(ruleCounts, 10)
	summary.TopCommandPrograms = topNPrograms(programStats, 10)
	summary.TopPythonImports = topNImports(importCounts, 10)
	summary.TopUncoveredTools = topNTools(uncoveredToolCounts, 10)
	summary.TopUncoveredPrograms = topNPrograms(uncoveredProgramStats, 10)

	// Build full (program, subcommand) distribution sorted by count desc.
	subStats := make([]SubcommandStat, 0, len(subcommandStats))
	for _, s := range subcommandStats {
		subStats = append(subStats, s)
	}
	sort.Slice(subStats, func(i, j int) bool {
		if subStats[i].Count != subStats[j].Count {
			return subStats[i].Count > subStats[j].Count
		}
		return subStats[i].Program+subStats[i].Subcommand < subStats[j].Program+subStats[j].Subcommand
	})
	summary.CommandSubcommandStats = subStats

	total := float64(summary.TotalDecisions)
	if total > 0 {
		summary.AutoApproveRate = float64(summary.DecisionCounts["auto_allow"]) / total
		manual := float64(summary.DecisionCounts["escalate"] + summary.DecisionCounts["manual_allow"] + summary.DecisionCounts["manual_deny"])
		summary.ManualReviewRate = manual / total
		summary.CoverageGapRate = float64(summary.CoverageGapCount) / total * 100
	}

	summary.EscalationReasonCounts = escalationReasonCounts
	summary.RiskLevelCounts = riskLevelCounts

	return summary
}

// DailyBucket aggregates classification decisions for a single calendar day.
type DailyBucket struct {
	Date        string `json:"date"` // "2006-01-02" in local time
	AutoAllow   int    `json:"auto_allow"`
	AutoDeny    int    `json:"auto_deny"`
	Escalate    int    `json:"escalate"`
	ManualAllow int    `json:"manual_allow"`
	ManualDeny  int    `json:"manual_deny"`
	Total       int    `json:"total"`
}

// AutoApproveRate returns the fraction of decisions that were auto-allowed.
func (b DailyBucket) AutoApproveRate() float64 {
	if b.Total == 0 {
		return 0
	}
	return float64(b.AutoAllow) / float64(b.Total)
}

// ComputeDailyBuckets groups entries by calendar day (local time) sorted ascending.
// Pure function — no I/O.
func ComputeDailyBuckets(entries []AnalyticsEntry) []DailyBucket {
	byDate := make(map[string]*DailyBucket)
	for _, e := range entries {
		date := e.Timestamp.Local().Format("2006-01-02")
		b := byDate[date]
		if b == nil {
			b = &DailyBucket{Date: date}
			byDate[date] = b
		}
		b.Total++
		switch e.Decision {
		case "auto_allow":
			b.AutoAllow++
		case "auto_deny":
			b.AutoDeny++
		case "escalate":
			b.Escalate++
		case "manual_allow":
			b.ManualAllow++
		case "manual_deny":
			b.ManualDeny++
		}
	}

	buckets := make([]DailyBucket, 0, len(byDate))
	for _, b := range byDate {
		buckets = append(buckets, *b)
	}
	sort.Slice(buckets, func(i, j int) bool {
		return buckets[i].Date < buckets[j].Date
	})
	return buckets
}

// flush owns the size-or-deadline batch loop. Producers only perform a
// non-blocking channel send and never wait for SQLite.
func (s *AnalyticsStore) flush(ctx context.Context) {
	batch := make([]domain.AnalyticsData, 0, analyticsBatchSize)
	timer := time.NewTimer(s.flushDelay)
	if !timer.Stop() {
		<-timer.C
	}
	defer timer.Stop()
	var timerC <-chan time.Time

	flushBatch := func(writeCtx context.Context) {
		if len(batch) == 0 {
			return
		}
		pending := batch
		batch = make([]domain.AnalyticsData, 0, analyticsBatchSize)
		if s.sink == nil {
			atomic.AddInt64(&s.dropped, int64(len(pending)))
			return
		}
		if err := s.sink.RecordAnalyticsBatch(writeCtx, pending); err != nil {
			atomic.AddInt64(&s.dropped, int64(len(pending)))
			log.Warn("[AnalyticsStore] batch write failed", "count", len(pending), "err", err)
		}
	}
	stopTimer := func() {
		if timerC == nil {
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timerC = nil
	}
	armTimer := func() {
		if timerC != nil {
			return
		}
		timer.Reset(s.flushDelay)
		timerC = timer.C
	}

	for {
		select {
		case <-ctx.Done():
			stopTimer()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), analyticsShutdownLimit)
			defer cancel()
			for {
				select {
				case entry := <-s.ch:
					batch = append(batch, analyticsEntryToData(entry))
					if len(batch) == analyticsBatchSize {
						flushBatch(shutdownCtx)
					}
				default:
					flushBatch(shutdownCtx)
					return
				}
			}
		case entry := <-s.ch:
			batch = append(batch, analyticsEntryToData(entry))
			if len(batch) == 1 {
				armTimer()
			}
			if len(batch) == analyticsBatchSize {
				stopTimer()
				writeCtx, cancel := context.WithTimeout(context.Background(), analyticsWriteTimeout)
				flushBatch(writeCtx)
				cancel()
			}
		case <-timerC:
			timerC = nil
			writeCtx, cancel := context.WithTimeout(context.Background(), analyticsWriteTimeout)
			flushBatch(writeCtx)
			cancel()
		}
	}
}

func analyticsEntryToData(e AnalyticsEntry) domain.AnalyticsData {
	return domain.AnalyticsData{
		ID:                 e.ID,
		SessionID:          e.SessionID,
		ToolName:           e.ToolName,
		CommandPreview:     e.CommandPreview,
		Cwd:                e.Cwd,
		Decision:           e.Decision,
		RiskLevel:          e.RiskLevel,
		RuleID:             e.RuleID,
		RuleName:           e.RuleName,
		Reason:             e.Reason,
		Alternative:        e.Alternative,
		DurationMs:         e.DurationMs,
		ApprovalID:         e.ApprovalID,
		CommandProgram:     e.CommandProgram,
		CommandCategory:    e.CommandCategory,
		CommandSubcategory: e.CommandSubcategory,
		PythonImports:      e.PythonImports,
		Source:             e.Source,
		CreatedAt:          e.Timestamp,
	}
}

func decisionString(d classifier.ClassificationDecision) string {
	switch d {
	case classifier.AutoAllow:
		return "auto_allow"
	case classifier.AutoDeny:
		return "auto_deny"
	default:
		return "escalate"
	}
}

func topNTools(counts map[string]int, n int) []ToolStat {
	stats := make([]ToolStat, 0, len(counts))
	for name, count := range counts {
		stats = append(stats, ToolStat{ToolName: name, Count: count})
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].Count > stats[j].Count })
	if len(stats) > n {
		stats = stats[:n]
	}
	return stats
}

func topNCommands(cmds map[string]CommandStat, n int) []CommandStat {
	stats := make([]CommandStat, 0, len(cmds))
	for _, s := range cmds {
		stats = append(stats, s)
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].Count > stats[j].Count })
	if len(stats) > n {
		stats = stats[:n]
	}
	return stats
}

func topNRules(rules map[string]RuleStat, n int) []RuleStat {
	stats := make([]RuleStat, 0, len(rules))
	for _, s := range rules {
		stats = append(stats, s)
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].Count > stats[j].Count })
	if len(stats) > n {
		stats = stats[:n]
	}
	return stats
}

func topNPrograms(programs map[string]ProgramStat, n int) []ProgramStat {
	stats := make([]ProgramStat, 0, len(programs))
	for _, s := range programs {
		stats = append(stats, s)
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].Count > stats[j].Count })
	if len(stats) > n {
		stats = stats[:n]
	}
	return stats
}

func topNImports(counts map[string]int, n int) []ImportStat {
	stats := make([]ImportStat, 0, len(counts))
	for mod, count := range counts {
		stats = append(stats, ImportStat{Module: mod, Count: count})
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].Count > stats[j].Count })
	if len(stats) > n {
		stats = stats[:n]
	}
	return stats
}
