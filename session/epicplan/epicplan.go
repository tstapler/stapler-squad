// Package epicplan holds the pure, dependency-free rules of epic decomposition: plan validation
// (contract/tracer-bullet first, no dependency cycles), file-boundary overlap, the capped plan log
// and the re-plan thresholds. It imports only the standard library so the backlog store, the
// service layer and tests can share one definition.
package epicplan

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Item types and subtypes. An empty ItemType is a plain task.
const (
	ItemTypeEpic = "epic"

	SubtypeContract     = "contract"
	SubtypeTracerBullet = "tracer_bullet"
	SubtypeSlice        = "slice"
	SubtypeIntegration  = "integration"
)

// EscalationPrefix starts every escalation question on an epic so a pending one is recognizable.
// BudgetEscalationKind names the escalation whose answer resumes the epic without a re-plan.
const (
	EscalationPrefix     = "[Epic escalation] "
	BudgetEscalationKind = "budget exceeded"
)

// IntegrationFixLabel marks the item created to fix an attributed integration-check failure.
const IntegrationFixLabel = "integration-fix"

// Defaults and caps. The threshold and caps are starting guesses to tune from get_flow_summary
// review-round data.
const (
	DefaultConcurrencyCap  = 3
	MaxConcurrencyCap      = 5
	DefaultSplitThreshold  = 2
	MaxPlanVersion         = 10
	MaxPlanLogEntries      = 50
	MaxChildren            = 30 // non-integration children per epic: bounds auto-dispatched work a planner can add
	maxFileBoundaryPathLen = 300
)

var (
	ErrNoChildren           = errors.New("epic plan has no children")
	ErrMissingContract      = errors.New("epic plan needs at least one child with item_subtype=contract")
	ErrMissingTracerBullet  = errors.New("epic plan needs at least one child with item_subtype=tracer_bullet")
	ErrFirstWaveBlocked     = errors.New("contract and tracer_bullet children must not depend on any sibling")
	ErrSliceWithoutContract = errors.New("every slice child must depend on every contract child")
	ErrDependencyCycle      = errors.New("epic plan has a dependency cycle")
	ErrUnknownSubtype       = errors.New("unknown item_subtype")
	ErrDuplicateChild       = errors.New("epic plan lists the same child twice")
	ErrTooManyChildren      = errors.New("epic has too many children")
)

// Child is the planner-visible shape of one epic child.
type Child struct {
	ID        string
	Subtype   string
	DependsOn []string // sibling IDs only; edges to non-siblings are ignored
}

// ValidateSubtype accepts "" and the four known subtypes.
func ValidateSubtype(subtype string) error {
	switch subtype {
	case "", SubtypeContract, SubtypeTracerBullet, SubtypeSlice, SubtypeIntegration:
		return nil
	}
	return fmt.Errorf("%w %q", ErrUnknownSubtype, subtype)
}

// CycleError names the children on a dependency cycle.
type CycleError struct{ Members []string }

func (e *CycleError) Error() string {
	return fmt.Sprintf("%s: %s", ErrDependencyCycle.Error(), strings.Join(e.Members, ", "))
}
func (e *CycleError) Unwrap() error { return ErrDependencyCycle }

// DetectCycle returns the members of one dependency cycle among children, or nil. Iterative
// Kahn's algorithm: whatever cannot be peeled off is on or behind a cycle.
func DetectCycle(children []Child) []string {
	ids := make(map[string]bool, len(children))
	for _, c := range children {
		ids[c.ID] = true
	}
	indeg := make(map[string]int, len(children))
	dependents := make(map[string][]string, len(children))
	for _, c := range children {
		indeg[c.ID] += 0
		for _, d := range dedupe(c.DependsOn) {
			if !ids[d] {
				continue
			}
			indeg[c.ID]++
			dependents[d] = append(dependents[d], c.ID)
		}
	}
	var queue []string
	for id, n := range indeg {
		if n == 0 {
			queue = append(queue, id)
		}
	}
	removed := 0
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		removed++
		for _, dep := range dependents[id] {
			indeg[dep]--
			if indeg[dep] == 0 {
				queue = append(queue, dep)
			}
		}
	}
	if removed == len(children) {
		return nil
	}
	var members []string
	for id, n := range indeg {
		if n > 0 {
			members = append(members, id)
		}
	}
	sort.Strings(members)
	return members
}

// ValidatePlan checks a decomposition. Integration children are excluded by the caller. Rules:
// at least one contract and one tracer_bullet child; those have no sibling blockers; every slice
// depends on every contract; the dependency graph is acyclic. Untyped children are left to the
// planner's judgment.
func ValidatePlan(children []Child) error {
	if len(children) == 0 {
		return ErrNoChildren
	}
	if len(children) > MaxChildren {
		return fmt.Errorf("%w: %d (max %d)", ErrTooManyChildren, len(children), MaxChildren)
	}
	ids := make(map[string]bool, len(children))
	var contracts []string
	haveTracer := false
	for _, c := range children {
		if err := ValidateSubtype(c.Subtype); err != nil {
			return fmt.Errorf("child %s: %w", c.ID, err)
		}
		if ids[c.ID] {
			return fmt.Errorf("%w: %s", ErrDuplicateChild, c.ID)
		}
		ids[c.ID] = true
		haveTracer = haveTracer || c.Subtype == SubtypeTracerBullet
		if c.Subtype == SubtypeContract {
			contracts = append(contracts, c.ID)
		}
	}
	if len(contracts) == 0 {
		return ErrMissingContract
	}
	if !haveTracer {
		return ErrMissingTracerBullet
	}
	if cyc := DetectCycle(children); cyc != nil {
		return &CycleError{Members: cyc}
	}
	for _, c := range children {
		if err := checkEdgesFor(c, siblingSet(c.DependsOn, ids), contracts); err != nil {
			return err
		}
	}
	return nil
}

func checkEdgesFor(c Child, deps map[string]bool, contracts []string) error {
	switch c.Subtype {
	case SubtypeContract, SubtypeTracerBullet:
		if len(deps) > 0 {
			return fmt.Errorf("%w: %s", ErrFirstWaveBlocked, c.ID)
		}
	case SubtypeSlice:
		for _, contract := range contracts {
			if !deps[contract] {
				return fmt.Errorf("%w: slice %s lacks %s", ErrSliceWithoutContract, c.ID, contract)
			}
		}
	}
	return nil
}

// NormalizeBoundary cleans one file boundary (a file or directory path, repo-relative). It
// returns "" for an empty, absolute-escape or over-long entry.
func NormalizeBoundary(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if p == "" || len(p) > maxFileBoundaryPathLen || strings.ContainsAny(p, "\n\r\x00") {
		return ""
	}
	p = path.Clean(strings.TrimPrefix(p, "./"))
	if p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return ""
	}
	return strings.TrimPrefix(p, "/")
}

// NormalizeBoundaries cleans and dedupes a boundary list, dropping invalid entries.
func NormalizeBoundaries(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range in {
		n := NormalizeBoundary(p)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// OverlappingBoundaries returns the entries of a that collide with an entry of b: equal paths, or
// one a directory ancestor of the other. Sorted, deduped.
func OverlappingBoundaries(a, b []string) []string {
	normB := NormalizeBoundaries(b)
	var hits []string
	for _, x := range NormalizeBoundaries(a) {
		if slices.ContainsFunc(normB, func(y string) bool { return boundariesCollide(x, y) }) {
			hits = append(hits, x)
		}
	}
	sort.Strings(hits)
	return hits
}

func boundariesCollide(x, y string) bool {
	return x == y || strings.HasPrefix(x, y+"/") || strings.HasPrefix(y, x+"/")
}

// CapOrDefault returns the effective per-epic concurrency cap: 0 or negative means the default,
// and the result never exceeds MaxConcurrencyCap.
func CapOrDefault(capacity int) int {
	if capacity <= 0 {
		return DefaultConcurrencyCap
	}
	if capacity > MaxConcurrencyCap {
		return MaxConcurrencyCap
	}
	return capacity
}

// ShouldSplit reports whether a child's rework count calls for a re-plan.
func ShouldSplit(reworkCount, threshold int) bool {
	if threshold <= 0 {
		threshold = DefaultSplitThreshold
	}
	return reworkCount >= threshold
}

// BudgetExceeded reports whether used tokens are over a positive budget. A zero or negative
// budget means unlimited.
func BudgetExceeded(used, budget int64) bool {
	return budget > 0 && used > budget
}

// LogEntry is one plan_log record.
type LogEntry struct {
	Version         int       `json:"version"`
	Reason          string    `json:"reason"`
	ChangedChildren []string  `json:"changed_children"`
	Timestamp       time.Time `json:"timestamp"`
}

const maxLogReasonLen = 500

// AppendLog appends entry to the JSON-array log and returns the new JSON. Beyond
// MaxPlanLogEntries the oldest entries after the first are dropped, so the original plan stays
// visible. A corrupt existing log is replaced rather than blocking a re-plan.
func AppendLog(raw string, entry LogEntry) (string, error) {
	var entries []LogEntry
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			entries = nil
		}
	}
	entry.Reason = SanitizeText(entry.Reason, maxLogReasonLen)
	if entry.ChangedChildren == nil {
		entry.ChangedChildren = []string{}
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}
	entries = append(entries, entry)
	if len(entries) > MaxPlanLogEntries {
		entries = append([]LogEntry{entries[0]}, entries[len(entries)-(MaxPlanLogEntries-1):]...)
	}
	b, err := json.Marshal(entries)
	if err != nil {
		return "", fmt.Errorf("marshal plan log: %w", err)
	}
	return string(b), nil
}

// ParseLog decodes a plan_log value; empty or corrupt input yields nil.
func ParseLog(raw string) []LogEntry {
	var entries []LogEntry
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &entries) != nil {
		return nil
	}
	return entries
}

func siblingSet(deps []string, ids map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, d := range deps {
		if ids[d] {
			out[d] = true
		}
	}
	return out
}

func dedupe(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := in[:0:0]
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// SanitizeText makes agent-written text safe to quote into a prompt or an owner question: control
// characters and line breaks become spaces and the result is cut to maxRunes runes (never mid-rune).
func SanitizeText(in string, maxRunes int) string {
	var b strings.Builder
	n := 0
	for _, r := range in {
		if n >= maxRunes {
			break
		}
		if unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp, unicode.Cf) {
			r = ' '
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}
