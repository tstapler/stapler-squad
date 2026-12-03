package instance

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// TestAllTagRelevantSetters_should_CallReclassifyTagsLocked_When_SourceScanned re-runs Task
// 3.3.1d's grep/AST enumeration of every xxxLocked setter that mutates
// Branch/Path/Program/Title in instance_actor_setters.go, and asserts each one's function
// body calls reclassifyTagsLocked — a structural safeguard against a future setter being
// wired incorrectly (architecture-review.md Blocker 3). Deliberately scoped to
// instance_actor_setters.go only; instance_worktree.go's unlocked setupFirstTimeWorktree
// path is covered separately by Story 3.3.2's ReclassifyTagsAfterCreate tests.
func TestAllTagRelevantSetters_should_CallReclassifyTagsLocked_When_SourceScanned(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "instance_actor_setters.go", nil, 0)
	require.NoError(t, err, "expected to parse instance_actor_setters.go")

	checked := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || !strings.HasSuffix(fn.Name.Name, "Locked") {
			continue
		}
		if !mutatesTagRelevantFieldOnInst(fn.Body) {
			continue
		}
		checked++
		assert.True(t, callsReclassifyTagsLocked(fn.Body),
			"%s mutates a tag-relevant field (Branch/Path/Program/Title) but never calls reclassifyTagsLocked", fn.Name.Name)
	}
	assert.GreaterOrEqual(t, checked, 3, "expected at least the 3 setters enumerated by Task 3.3.1d (setProgramLocked, setTitleDirectLocked, setGitHubResolutionLocked)")
}

// internal/record cannot reach reclassifyTagsLocked, so a writer there that touched a
// tag-relevant field would silently skip the tagging fixpoint: such a setter belongs in
// instance_actor_setters.go.
func TestRecordWriters_should_NotWriteTagRelevantFields_When_SourceScanned(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("internal/record/*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files, "the record sources must be visible to this scan (Bazel data), or it passes vacuously")
	var writes []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)
		ast.Inspect(file, func(n ast.Node) bool {
			for _, expr := range writtenExprs(n) {
				if sel, ok := ast.Unparen(expr).(*ast.SelectorExpr); ok && isTagRelevantField(sel.Sel.Name) {
					writes = append(writes, name+": "+sel.Sel.Name)
				}
			}
			return true
		})
	}
	assert.Empty(t, writes)
}

func isTagRelevantField(name string) bool {
	return name == "Branch" || name == "Path" || name == "Program" || name == "Title"
}

// mutatesTagRelevantFieldOnInst reports whether body contains an assignment to
// s.inst.<Field> for a tag-relevant field — an AST-based replacement for the former
// `s\.inst\.(Branch|Path|Program|Title)\s*=` regex, which broke on reformatting.
func mutatesTagRelevantFieldOnInst(body ast.Node) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, lhs := range assign.Lhs {
			sel, ok := lhs.(*ast.SelectorExpr)
			if !ok || !isTagRelevantField(sel.Sel.Name) {
				continue
			}
			inst, ok := sel.X.(*ast.SelectorExpr)
			if !ok || inst.Sel.Name != "inst" {
				continue
			}
			if recv, ok := inst.X.(*ast.Ident); ok && recv.Name == "s" {
				found = true
			}
		}
		return true
	})
	return found
}

// callsReclassifyTagsLocked reports whether body contains a call to reclassifyTagsLocked
// anywhere in its statement tree (including inside nested blocks/closures).
func callsReclassifyTagsLocked(body ast.Node) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "reclassifyTagsLocked" {
			found = true
		}
		return true
	})
	return found
}

// If this fails, a caller on a request goroutine can be parked indefinitely by
// one busy actor: sendSyncErr (which plain SetArchivedAtIfNil uses) has no
// deadline at all, so ArchiveWorkflowSessions' per-instance loop would stall the
// whole RPC on a single instance mid-Start.
func TestSetArchivedAtIfNilCtx_should_ReturnCtxError_When_ActorIsBusy(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "archive-ctx-busy", Status: domain.Stopped})
	li := NewLiveInstance(inst)
	t.Cleanup(li.mb.Cancel)

	// Occupy the actor goroutine so no further command can be executed.
	occupied := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	inst.send(func(*instanceState) {
		close(occupied)
		<-release
	})
	<-occupied

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := inst.SetArchivedAtIfNilCtx(ctx, time.Now())
		errCh <- err
	}()
	cancel() // stands in for the caller's deadline firing

	select {
	case err := <-errCh:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Fatal("SetArchivedAtIfNilCtx did not return once its context was cancelled")
	}
}

// If this fails, the bounded variant has diverged from SetArchivedAtIfNil's CAS
// semantics on the normal (uncontended) path.
func TestSetArchivedAtIfNilCtx_should_ApplyCASOnce_When_ActorIsIdle(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "archive-ctx-idle", Status: domain.Stopped})
	li := NewLiveInstance(inst)
	t.Cleanup(li.mb.Cancel)

	ctx := context.Background()
	set, err := inst.SetArchivedAtIfNilCtx(ctx, time.Now())
	require.NoError(t, err)
	assert.True(t, set, "first archive should apply (CAS)")
	assert.True(t, inst.IsArchived(), "IsArchived() must see the published snapshot")

	set, err = inst.SetArchivedAtIfNilCtx(ctx, time.Now())
	require.NoError(t, err)
	assert.False(t, set, "second archive is a no-op (CAS)")
}

// If this fails, an instance revived between a caller's status check and the archive command is archived
// while Active (the check-then-act race in DeleteWorkflowFailedSessions and ArchiveWorkflowSessions).
func TestSetArchivedAtIfNilWhenCtx_should_ReCheckInsideTheActor_When_InstanceIsRevivedAfterTheCallersCheck(t *testing.T) {
	t.Parallel()
	notActive := func(i *Instance) bool { return !i.IsActive() }
	revive := func(s *instanceState) {
		s.inst.mu().Lock()
		s.inst.Status = domain.Active
		snap := BuildSnapshot(s.inst)
		s.inst.mu().Unlock()
		s.inst.snapshot().Store(snap)
	}
	run := func(archive func(*Instance)) *Instance {
		inst := NewWithData(fields.Data{Title: "revived", Status: domain.Stopped})
		li := NewLiveInstance(inst)
		t.Cleanup(li.mb.Cancel)
		require.True(t, notActive(inst), "the caller's check passes while Stopped")
		release := make(chan struct{})
		occupied := make(chan struct{})
		inst.send(func(s *instanceState) {
			close(occupied)
			<-release
			revive(s)
		})
		<-occupied
		done := make(chan struct{})
		go func() {
			defer close(done)
			archive(inst)
		}()
		close(release)
		<-done
		return inst
	}

	old := run(func(i *Instance) { _, _ = i.SetArchivedAtIfNilCtx(context.Background(), time.Now()) })
	assert.True(t, old.IsArchived() && old.IsActive(), "control: the unconditional CAS archives an Active instance")

	fixed := run(func(i *Instance) { _, _ = i.SetArchivedAtIfNilWhenCtx(context.Background(), time.Now(), notActive) })
	assert.True(t, fixed.IsActive())
	assert.False(t, fixed.IsArchived(), "the predicate runs after the revive, inside the command")
}
