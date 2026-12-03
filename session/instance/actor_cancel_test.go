package instance

// actor_cancel_test.go pins the cancellation contract of callActor: when the
// caller (or the actor) is cancelled while a command is still running, the call
// returns early without handing the caller any memory the command still writes.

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

	"github.com/tstapler/stapler-squad/session/instance/fields"
)

type blockedCommand struct {
	started chan struct{}
	release chan struct{}
	ran     chan struct{}
}

func newBlockedCommand() blockedCommand {
	return blockedCommand{
		started: make(chan struct{}),
		release: make(chan struct{}),
		ran:     make(chan struct{}),
	}
}

// run blocks the actor goroutine until release is closed, then returns 42.
func (b blockedCommand) run(*instanceState) (int, error) {
	close(b.started)
	<-b.release
	defer close(b.ran)
	return 42, nil
}

type valueResult struct {
	val int
	err error
}

func TestSendCtxValue_should_ReturnCtxErrAndZero_When_CancelledWhileCommandRuns(t *testing.T) {
	t.Parallel()
	li := NewLiveInstance(newActorTestInstance(t))
	t.Cleanup(li.Stop)
	cmd := newBlockedCommand()
	ctx, cancel := context.WithCancel(context.Background())

	got := make(chan valueResult, 1)
	go func() {
		v, err := sendCtxValue(ctx, li.Instance, cmd.run)
		got <- valueResult{v, err}
	}()
	<-cmd.started
	cancel()
	r := <-got
	// The command is still blocked, yet the caller already has its answer. The
	// caller-level race regression is TestSetArchivedAtIfNilCtx_should_NotRace...
	assert.ErrorIs(t, r.err, context.Canceled)
	assert.Zero(t, r.val)

	close(cmd.release)
	<-cmd.ran // outcome-unknown semantics: the cancelled command still completes
}

// TestSetArchivedAtIfNilCtx_should_NotRaceWithRunningCommand_When_CtxCancelled is
// the caller-level red/green test: with the old closure-captured `set`, the
// caller's read after the early return raced with the command's later write, and
// -race flagged it.
func TestSetArchivedAtIfNilCtx_should_NotRaceWithRunningCommand_When_CtxCancelled(t *testing.T) {
	t.Parallel()
	inst := newActorTestInstance(t)
	li := NewLiveInstance(inst)
	t.Cleanup(li.Stop)
	gate := newBlockedCommand()
	go func() { _ = inst.sendSyncErr(func(*instanceState) error { _, err := gate.run(nil); return err }) }()
	<-gate.started // actor is now busy; the next command queues behind it

	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan struct {
		set bool
		err error
	}, 1)
	go func() {
		set, err := inst.SetArchivedAtIfNilCtx(ctx, time.Now())
		got <- struct {
			set bool
			err error
		}{set, err}
	}()
	// Cancel only once the caller's command is enqueued behind the busy actor.
	require.Eventually(t, func() bool { return li.mb.Pending() == 1 }, 10*time.Second, time.Millisecond)
	cancel()
	// Release before receiving the caller's result: the caller's read of its
	// return value then has no happens-before edge to the command's write, which
	// is exactly what -race needs to see to flag a shared variable.
	close(gate.release)
	r := <-got
	<-gate.ran

	assert.ErrorIs(t, r.err, context.Canceled)
	assert.False(t, r.set)
	require.NoError(t, li.sendSync(func(*Instance) {}))
}

func TestSendSyncValue_should_ReturnActorErrAndZero_When_ActorStopsWhileCommandRuns(t *testing.T) {
	t.Parallel()
	li := NewLiveInstance(newActorTestInstance(t))
	cmd := newBlockedCommand()

	got := make(chan valueResult, 1)
	go func() {
		v, err := sendSyncValue(li.Instance, cmd.run)
		got <- valueResult{v, err}
	}()
	<-cmd.started
	li.mb.Cancel() // Stop() would wait for the blocked command; cancel only signals
	r := <-got
	assert.ErrorIs(t, r.err, context.Canceled)
	assert.Zero(t, r.val)

	close(cmd.release)
	<-cmd.ran
	li.Stop()
}

func TestSendCtxValue_should_NotEnqueue_When_CallerCtxAlreadyCancelled(t *testing.T) {
	t.Parallel()
	li := NewLiveInstance(newActorTestInstance(t))
	t.Cleanup(li.Stop)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	ran := false
	_, err := sendCtxValue(ctx, li.Instance, func(*instanceState) (int, error) {
		ran = true
		return 1, nil
	})

	assert.ErrorIs(t, err, context.Canceled)
	require.NoError(t, li.sendSync(func(*Instance) {})) // drain: any enqueued command has run
	assert.False(t, ran, "a command rejected before enqueue must never run")
}

func TestSendSyncValue_should_RunInline_When_NoLiveInstance(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "no-actor"})

	v, err := sendSyncValue(inst, func(*instanceState) (int, error) { return 7, nil })

	require.NoError(t, err)
	assert.Equal(t, 7, v)
}

// TestActorCommandsDoNotWriteCapturedVariables is the gate for the early-return
// race: a closure passed to an actor helper must not write to anything reachable
// from a variable declared outside it (x = ..., x.f = ..., x[k] = ..., *x = ...,
// x++), because the caller may read that variable after an early ctx return while
// the command is still writing it. Return results through sendSyncValue or
// sendCtxValue instead. The gate is deliberately stricter than "the caller reads
// it": it cannot see the caller. It also cannot see mutation via method calls
// (append, x.Set(...)) on captured values.
func TestActorCommandsDoNotWriteCapturedVariables(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	recordFiles, err := filepath.Glob("internal/record/*.go")
	require.NoError(t, err)
	require.NotEmpty(t, recordFiles, "the record sources must be visible to this scan (Bazel data), or it passes vacuously")
	files = append(files, recordFiles...)
	fset := token.NewFileSet()
	var offenders []string
	matched := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0) // mode 0 keeps object resolution: scoping comes from ast.Ident.Obj
		require.NoError(t, err)
		ast.Inspect(af, func(n ast.Node) bool {
			for _, name := range gateMatches(f, n) {
				matched[name] = true
			}
			var found []string
			switch x := n.(type) {
			case *ast.CallExpr:
				found = commandOffenses(f, x)
			case *ast.CompositeLit:
				found = hookOffenses(x)
			case *ast.AssignStmt:
				found = hookReassignments(x)
			}
			for _, offense := range found {
				offenders = append(offenders, fset.Position(n.Pos()).String()+" "+offense)
			}
			return true
		})
	}
	assert.Empty(t, offenders, "use sendSyncValue/sendCtxValue to return results from an actor command")
	// A rename would leave the gate matching nothing, which also reports no offenders.
	for _, name := range []string{"ask", "exec", "write", "MutatePR", "ReconcilePRMirror", "PRHooks", "LinkAdded", "ActiveChanged"} {
		assert.True(t, matched[name], "the gate no longer matches %s anywhere: update it to the new name", name)
	}
}

// gateMatches names what the gate inspects at n: the helper a command is passed to, or a
// PRHooks literal and the hooks it sets.
func gateMatches(file string, n ast.Node) []string {
	switch x := n.(type) {
	case *ast.CallExpr:
		if len(x.Args) > 0 && inspectsCommandOf(file, x.Fun) {
			return []string{calleeName(x.Fun)}
		}
	case *ast.CompositeLit:
		if !isPRHooksType(x.Type) || len(x.Elts) == 0 {
			return nil
		}
		names := []string{"PRHooks"}
		for _, elt := range x.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok {
					names = append(names, key.Name)
				}
			}
		}
		return names
	}
	return nil
}

func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.IndexExpr:
		return calleeName(f.X)
	case *ast.IndexListExpr:
		return calleeName(f.X)
	case *ast.SelectorExpr:
		return f.Sel.Name
	case *ast.Ident:
		return f.Name
	}
	return ""
}

func inspectsCommandOf(file string, fun ast.Expr) bool {
	if isActorHelperDefinitionSite(file) {
		return false
	}
	return isActorHelper(fun) || (strings.HasPrefix(file, "internal/record/") && isRecordHelper(fun))
}

// commandOffenses checks the command passed, last, to an actor helper.
func commandOffenses(file string, call *ast.CallExpr) []string {
	if len(call.Args) == 0 || !inspectsCommandOf(file, call.Fun) {
		return nil
	}
	lit, ok := call.Args[len(call.Args)-1].(*ast.FuncLit)
	if !ok {
		return []string{"passes a non-literal command (gate cannot inspect it)"}
	}
	return capturedWrites(lit)
}

// hookOffenses checks the funcs of a record.PRHooks literal, which record calls from inside its
// actor commands: each is a literal with no captured writes, or a declared function.
func hookOffenses(lit *ast.CompositeLit) []string {
	if !isPRHooksType(lit.Type) {
		return nil
	}
	var found []string
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}
		switch v := elt.(type) {
		case *ast.FuncLit:
			found = append(found, capturedWrites(v)...)
		case *ast.SelectorExpr: // a function of another package, not a method value on a local
			if id, ok := v.X.(*ast.Ident); !ok || id.Obj != nil {
				found = append(found, "sets a PR hook the gate cannot inspect")
			}
		default:
			found = append(found, "sets a PR hook the gate cannot inspect")
		}
	}
	return found
}

func isPRHooksType(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.SelectorExpr:
		return t.Sel.Name == "PRHooks"
	case *ast.Ident:
		return t.Name == "PRHooks"
	}
	return false
}

// hookReassignments rejects setting a hook outside a literal, where hookOffenses cannot see it.
func hookReassignments(assign *ast.AssignStmt) []string {
	var found []string
	for _, l := range assign.Lhs {
		if sel, ok := l.(*ast.SelectorExpr); ok && (sel.Sel.Name == "LinkAdded" || sel.Sel.Name == "ActiveChanged") {
			found = append(found, "assigns a PR hook outside a PRHooks literal")
		}
	}
	return found
}

func capturedWrites(lit *ast.FuncLit) []string {
	names := outerWrites(lit)
	found := make([]string, 0, len(names))
	for _, name := range names {
		found = append(found, "writes "+name)
	}
	return found
}

// isActorHelperDefinitionSite exempts the two actor.go files, whose wrappers forward a
// parameter closure rather than defining a command.
func isActorHelperDefinitionSite(file string) bool {
	return file == "actor.go" || file == "internal/record/actor.go"
}

// isRecordHelper matches the command runners used inside internal/record itself: the transport
// functions and ask, and the exec and write methods (outside it the transport functions are
// selectors on the record package; see isActorHelper).
func isRecordHelper(fun ast.Expr) bool {
	switch f := fun.(type) {
	case *ast.IndexExpr: // explicit instantiation: Call[T](...)
		return isRecordHelper(f.X)
	case *ast.IndexListExpr: // Call[T, U](...)
		return isRecordHelper(f.X)
	case *ast.SelectorExpr:
		return f.Sel.Name == "exec" || f.Sel.Name == "write"
	case *ast.Ident:
		return f.Name == "ask" || isTransport(f.Name)
	}
	return false
}

func isTransport(name string) bool {
	return name == "Call" || name == "Send" || name == "SendSync" || name == "Do" || name == "Post"
}

func isActorHelper(fun ast.Expr) bool {
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok && id.Name == "record" {
			return isTransport(f.Sel.Name) || f.Sel.Name == "MutatePR" || f.Sel.Name == "ReconcilePRMirror"
		}
		return f.Sel.Name == "sendSyncErr"
	case *ast.IndexExpr: // explicit instantiation: sendSyncValue[T](...)
		return isActorHelper(f.X)
	case *ast.IndexListExpr: // explicit instantiation with several type arguments
		return isActorHelper(f.X)
	case *ast.Ident:
		return f.Name == "sendSyncValue" || f.Name == "sendCtxValue"
	}
	return false
}

// outerWrites lists the root identifiers of write targets inside lit whose
// declaration lies outside lit. Scoping uses the parser's identifier resolution,
// so shadowing, range variables, named results and nested func params are exact.
func outerWrites(lit *ast.FuncLit) []string {
	var outer []string
	note := func(target ast.Expr) {
		id := rootIdent(target)
		if id == nil || id.Name == "_" || id.Obj == nil {
			return // blank, package-level, or not a variable
		}
		if pos := id.Obj.Pos(); pos < lit.Pos() || pos >= lit.End() {
			outer = append(outer, id.Name)
		}
	}
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			if x.Tok != token.DEFINE {
				for _, l := range x.Lhs {
					note(l)
				}
			}
		case *ast.RangeStmt:
			if x.Tok == token.ASSIGN {
				note(x.Key)
				note(x.Value)
			}
		case *ast.IncDecStmt:
			note(x.X)
		}
		return true
	})
	return outer
}

// rootIdent peels selectors, indexing, slicing, derefs and parens off a write target.
func rootIdent(e ast.Expr) *ast.Ident {
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		default:
			return nil
		}
	}
}
