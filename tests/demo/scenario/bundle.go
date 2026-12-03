package scenario

import (
	"time"

	"github.com/tstapler/stapler-squad/tests/demo/scenario/fixtures"
)

// SessionRecord is a mock session written before boot (Paused or Active only,
// so the review-queue poller does not reclassify it without tmux).
type SessionRecord struct {
	ID, Title, Path, Branch, Status, Program, Category string
	Tags                                               []string
	CreatedAt, UpdatedAt                               time.Time
	Added, Removed                                     int
	// ConversationID links an Insights transcript to this session.
	ConversationID string
}

// FlagSetting turns a feature flag on or off after boot.
type FlagSetting struct {
	Name    string
	Enabled bool
}

// ApprovalRule is seeded through UpsertApprovalRule.
type ApprovalRule struct {
	ID, Name, ToolName, CommandPattern, Decision, RiskLevel string
	// Reason is shown on a queued request the rule escalated.
	Reason   string
	Priority int
}

// BacklogItem is seeded through CreateBacklogItem then, when Status is not
// "idea", TransitionBacklogItemStatus. Its history is then backdated to run
// from CreatedAt to UpdatedAt, so the flow page has something to measure.
type BacklogItem struct {
	ID, Title, Description, Status string
	Priority                       int
	CreatedAt, UpdatedAt           time.Time
	// BlockedBy is the ID of another item; it keeps a ready item from being dispatched.
	BlockedBy string
}

// Notification is seeded through SendNotification; Type is a NotificationType
// enum name and Session is the title of a seeded session.
type Notification struct {
	ID, Type, Session, Title, Message string
}

// TaggingRule is seeded through UpsertTaggingRule.
type TaggingRule struct {
	ID, Name, PathPattern, OutputTag string
	Priority                         int
}

// Workflow is seeded through CreateWorkflow; a non-empty Cron makes it a scheduled trigger.
type Workflow struct {
	Slug, Name, Description, Command, Cron string
	// InputTemplate is appended to Command at run time, with {{input}} replaced.
	InputTemplate string
	// Program is the agent a run starts; empty means the server default.
	Program string
	// HomeDir is a HomeRepo directory the run starts in; empty means the checkout fixture repo.
	HomeDir      string
	KeepSessions int
}

// Alias is seeded through UpsertAlias; Path may start with "~/" (the server's HOME).
type Alias struct {
	Name, Group, Description, Path, Program string
	Tags                                    []string
}

// Program is a custom program definition seeded through UpsertProgramConfig.
type Program struct {
	ID, Label, Command, Description string
}

// HomeRepo is a fixture repo built below the server's HOME, so the UI can name it "~/Dir".
type HomeRepo struct {
	Dir, Repo string
}

// Agent is a canned program written to <data dir>/bin, which the record script puts first on
// the server's PATH. It prints the Idle transcript until it reads a line (the prompt), then Result.
type Agent struct {
	Name, Idle, Result string
}

// Terminal is a session whose program prints a canned transcript, created over
// RPC in a fixture repo that is itself built at seeding time.
type Terminal struct {
	ID, Title, Transcript string
	// Repo names the fixture repo (see fixtureRepos).
	Repo string
	// Worktree gives the session its own git worktree on Branch.
	Worktree         bool
	Branch, Category string
	Tags             []string
	// Edits are written into the session's directory and left uncommitted.
	Edits []fixtures.File
	// Prompt names a transcript the program shows when sent "prompt" ("reset" goes back).
	Prompt string
	// Page is an HTML document the session opens in a headless browser.
	Page string
}

// HookRequest is one Claude Code permission request sent to the server's hook
// endpoint, so approval analytics have decisions to count.
type HookRequest struct {
	ID, Session, Tool, Command string
}

// HomeFile is a file below the seeded server's ~/.claude directory.
type HomeFile struct {
	Path, Body string
	ModTime    time.Time
}

// Row is one generic fixture row served from a route fixture.
type Row struct {
	ID, Kind, Title, Detail string
	Value                   float64
	Labels                  []string
	At                      time.Time
}

// RouteFixture is data the server cannot be seeded with over RPC; the
// recorder fulfils the named route with it (plan Task 0.1.1f, `seeded: route`).
type RouteFixture struct {
	ID, Route, Seeded string
	Rows              []Row
}

// TranscriptFile is one Claude JSONL transcript, laid out as the token store
// reads it: <historyDir>/<encoded project path>/<conversation uuid>.jsonl.
type TranscriptFile struct {
	ProjectDir, Name, Body string
	ModTime                time.Time
}

// Bundle is the full data of one or more scenarios.
type Bundle struct {
	Sessions      []SessionRecord
	Flags         []FlagSetting
	ApprovalRules []ApprovalRule
	Backlog       []BacklogItem
	Terminals     []Terminal
	Notifications []Notification
	TaggingRules  []TaggingRule
	Workflows     []Workflow
	Aliases       []Alias
	Programs      []Program
	HomeRepos     []HomeRepo
	Agents        []Agent
	HookRequests  []HookRequest
	HomeFiles     []HomeFile
	Routes        []RouteFixture
	Transcripts   []TranscriptFile
}

func (b *Bundle) append(o Bundle) {
	b.Sessions = append(b.Sessions, o.Sessions...)
	b.Flags = append(b.Flags, o.Flags...)
	b.ApprovalRules = append(b.ApprovalRules, o.ApprovalRules...)
	b.Backlog = append(b.Backlog, o.Backlog...)
	b.Terminals = append(b.Terminals, o.Terminals...)
	b.Notifications = append(b.Notifications, o.Notifications...)
	b.TaggingRules = append(b.TaggingRules, o.TaggingRules...)
	b.Workflows = append(b.Workflows, o.Workflows...)
	b.Aliases = append(b.Aliases, o.Aliases...)
	b.Programs = append(b.Programs, o.Programs...)
	b.HomeRepos = append(b.HomeRepos, o.HomeRepos...)
	b.Agents = append(b.Agents, o.Agents...)
	b.HookRequests = append(b.HookRequests, o.HookRequests...)
	b.HomeFiles = append(b.HomeFiles, o.HomeFiles...)
	b.Routes = append(b.Routes, o.Routes...)
	b.Transcripts = append(b.Transcripts, o.Transcripts...)
}

// keys returns namespaced ids used for duplicate detection.
func (b Bundle) keys() []string {
	var ks []string
	add := func(kind, id string) { ks = append(ks, kind+":"+id) }
	for _, s := range b.Sessions {
		add("session", s.ID)
	}
	for _, f := range b.Flags {
		add("flag", f.Name)
	}
	for _, r := range b.ApprovalRules {
		add("approval-rule", r.ID)
	}
	for _, i := range b.Backlog {
		add("backlog", i.ID)
	}
	for _, t := range b.Terminals {
		add("terminal", t.ID)
	}
	for _, n := range b.Notifications {
		add("notification", n.ID)
	}
	for _, r := range b.TaggingRules {
		add("tagging-rule", r.ID)
	}
	for _, w := range b.Workflows {
		add("workflow", w.Slug)
	}
	for _, a := range b.Aliases {
		add("alias", a.Name)
	}
	for _, p := range b.Programs {
		add("program", p.ID)
	}
	for _, r := range b.HomeRepos {
		add("home-repo", r.Dir)
	}
	for _, a := range b.Agents {
		add("agent", a.Name)
	}
	for _, h := range b.HookRequests {
		add("hook", h.ID)
	}
	for _, f := range b.HomeFiles {
		add("home", f.Path)
	}
	for _, r := range b.Routes {
		add("route", r.ID)
	}
	for _, t := range b.Transcripts {
		add("transcript", t.Name)
	}
	return ks
}

// ago is the single way scenarios derive timestamps: a fixed offset before ref.
func ago(ref time.Time, d time.Duration) time.Time { return ref.Add(-d) }
