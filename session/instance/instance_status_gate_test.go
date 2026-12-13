package instance

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

// recordingIOPM records which pane calls got past a status gate.
type recordingIOPM struct {
	hotRestorablePM
	calls map[string]int
}

func (p recordingIOPM) HasUpdated() (bool, bool, string) {
	p.calls["HasUpdated"]++
	return false, false, ""
}
func (p recordingIOPM) CapturePaneContent() (string, error) {
	p.calls["CapturePaneContent"]++
	return "", nil
}
func (p recordingIOPM) CapturePaneContentRaw() (string, error) {
	p.calls["CapturePaneContentRaw"]++
	return "", nil
}
func (p recordingIOPM) SetDetachedSize(int, int, string) error {
	p.calls["SetDetachedSize"]++
	return nil
}
func (p recordingIOPM) SetWindowSize(int, int) error { p.calls["SetWindowSize"]++; return nil }
func (p recordingIOPM) SendKeys(string) (int, error) { p.calls["SendKeys"]++; return 0, nil }
func (p recordingIOPM) SendInputViaControlMode(context.Context, []byte) error {
	p.calls["SendInputViaControlMode"]++
	return nil
}

// A publisher that built its snapshot before a transition and stored it afterwards must not
// leave a live session refusing input.
func TestInstanceIOGates_should_FollowStatus_When_OlderSnapshotStoredLast(t *testing.T) {
	t.Parallel()
	gates := map[string]struct {
		reaches string
		call    func(*Instance) error
	}{
		"SendKeys":  {"SendKeys", func(i *Instance) error { return i.SendKeys("x") }},
		"SendKeysN": {"SendKeys", func(i *Instance) error { _, err := i.SendKeysN("x"); return err }},
		"SendInputViaControlMode": {"SendInputViaControlMode", func(i *Instance) error {
			return i.Terminal().SendInputViaControlMode(context.Background(), []byte("x"))
		}},
		"CapturePaneContent": {"CapturePaneContent", func(i *Instance) error { _, err := i.CapturePaneContent(); return err }},
		"CapturePaneContentPriority": {"CapturePaneContent", func(i *Instance) error {
			_, err := i.Terminal().CapturePaneContentPriority()
			return err
		}},
		"SetWindowSize":  {"SetWindowSize", func(i *Instance) error { return i.Terminal().SetWindowSize(80, 24) }},
		"SetPreviewSize": {"SetDetachedSize", func(i *Instance) error { return i.Terminal().SetPreviewSize(80, 24) }},
		"HasUpdated":     {"HasUpdated", func(i *Instance) error { i.HasUpdated(); return nil }},
	}
	for name, gate := range gates {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pm := recordingIOPM{calls: map[string]int{}}
			inst := newStaleSnapshotInstance(t, pm, domain.Paused, domain.Active)

			require.NoError(t, gate.call(inst))
			assert.Equal(t, 1, pm.calls[gate.reaches], "call must reach the pane")
		})
	}
}

func TestInstanceStatusQueries_should_FollowStatus_When_OlderSnapshotStoredLast(t *testing.T) {
	t.Parallel()
	inst := newStaleSnapshotInstance(t, recordingIOPM{calls: map[string]int{}}, domain.Paused, domain.Active)

	assert.True(t, inst.Terminal().TmuxAlive())
	_, err := inst.Terminal().CapturePaneContentRaw()
	assert.NoError(t, err, "the screen gate must let the capture through")
	assert.False(t, inst.Terminal().PreviewBlocked())
	assert.Equal(t, "●", inst.GetStatusIconForType())
	_, err = inst.RepoName()
	assert.ErrorContains(t, err, "gitWorktree is nil", "must get past the paused gate")
}

func TestCaptureCurrentState_should_FollowStatus_When_OlderSnapshotStoredLast(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	inst := newStaleSnapshotInstance(t, cwdPM{path: cwd}, domain.Paused, domain.Active)

	require.NoError(t, inst.CaptureCurrentState())
	assert.Equal(t, cwd, inst.WorkingDir)
}

type cwdPM struct {
	hotRestorablePM
	path string
}

func (p cwdPM) PaneCurrentPath() (string, error) { return p.path, nil }

// newStaleSnapshotInstance replays the lost update: a snapshot of old is built, the instance
// moves to current, and only then is the old snapshot stored.
func newStaleSnapshotInstance(t *testing.T, pm proccontract.ProcessManager, old, current domain.Status) *Instance {
	t.Helper()
	inst := NewWithData(fields.Data{Title: "stale-snapshot", Status: old, Path: t.TempDir(), IsManaged: true})
	inst.processManager = pm
	inst.started().Store(true)
	FinishInstanceConstruction(inst)
	delayed := inst.Snapshot()
	inst.ForceStatus(current)
	inst.snapshot().Store(delayed)
	return inst
}

func TestFinishInstanceConstruction_should_KeepMirror_When_StatusAlreadyWritten(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "already-written", Status: domain.Creating})
	inst.statusMirror().Store(int32(domain.Active) + 1) // a transition that landed first

	FinishInstanceConstruction(inst)

	assert.Equal(t, domain.Active, inst.gateStatus())
}

func TestGateStatus_should_MatchStatus_When_BuiltByEachConstructionPath(t *testing.T) {
	t.Parallel()
	literal := NewWithData(fields.Data{Title: "literal", Status: domain.Paused})
	assert.Equal(t, domain.Paused, literal.gateStatus(), "no write yet: falls back to the literal")
	literal.ForceStatus(domain.Creating)
	assert.Equal(t, domain.Creating, literal.gateStatus(), "the zero Status value is not 'unset'")

	finished := NewWithData(fields.Data{Title: "finished", Status: domain.Hibernated})
	FinishInstanceConstruction(finished)
	assert.Equal(t, int32(domain.Hibernated)+1, finished.statusMirror().Load())

	loaded, err := FromInstanceData(domain.InstanceData{Title: "loaded", Status: domain.Paused, Path: t.TempDir()})
	require.NoError(t, err)
	assert.Equal(t, int32(domain.Paused)+1, loaded.statusMirror().Load())
}

// Status writes outside loadStatus would leave the mirror the I/O gates read behind. The check
// is syntactic: it covers this package and internal/record only, so a write to an *Instance's Status from another
// package is not caught.
func TestStatusWrites_should_GoThroughLoadStatus(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	recordFiles, err := filepath.Glob("internal/record/*.go")
	require.NoError(t, err)
	require.NotEmpty(t, recordFiles, "the record sources must be visible to this scan (Bazel data), or it passes vacuously")
	files = append(files, recordFiles...)
	var writes []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, in := range statusWrites(t, name) {
			writes = append(writes, name+":"+in)
		}
	}
	assert.Equal(t, []string{"internal/record/status.go:LoadStatus"}, writes)
}

// statusWrites names the function of each assignment to, range assignment into and address
// taken of any .Status selector in the file, including in package-level function literals.
func statusWrites(t *testing.T, name string) []string {
	t.Helper()
	src, err := os.ReadFile(name)
	require.NoError(t, err)
	file, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	require.NoError(t, err)
	var found []string
	for _, decl := range file.Decls {
		in := "package scope"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			in = fn.Name.Name
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			for _, expr := range writtenExprs(n) {
				if sel, ok := ast.Unparen(expr).(*ast.SelectorExpr); ok && sel.Sel.Name == "Status" {
					found = append(found, in)
				}
			}
			return true
		})
	}
	return found
}

func writtenExprs(n ast.Node) []ast.Expr {
	switch node := n.(type) {
	case *ast.AssignStmt:
		return node.Lhs
	case *ast.RangeStmt:
		return []ast.Expr{node.Key, node.Value}
	case *ast.UnaryExpr:
		if node.Op == token.AND {
			return []ast.Expr{node.X}
		}
	}
	return nil
}
