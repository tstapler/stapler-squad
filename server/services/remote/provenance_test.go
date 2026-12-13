package remote

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	mcpserver "github.com/tstapler/stapler-squad/server/mcp"
)

const protoPackage = "session.v1"

// forbiddenProvenanceFields are the field names that may carry an operator-supplied command or a path to
// local ssh configuration (ADR-002 item 5). None may appear on a request path that an agent or a remote
// peer can drive.
var forbiddenProvenanceFields = map[string]bool{
	"command": true, "proxy_command": true, "argv": true, "alias": true,
	"ssh_config_path": true, "config_path": true, "identity_file": true, "env_passthrough": true,
}

// draftForbiddenFields extends the set for DraftRemoteTarget, which must stay coordinates-only.
var draftForbiddenFields = map[string]bool{"command": true, "target": true, "alias": true, "env_passthrough": true}

// savedRemoteMessages may carry command and alias: they are the owner-fenced Create/Update path and the
// saved-remote read model. Add a message here only when it is part of that path.
var savedRemoteMessages = map[protoreflect.FullName]bool{
	"session.v1.RemoteConfigProto":       true,
	"session.v1.CreateRemoteRequest":     true,
	"session.v1.UpdateRemoteRequest":     true,
	"session.v1.ResolveSSHAliasRequest":  true,
	"session.v1.ResolveSSHAliasResponse": true,
}

// provenanceRoots are the messages an agent, a webhook, a backlog item or a federation peer can feed.
// Messages are also discovered by name so a message added later is guarded without editing this list.
var provenanceRootNames = []protoreflect.FullName{
	"session.v1.CreateSessionRequest",
	"session.v1.RemoteTarget",
	"session.v1.DraftRemoteTarget",
}

var provenanceRootPattern = regexp.MustCompile(`Backlog|Webhook|Federat|Peer`)

// provenanceExempt lists discovered messages that legitimately carry a forbidden-named field unrelated to
// remotes. Each entry names the field and why; an unexplained entry would hide a regression.
var provenanceExempt = map[protoreflect.FullName]string{}

func allMessages(t *testing.T) []protoreflect.MessageDescriptor {
	t.Helper()
	var out []protoreflect.MessageDescriptor
	var collect func(ms protoreflect.MessageDescriptors)
	collect = func(ms protoreflect.MessageDescriptors) {
		for i := 0; i < ms.Len(); i++ {
			out = append(out, ms.Get(i))
			collect(ms.Get(i).Messages())
		}
	}
	protoregistry.GlobalFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		if string(fd.Package()) == protoPackage {
			collect(fd.Messages())
		}
		return true
	})
	require.NotEmpty(t, out, "no %s messages registered: the gen import is broken", protoPackage)
	return out
}

// forbiddenFieldsReachable returns "Message.field" for every forbidden-named field on root or on any message
// reachable from it through message-typed fields.
func forbiddenFieldsReachable(root protoreflect.MessageDescriptor, forbidden map[string]bool) []string {
	var hits []string
	seen := map[protoreflect.FullName]bool{}
	var walk func(m protoreflect.MessageDescriptor)
	walk = func(m protoreflect.MessageDescriptor) {
		if seen[m.FullName()] {
			return
		}
		seen[m.FullName()] = true
		for i := 0; i < m.Fields().Len(); i++ {
			f := m.Fields().Get(i)
			if forbidden[string(f.Name())] {
				hits = append(hits, string(m.FullName())+"."+string(f.Name()))
			}
			if f.IsMap() {
				if v := f.MapValue().Message(); v != nil {
					walk(v)
				}
				continue
			}
			if f.Message() != nil {
				walk(f.Message())
			}
		}
	}
	walk(root)
	sort.Strings(hits)
	return hits
}

func TestProtoDescriptors_should_HaveNoCommandAliasConfigPathIdentityEnvField_When_WalkingForbiddenMessages(t *testing.T) {
	t.Parallel()
	byName := map[protoreflect.FullName]protoreflect.MessageDescriptor{}
	var roots []protoreflect.MessageDescriptor
	for _, m := range allMessages(t) {
		byName[m.FullName()] = m
		if provenanceRootPattern.MatchString(string(m.Name())) && !savedRemoteMessages[m.FullName()] {
			roots = append(roots, m)
		}
	}
	for _, name := range provenanceRootNames {
		m, ok := byName[name]
		require.True(t, ok, "root message %s not found: renamed or removed, update provenanceRootNames", name)
		roots = append(roots, m)
	}
	for _, root := range roots {
		if _, exempt := provenanceExempt[root.FullName()]; exempt {
			continue
		}
		forbidden := forbiddenProvenanceFields
		if root.FullName() == "session.v1.DraftRemoteTarget" {
			forbidden = mergeSets(forbiddenProvenanceFields, draftForbiddenFields)
		}
		require.Empty(t, forbiddenFieldsReachable(root, forbidden),
			"%s reaches a command, alias, config-path, identity or env field; commands are accepted only by the fenced saved-remote path (ADR-002 item 5)", root.FullName())
	}
}

func TestProtoDescriptors_should_HaveSshConfigPathOnNoMessage_When_WalkingAllMessages(t *testing.T) {
	t.Parallel()
	remoteProto := map[protoreflect.FullName]bool{}
	for _, m := range allMessages(t) {
		for i := 0; i < m.Fields().Len(); i++ {
			name := string(m.Fields().Get(i).Name())
			require.NotEqual(t, "ssh_config_path", name, "%s: ssh_config_path is a global config/env setting, never a message field (ADR-005 item 2)", m.FullName())
		}
		if string(m.ParentFile().Path()) == "session/v1/remote.proto" {
			remoteProto[m.FullName()] = true
		}
	}
	require.NotEmpty(t, remoteProto, "remote.proto messages not found")

	// command and alias are allowed only on saved-remote messages, wherever a remote message is declared.
	for _, m := range allMessages(t) {
		if !remoteProto[m.FullName()] && !strings.Contains(string(m.Name()), "Remote") {
			continue
		}
		if savedRemoteMessages[m.FullName()] {
			continue
		}
		for i := 0; i < m.Fields().Len(); i++ {
			name := string(m.Fields().Get(i).Name())
			require.False(t, name == "command" || name == "alias" || name == "proxy_command" || name == "env_passthrough",
				"%s.%s: command-bearing fields belong only on saved-remote messages", m.FullName(), name)
		}
	}
}

// remoteCreationTool matches a tool name or handler identifier that would create or edit a saved remote.
var remoteCreationTool = regexp.MustCompile(`(?i)(create|update|add|save|upsert|set)_?remote|remote_?(create|update|add|save|upsert)|CreateRemote|UpdateRemote`)

func TestMcpToolRegistry_should_HaveNoRemoteCreationTool_When_Listed(t *testing.T) {
	t.Parallel()
	core := mcpserver.NewCore(nil, nil, nil, nil, nil, nil, nil, nil, nil)
	require.NotEmpty(t, core.ListTools())
	for name := range core.ListTools() {
		require.False(t, remoteCreationTool.MatchString(name), "MCP tool %q creates or edits a remote; remotes are added only by the owner (ADR-002 item 5)", name)
	}

	// Tool modules are gated on wiring, so the registry above lists only the always-on tools. Scan every
	// production source of the MCP packages so a gated module cannot slip a remote-creation route in.
	for _, dir := range []string{"../../mcp"} {
		require.NoError(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			src, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			require.False(t, remoteCreationTool.Match(src), "%s references remote creation; no MCP route may create a remote (ADR-002 item 5)", path)
			return nil
		}))
	}
}

func mergeSets(a, b map[string]bool) map[string]bool {
	out := make(map[string]bool, len(a)+len(b))
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}
