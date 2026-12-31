package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	githubpkg "github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/services"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc"
)

// fixedPrograms replaces the config-derived program list, which is the enum of the program arguments.
type fixedPrograms struct{ realSession }

func (fixedPrograms) ListProgramsConfig(context.Context, *connect.Request[sessionv1.ListProgramsConfigRequest]) (*connect.Response[sessionv1.ListProgramsConfigResponse], error) {
	return connect.NewResponse(&sessionv1.ListProgramsConfigResponse{
		Programs: []*sessionv1.ProgramConfigProto{{Id: "claude"}, {Id: "aider"}},
	}), nil
}

// TestNewCore_should_RegisterByteIdenticalToolDefinitions pins every tool's wire definition
// (name, description, input schema) with all dependencies wired, so moving a tool family between
// packages cannot change what an agent sees. A deliberate change updates the hash in the failure.
func TestNewCore_should_RegisterByteIdenticalToolDefinitions(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	svc := services.NewSessionService(storage, nil)
	core := NewCore(&mcptest.StubStore{}, fixedPrograms{realSession{svc}}, nil, storage, nil,
		nil, nil, &backlogsvc.BacklogService{}, nil, WithUserPRCache(githubpkg.NewUserPRCache()))

	got := map[string]string{}
	for name, tool := range core.ListTools() {
		wire, err := json.Marshal(tool.Tool)
		require.NoError(t, err, name)
		sum := sha256.Sum256(wire)
		got[name] = hex.EncodeToString(sum[:8])
	}

	require.Equal(t, wantToolDefinitionHashes, got)
}

var wantToolDefinitionHashes = map[string]string{
	"add_backlog_item_dependency":    "41f8df325b7c1b98",
	"answer_help":                    "ccfea41198101800",
	"ask_owner":                      "c285697df228a4b9",
	"cancel_wake":                    "ec74178ad0e739ac",
	"check_cross_host_claim":         "65c347e5c9ee96e2",
	"compare_flow_windows":           "eadc2169e26a48b4",
	"create_backlog_item":            "a4f04136b4244af4",
	"create_epic_integration_child":  "09fb28d3d950a53f",
	"create_guidance_request":        "c1113098d64f2db2",
	"create_session":                 "1b7ff74b22c9b891",
	"create_session_for_pr":          "c8e3c002cbace91b",
	"create_workflow":                "115571e9c9abd1fd",
	"delete_approval_rule":           "8ef25db4c5efee96",
	"delete_tagging_rule":            "7d959b52238ec2b6",
	"delete_workflow":                "0d5bf29b8fc7570e",
	"diagnose_nudge_session":         "c4261132f5e01bfc",
	"diagnose_reset_remediation":     "fb28e9837e7611ae",
	"get_backlog_item":               "707f4defc90c4123",
	"get_backlog_stuck_report":       "b0d777d1cca61c0b",
	"get_flow_summary":               "1fb55352e232e66b",
	"get_guidance_request":           "05d706ef6659ea47",
	"get_item_flow_timeline":         "e0431e105723895f",
	"get_linked_item":                "463ade5a830a974e",
	"get_notification_history":       "63e0613dce0e7c6b",
	"get_session":                    "349ebb9603c20040",
	"get_session_diff":               "36332791efcce2ff",
	"get_session_goal":               "8b198b83c8e90cfa",
	"import_github_issue":            "822be2a74b8819a9",
	"import_jira_issue":              "3bb0969411f70d46",
	"import_linear_issue":            "5fd6543820c7883b",
	"link_session_to_item":           "9e022dc25b2647f5",
	"list_approval_rules":            "bdbaa81d1c53df2c",
	"list_backlog_items":             "4e141e154ce663dc",
	"list_flow_deadlock_candidates":  "c811ef5338c39df6",
	"list_flow_drilldown":            "c2fadd92518f2d60",
	"list_flow_thrash_episodes":      "7ec1fcfc1d1bf613",
	"list_github_prs":                "6d4dd748fc8a3bfd",
	"list_session_branches":          "b135f253096b0dfd",
	"list_sessions":                  "85f416be8118d19c",
	"list_tagging_rules":             "d221be4ef5fe0986",
	"list_wakes":                     "cd7a9da1b1290160",
	"list_workflows":                 "df41ac66899658e7",
	"list_workspace_peers":           "b23b204fc513c071",
	"pause_session":                  "81ca716af26f75b2",
	"post_backlog_update":            "bce51babc9db35b3",
	"read_session_output":            "d9cf8bb37090c757",
	"reload_claude_settings_rules":   "e3b521cf28e3ef8a",
	"remove_backlog_item_dependency": "b3946e6330c1055c",
	"report_blocked":                 "db7b3dbba1d77685",
	"report_duplicate":               "5cbbb33aa8c5f95d",
	"report_harness_gap":             "f03a331afc3f3243",
	"report_pr_created":              "45a8782c0bcd72d6",
	"report_progress":                "3e67909c1fc516aa",
	"request_help":                   "7d5a48b17e07b71b",
	"request_owner_action":           "95217fe5afc21ad2",
	"request_review":                 "5b0815f5eda2f4af",
	"resume_session":                 "d5986b193e012684",
	"resume_work":                    "090b35c16d2afeb7",
	"run_command":                    "82ecb3f1108e7682",
	"run_workflow":                   "0307bccf7227c3f4",
	"schedule_wake":                  "2821d7ea644de0c3",
	"search_claude_history":          "abfab485dda3b209",
	"search_sessions":                "8358ac319ed0c71a",
	"send_control":                   "e865c495b700ae9e",
	"set_session_goal":               "50f54e8db3258f91",
	"steer_session":                  "2866d984b3da242d",
	"stop_session":                   "f77c25923c649e34",
	"submit_diagnosis_result":        "d851e25d4409d2a4",
	"submit_review_verdict":          "79fb4c4bb3beddbd",
	"submit_triage_result":           "c462894164c2a05e",
	"suggest_workflow_action":        "8759c465da598833",
	"transition_backlog_item_status": "76be7a76a82a9667",
	"trigger_triage":                 "f015865c9616c6a7",
	"update_session":                 "5f0e6e56bafdb7c6",
	"update_session_task":            "8efefafd138ef5ef",
	"update_workflow":                "59e18ec2d315474f",
	"upsert_approval_rule":           "1f163888fb7ccfa6",
	"upsert_tagging_rule":            "0b9fface074535eb",
	"wait_for_backlog_event":         "7cd9094277a67988",
	"wait_for_output":                "3c75799cfe6d99cb",
	"write_to_session":               "1e545ae07464f33d",
}
