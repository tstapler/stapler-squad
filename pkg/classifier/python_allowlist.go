package classifier

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/go-python/gpython/ast"
	"github.com/go-python/gpython/parser"
	"github.com/go-python/gpython/py"
)

// This file decides whether a Python script (from `python -c` or a stdin heredoc) can be
// auto-allowed. It parses the source with a pure-Go Python parser and accepts it only if
// every node is on a fixed allowlist. The invariant that makes this sound: no expression
// can evaluate to an object that reaches the outside world, because
//   - the only sources of objects are literals, allowlisted builtins and allowlisted
//     (module, attribute) pairs;
//   - module objects never become values (a module alias may only be the base of an
//     attribute access, resolved against the pair allowlist);
//   - attributes on any other receiver must be on a fixed safe-method list, never
//     underscore-prefixed (except `self._x` in a plain class the script defines);
//   - dangerous builtins cannot be shadowed or rebound, so a name that is neither an
//     allowlisted builtin nor bound by the script cannot resolve to anything.
//
// Everything unrecognized fails closed. Non-goals: bounding CPU, memory or runtime, and
// the interpreter's import path (a planted json.py in the working directory).

const (
	maxPythonSourceBytes = 16 << 10
	maxPythonDepth       = 150
)

type pythonAnalysis struct {
	safe    bool
	reason  string
	imports int
}

// AnalyzePythonBody reports whether src is a Python script whose every construct is on
// the allowlist, with the first reason it was rejected otherwise. It is the single gate
// for auto-allowing python -c code and python stdin heredoc bodies.
func AnalyzePythonBody(src string) (safe bool, reason string) {
	res := analyzePython(src)
	return res.safe, res.reason
}

func analyzePython(src string) (res pythonAnalysis) {
	defer func() {
		if r := recover(); r != nil {
			res = pythonAnalysis{reason: fmt.Sprintf("analyzer panic: %v", r)}
		}
	}()
	norm, reason := normalizePythonSource(src)
	if reason != "" {
		return pythonAnalysis{reason: reason}
	}
	tree, err := parser.ParseString(norm+"\n", py.ExecMode)
	if err != nil {
		return pythonAnalysis{reason: "python parse error: " + err.Error()}
	}
	mod, ok := tree.(*ast.Module)
	if !ok || len(mod.Body) == 0 {
		return pythonAnalysis{reason: "empty or non-module python source"}
	}
	c := &pyChecker{modules: map[string]string{}, bound: map[string]bool{}, strOnly: map[string]bool{}, classes: map[string]bool{}, callees: map[*ast.Name]bool{}, approved: map[*ast.Attribute]bool{}}
	c.collectBindings(mod)
	if c.reason == "" {
		c.stmts(mod.Body)
	}
	return pythonAnalysis{safe: c.reason == "", reason: c.reason, imports: c.imports}
}

// normalizePythonSource rewrites the source the way CPython's tokenizer reads it (every
// \r\n and lone \r is a newline) and rejects bytes whose handling could differ between
// this parser and CPython: NUL and other control characters, form feed, invalid UTF-8.
func normalizePythonSource(src string) (string, string) {
	if len(src) > maxPythonSourceBytes {
		return "", "python source too large to analyze"
	}
	if !utf8.ValidString(src) {
		return "", "python source is not valid UTF-8"
	}
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	if hasEncodingCookie(src) {
		return "", "python source declares a PEP 263 encoding cookie"
	}
	for _, r := range src {
		if (r < 0x20 && r != '\n' && r != '\t') || (r >= 0x7f && r <= 0x9f) || r == 0xfeff {
			return "", fmt.Sprintf("python source contains control character U+%04X", r)
		}
	}
	return src, ""
}

// encodingCookie is PEP 263's declaration. CPython re-decodes a stdin script per the cookie
// (utf-7, unicode_escape, ...) while this parser reads the bytes as UTF-8, so any cookie
// can hide code from the analysis.
var encodingCookie = regexp.MustCompile(`^[ \t\f]*#.*coding[:=][ \t]*[-\w.]+`)

// hasEncodingCookie reports whether either of the first two lines declares a cookie.
func hasEncodingCookie(src string) bool {
	for i, line := range strings.SplitN(src, "\n", 3) {
		if i < 2 && encodingCookie.MatchString(line) {
			return true
		}
	}
	return false
}

// pythonCommandIsSafe resolves the script a python invocation will run (the literal
// -c argument, or the literal heredoc body for `python -`) and analyzes it. It requires
// at least one import, as the rule always has, so bare builtin snippets still escalate.
func pythonCommandIsSafe(pc ParsedCommand) bool {
	if pc.HasEnvAssign || len(pc.FileRedirects) > 0 {
		return false
	}
	var src string
	switch detectPythonMode(pc.Program, pc.Args) {
	case "inline", "inline-multiline":
		var ok bool
		if src, ok = inlinePythonSource(pc); !ok {
			return false
		}
	case "stdin":
		if !pythonStdinArgsSafe(pc.Args) {
			return false
		}
		src = pc.Stdin
	default:
		return false
	}
	res := analyzePython(src)
	return res.safe && res.imports > 0
}

// inlinePythonSource returns the shell-resolved -c argument. Only the safe interpreter
// flags may precede -c, and the code must be statically known.
func inlinePythonSource(pc ParsedCommand) (string, bool) {
	for i, arg := range pc.Args {
		if i >= len(pc.ArgLiterals) || !pc.ArgLiterals[i].OK {
			return "", false
		}
		if pc.ArgLiterals[i].Value != "-c" {
			if !pythonStdinFlags[pc.ArgLiterals[i].Value] || arg != pc.ArgLiterals[i].Value {
				return "", false
			}
			continue
		}
		if i+1 >= len(pc.ArgLiterals) || !pc.ArgLiterals[i+1].OK {
			return "", false
		}
		return pc.ArgLiterals[i+1].Value, true
	}
	return "", false
}

type pyChecker struct {
	modules  map[string]string  // import alias -> module name
	bound    map[string]bool    // every name the script binds, in any scope
	classes  map[string]bool    // user class names: legal only as the callee of a call
	callees  map[*ast.Name]bool // Name nodes that are the function of a Call
	strOnly  map[string]bool    // names whose every binding is a plain `name = "literal"`
	approved map[*ast.Attribute]bool
	curSelf  string // first parameter of the enclosing plain-class method, if unrebound
	inClass  *bool  // non-nil while directly inside a class body; value = plain bases
	depth    int
	imports  int
	reason   string
}

func (c *pyChecker) fail(format string, args ...any) bool {
	if c.reason == "" {
		c.reason = fmt.Sprintf(format, args...)
	}
	return false
}

var asciiIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func isDunder(s string) bool { return strings.HasPrefix(s, "__") && strings.HasSuffix(s, "__") }

// collectBindings records every bound name and import alias up front so a use that
// precedes its binding (a function defined before the global it reads) still resolves.
func (c *pyChecker) collectBindings(root ast.Ast) {
	ast.Walk(root, func(n ast.Ast) bool {
		switch x := n.(type) {
		case *ast.Name:
			if x.Ctx != ast.Load {
				c.bound[string(x.Id)] = true
			}
		case *ast.FunctionDef:
			c.bound[string(x.Name)] = true
		case *ast.ClassDef:
			c.bound[string(x.Name)] = true
		case *ast.Arg:
			if x != nil {
				c.bound[string(x.Arg)] = true
			}
		case *ast.ExceptHandler:
			if x.Name != "" {
				c.bound[string(x.Name)] = true
			}
		case *ast.ImportFrom:
			for _, al := range x.Names {
				c.bound[aliasBinding(al)] = true
			}
		case *ast.Import:
			for _, al := range x.Names {
				key := aliasBinding(al)
				if prev, ok := c.modules[key]; ok && prev != string(al.Name) {
					c.fail("import alias %q bound to two modules", key)
				}
				c.modules[key] = string(al.Name)
			}
		}
		return true
	})
	c.collectStrOnly(root)
	c.collectClasses(root)
	for key := range c.modules {
		if c.bound[key] {
			c.fail("import alias %q is also rebound", key)
		}
	}
}

// collectClasses records every user class name (any scope). A class name may only be
// instantiated: a bare reference (`A.m`, `B = A`, `f(A)`) would let the script call a
// method unbound with an attacker-chosen `self`, which breaks the trust placed in
// `self.<attr>`. A class name that is also bound any other way, or twice, is rejected.
func (c *pyChecker) collectClasses(root ast.Ast) {
	defs, stores := map[string]int{}, map[string]int{}
	ast.Walk(root, func(n ast.Ast) bool {
		switch x := n.(type) {
		case *ast.ClassDef:
			defs[string(x.Name)]++
		case *ast.Name:
			if x.Ctx != ast.Load {
				stores[string(x.Id)]++
			}
		case *ast.FunctionDef:
			stores[string(x.Name)]++
		case *ast.Arg:
			if x != nil {
				stores[string(x.Arg)]++
			}
		case *ast.ExceptHandler:
			stores[string(x.Name)]++
		case *ast.ImportFrom:
			for _, al := range x.Names {
				stores[aliasBinding(al)]++
			}
		case *ast.Import:
			for _, al := range x.Names {
				stores[aliasBinding(al)]++
			}
		}
		return true
	})
	for name, n := range defs {
		if n > 1 || stores[name] > 0 {
			c.fail("class name %q is bound more than once", name)
		}
		c.classes[name] = true
	}
}

// collectStrOnly finds names that can only ever hold a str: each binding site in the
// script is `name = "literal"` (no other store, def, class, parameter, except or import).
func (c *pyChecker) collectStrOnly(root ast.Ast) {
	stores, strAssigns := map[string]int{}, map[string]int{}
	other := map[string]bool{}
	ast.Walk(root, func(n ast.Ast) bool {
		switch x := n.(type) {
		case *ast.Name:
			if x.Ctx != ast.Load {
				stores[string(x.Id)]++
			}
		case *ast.Assign:
			if _, isStr := x.Value.(*ast.Str); isStr && len(x.Targets) == 1 {
				if t, ok := x.Targets[0].(*ast.Name); ok {
					strAssigns[string(t.Id)]++
				}
			}
		case *ast.FunctionDef:
			other[string(x.Name)] = true
		case *ast.ClassDef:
			other[string(x.Name)] = true
		case *ast.Arg:
			if x != nil {
				other[string(x.Arg)] = true
			}
		case *ast.ExceptHandler:
			other[string(x.Name)] = true
		case *ast.ImportFrom:
			for _, al := range x.Names {
				other[aliasBinding(al)] = true
			}
		case *ast.Import:
			for _, al := range x.Names {
				other[aliasBinding(al)] = true
			}
		}
		return true
	})
	for id, n := range strAssigns {
		if !other[id] && stores[id] == n {
			c.strOnly[id] = true
		}
	}
}

func aliasBinding(al *ast.Alias) string {
	if al.AsName != "" {
		return string(al.AsName)
	}
	name := string(al.Name)
	if i := strings.IndexByte(name, '.'); i >= 0 {
		return name[:i]
	}
	return name
}

func (c *pyChecker) bindName(id string) bool {
	switch {
	case !asciiIdent.MatchString(id):
		return c.fail("non-ASCII or malformed identifier %q", id)
	case strings.HasPrefix(id, "__"):
		return c.fail("binding dunder name %q", id)
	case pythonBuiltinNames[id] && !allowedBuiltins[id]:
		return c.fail("rebinding builtin %q", id)
	}
	if _, isMod := c.modules[id]; isMod {
		return c.fail("rebinding imported module alias %q", id)
	}
	return true
}

func (c *pyChecker) nameLoad(id string) bool {
	switch {
	case !asciiIdent.MatchString(id):
		return c.fail("non-ASCII or malformed identifier %q", id)
	case allowedBuiltins[id]:
		return true
	case strings.HasPrefix(id, "__"):
		return c.fail("dunder name %q", id)
	}
	if _, isMod := c.modules[id]; isMod {
		return c.fail("module %q used as a value", id)
	}
	if pythonBuiltinNames[id] {
		return c.fail("builtin %q is not allowlisted", id)
	}
	if !c.bound[id] {
		return c.fail("name %q is neither allowlisted nor bound by the script", id)
	}
	return true
}

func (c *pyChecker) stmts(list []ast.Stmt) bool {
	for _, s := range list {
		if !c.stmt(s) {
			return false
		}
	}
	return true
}

func (c *pyChecker) stmt(s ast.Stmt) bool {
	c.depth++
	defer func() { c.depth-- }()
	if c.depth > maxPythonDepth {
		return c.fail("python source nests too deeply")
	}
	switch n := s.(type) {
	case *ast.FunctionDef:
		return c.funcDef(n)
	case *ast.ClassDef:
		return c.classDef(n)
	case *ast.For:
		return c.expr(n.Iter) && c.target(n.Target) && c.stmts(n.Body) && c.stmts(n.Orelse)
	case *ast.While:
		return c.expr(n.Test) && c.stmts(n.Body) && c.stmts(n.Orelse)
	case *ast.If:
		return c.expr(n.Test) && c.stmts(n.Body) && c.stmts(n.Orelse)
	case *ast.Try:
		return c.tryStmt(n)
	}
	return c.simpleStmt(s)
}

func (c *pyChecker) simpleStmt(s ast.Stmt) bool {
	switch n := s.(type) {
	case *ast.Return:
		return c.optExpr(n.Value)
	case *ast.Delete:
		return c.targets(n.Targets)
	case *ast.Assign:
		return c.expr(n.Value) && c.targets(n.Targets)
	case *ast.AugAssign:
		return c.expr(n.Value) && c.target(n.Target)
	case *ast.Raise:
		return c.optExpr(n.Exc) && c.optExpr(n.Cause)
	case *ast.Assert:
		return c.expr(n.Test) && c.optExpr(n.Msg)
	case *ast.Import:
		return c.importStmt(n)
	case *ast.ImportFrom:
		return c.importFrom(n)
	case *ast.ExprStmt:
		return c.expr(n.Value)
	case *ast.Pass, *ast.Break, *ast.Continue:
		return true
	}
	return c.fail("statement %T is not allowlisted", s)
}

func (c *pyChecker) tryStmt(n *ast.Try) bool {
	if !c.stmts(n.Body) {
		return false
	}
	for _, h := range n.Handlers {
		if !c.optExpr(h.ExprType) || (h.Name != "" && !c.bindName(string(h.Name))) || !c.stmts(h.Body) {
			return false
		}
	}
	return c.stmts(n.Orelse) && c.stmts(n.Finalbody)
}

func (c *pyChecker) importStmt(n *ast.Import) bool {
	for _, al := range n.Names {
		name := string(al.Name)
		if !allowedModules[name] {
			return c.fail("import of %q is not allowlisted", name)
		}
		if al.AsName != "" && !asciiIdent.MatchString(string(al.AsName)) {
			return c.fail("malformed import alias %q", string(al.AsName))
		}
		c.imports++
	}
	return true
}

func (c *pyChecker) importFrom(n *ast.ImportFrom) bool {
	mod := string(n.Module)
	if n.Level != 0 || !allowedModules[mod] {
		return c.fail("from-import of %q is not allowlisted", mod)
	}
	for _, al := range n.Names {
		if !modulePairs[mod][string(al.Name)] {
			return c.fail("from %s import %s is not allowlisted", mod, string(al.Name))
		}
		if !c.bindName(aliasBinding(al)) {
			return false
		}
		c.imports++
	}
	return true
}

// classmethod is absent: its cls is the class itself, so cls.m(x) would call a method unbound.
var allowedDecorators = words("staticmethod property")

func (c *pyChecker) funcDef(n *ast.FunctionDef) bool {
	// A dunder method (__init__, __repr__) only binds a class attribute; it is never
	// reachable as a name, because nameLoad rejects every dunder.
	dunderMethod := c.inClass != nil && isDunder(string(n.Name))
	if !dunderMethod && !c.bindName(string(n.Name)) {
		return false
	}
	if !c.decorators(n.DecoratorList, true) {
		return false
	}
	prevSelf, prevClass := c.curSelf, c.inClass
	defer func() { c.curSelf, c.inClass = prevSelf, prevClass }()
	if prevClass != nil && *prevClass && len(n.Args.Args) > 0 && !hasStaticOrClassDecorator(n.DecoratorList) {
		first := string(n.Args.Args[0].Arg)
		if countBindings(n, first) == 1 {
			c.curSelf = first
		}
	}
	c.inClass = nil
	return c.arguments(n.Args) && c.optExpr(n.Returns) && c.stmts(n.Body)
}

func hasStaticOrClassDecorator(decs []ast.Expr) bool {
	for _, d := range decs {
		if nm, ok := d.(*ast.Name); ok && (nm.Id == "staticmethod" || nm.Id == "classmethod") {
			return true
		}
	}
	return false
}

// countBindings counts every site inside fn that binds name (parameters, assignments,
// loop targets, imports, nested defs); a method's self is trusted only if it has one.
func countBindings(fn *ast.FunctionDef, name string) int {
	count := 0
	ast.Walk(fn, func(n ast.Ast) bool {
		switch x := n.(type) {
		case *ast.Name:
			if x.Ctx != ast.Load && string(x.Id) == name {
				count++
			}
		case *ast.Arg:
			if x != nil && string(x.Arg) == name {
				count++
			}
		case *ast.FunctionDef:
			if x != fn && string(x.Name) == name {
				count++
			}
		case *ast.ClassDef:
			if string(x.Name) == name {
				count++
			}
		case *ast.ExceptHandler:
			if string(x.Name) == name {
				count++
			}
		case *ast.ImportFrom:
			for _, al := range x.Names {
				if aliasBinding(al) == name {
					count++
				}
			}
		case *ast.Import:
			for _, al := range x.Names {
				if aliasBinding(al) == name {
					count++
				}
			}
		}
		return true
	})
	return count
}

func (c *pyChecker) decorators(decs []ast.Expr, allowed bool) bool {
	for _, d := range decs {
		nm, ok := d.(*ast.Name)
		if !allowed || !ok || !allowedDecorators[string(nm.Id)] {
			return c.fail("decorator is not allowlisted")
		}
	}
	return true
}

func (c *pyChecker) classDef(n *ast.ClassDef) bool {
	if !c.bindName(string(n.Name)) || !c.decorators(n.DecoratorList, false) {
		return false
	}
	if len(n.Keywords) > 0 || n.Starargs != nil || n.Kwargs != nil {
		return c.fail("class keywords (metaclass) are not allowlisted")
	}
	plain := true
	for _, b := range n.Bases {
		if !c.expr(b) {
			return false
		}
		if nm, ok := b.(*ast.Name); !ok || !allowedBuiltins[string(nm.Id)] {
			plain = false
		}
	}
	prevSelf, prevClass := c.curSelf, c.inClass
	defer func() { c.curSelf, c.inClass = prevSelf, prevClass }()
	c.curSelf, c.inClass = "", &plain
	return c.stmts(n.Body)
}

func (c *pyChecker) arguments(a *ast.Arguments) bool {
	all := append(append([]*ast.Arg{}, a.Args...), a.Kwonlyargs...)
	if a.Vararg != nil {
		all = append(all, a.Vararg)
	}
	if a.Kwarg != nil {
		all = append(all, a.Kwarg)
	}
	for _, arg := range all {
		if !c.bindName(string(arg.Arg)) || !c.optExpr(arg.Annotation) {
			return false
		}
	}
	for _, d := range append(append([]ast.Expr{}, a.Defaults...), a.KwDefaults...) {
		if !c.optExpr(d) {
			return false
		}
	}
	return true
}

func (c *pyChecker) targets(list []ast.Expr) bool {
	for _, t := range list {
		if !c.target(t) {
			return false
		}
	}
	return true
}

// target checks an assignment, deletion, loop or comprehension target.
func (c *pyChecker) target(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.Name:
		return c.bindName(string(n.Id))
	case *ast.Tuple:
		return c.targets(n.Elts)
	case *ast.List:
		return c.targets(n.Elts)
	case *ast.Starred:
		return c.target(n.Value)
	case *ast.Subscript:
		return c.expr(n.Value) && c.slice(n.Slice)
	case *ast.Attribute:
		return c.storeAttr(n)
	}
	return c.fail("assignment target %T is not allowlisted", e)
}

// storeAttr allows setting attributes only on the method's own self.
func (c *pyChecker) storeAttr(n *ast.Attribute) bool {
	base, ok := n.Value.(*ast.Name)
	attr := string(n.Attr)
	if !ok || c.curSelf == "" || string(base.Id) != c.curSelf || !asciiIdent.MatchString(attr) || isDunder(attr) {
		return c.fail("attribute assignment .%s is only allowed on self", attr)
	}
	return true
}

func (c *pyChecker) optExpr(e ast.Expr) bool {
	return e == nil || c.expr(e)
}

func (c *pyChecker) exprs(list []ast.Expr) bool {
	for _, e := range list {
		if !c.expr(e) {
			return false
		}
	}
	return true
}

func (c *pyChecker) expr(e ast.Expr) bool {
	c.depth++
	defer func() { c.depth-- }()
	if c.depth > maxPythonDepth {
		return c.fail("python source nests too deeply")
	}
	switch n := e.(type) {
	case *ast.BoolOp:
		return c.exprs(n.Values)
	case *ast.BinOp:
		return c.expr(n.Left) && c.expr(n.Right)
	case *ast.UnaryOp:
		return c.expr(n.Operand)
	case *ast.Lambda:
		return c.arguments(n.Args) && c.expr(n.Body)
	case *ast.IfExp:
		return c.expr(n.Test) && c.expr(n.Body) && c.expr(n.Orelse)
	case *ast.Dict:
		return c.exprs(n.Keys) && c.exprs(n.Values)
	case *ast.Compare:
		return c.compare(n)
	case *ast.Call:
		return c.call(n)
	}
	return c.containerExpr(e)
}

func (c *pyChecker) containerExpr(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.Set:
		return c.exprs(n.Elts)
	case *ast.List:
		return c.loadSeq(n.Ctx, n.Elts)
	case *ast.Tuple:
		return c.loadSeq(n.Ctx, n.Elts)
	case *ast.ListComp:
		return c.comprehensions(n.Generators) && c.expr(n.Elt)
	case *ast.SetComp:
		return c.comprehensions(n.Generators) && c.expr(n.Elt)
	case *ast.GeneratorExp:
		return c.comprehensions(n.Generators) && c.expr(n.Elt)
	case *ast.DictComp:
		return c.comprehensions(n.Generators) && c.expr(n.Key) && c.expr(n.Value)
	case *ast.Yield:
		return c.optExpr(n.Value)
	case *ast.YieldFrom:
		return c.expr(n.Value)
	}
	return c.accessExpr(e)
}

func (c *pyChecker) accessExpr(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.Num, *ast.Str, *ast.Bytes, *ast.NameConstant, *ast.Ellipsis:
		return true
	case *ast.Attribute:
		return c.attribute(n)
	case *ast.Subscript:
		return c.expr(n.Value) && c.slice(n.Slice)
	case *ast.Starred:
		return c.expr(n.Value)
	case *ast.Name:
		if n.Ctx != ast.Load {
			return c.fail("unexpected name context for %q", string(n.Id))
		}
		if c.classes[string(n.Id)] && !c.callees[n] {
			return c.fail("class %q may only be instantiated", string(n.Id))
		}
		return c.nameLoad(string(n.Id))
	}
	return c.fail("expression %T is not allowlisted", e)
}

func (c *pyChecker) loadSeq(ctx ast.ExprContext, elts []ast.Expr) bool {
	if ctx != ast.Load {
		return c.fail("unexpected sequence context")
	}
	return c.exprs(elts)
}

func (c *pyChecker) comprehensions(gens []ast.Comprehension) bool {
	for _, g := range gens {
		if !c.expr(g.Iter) || !c.target(g.Target) || !c.exprs(g.Ifs) {
			return false
		}
	}
	return true
}

func (c *pyChecker) slice(s ast.Slicer) bool {
	switch n := s.(type) {
	case *ast.Index:
		return c.expr(n.Value)
	case *ast.Slice:
		return c.optExpr(n.Lower) && c.optExpr(n.Upper) && c.optExpr(n.Step)
	case *ast.ExtSlice:
		for _, d := range n.Dims {
			if !c.slice(d) {
				return false
			}
		}
		return true
	}
	return c.fail("subscript %T is not allowlisted", s)
}

// compare accepts the `__name__ == "__main__"` guard, the only use of a dunder name.
func (c *pyChecker) compare(n *ast.Compare) bool {
	if nm, ok := n.Left.(*ast.Name); ok && nm.Id == "__name__" {
		str, isStr := (*ast.Str)(nil), false
		if len(n.Comparators) == 1 {
			str, isStr = n.Comparators[0].(*ast.Str)
		}
		if len(n.Ops) != 1 || n.Ops[0] != ast.Eq || !isStr || string(str.S) != "__main__" {
			return c.fail("__name__ may only be compared to \"__main__\"")
		}
		return true
	}
	return c.expr(n.Left) && c.exprs(n.Comparators)
}

func (c *pyChecker) call(n *ast.Call) bool {
	if attr, ok := n.Func.(*ast.Attribute); ok {
		c.approveCallAttr(attr, n)
	}
	if nm, ok := n.Func.(*ast.Name); ok {
		c.callees[nm] = true
	}
	if !c.expr(n.Func) || !c.exprs(n.Args) || !c.optExpr(n.Starargs) || !c.optExpr(n.Kwargs) {
		return false
	}
	for _, k := range n.Keywords {
		if !asciiIdent.MatchString(string(k.Arg)) || !c.expr(k.Value) {
			return c.fail("malformed keyword argument")
		}
	}
	return true
}

// approveCallAttr admits method names that are safe on some receivers and mutating on
// others. replace and format need a provably-str receiver (a literal or a name only ever
// bound to one): shape alone is not enough, because the unbound Path.replace(p, dst)
// passes two positional arguments. copy takes no arguments (Path.copy needs a target);
// format also forbids attribute or index fields.
func (c *pyChecker) approveCallAttr(attr *ast.Attribute, n *ast.Call) {
	noStar := n.Starargs == nil && n.Kwargs == nil
	switch attr.Attr {
	case "replace":
		c.approved[attr] = noStar && len(n.Args) >= 2 && c.isStrReceiver(attr.Value)
	case "copy":
		c.approved[attr] = noStar && len(n.Args) == 0 && len(n.Keywords) == 0
	case "format":
		str, ok := attr.Value.(*ast.Str)
		c.approved[attr] = ok && safeFormatLiteral(string(str.S))
	}
}

func (c *pyChecker) isStrReceiver(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.Str:
		return true
	case *ast.Name:
		return c.strOnly[string(v.Id)]
	}
	return false
}

// safeFormatLiteral rejects str.format templates that could traverse attributes or
// items (`{0.__class__}`, `{x[0]}`) and any literal brace escapes, whose handling inside
// nested format specs is subtle.
func safeFormatLiteral(s string) bool {
	if strings.Contains(s, "{{") || strings.Contains(s, "}}") {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		field := s[i+1:]
		if end := strings.IndexAny(field, "!:}{"); end >= 0 {
			field = field[:end]
		}
		if strings.ContainsAny(field, ".[") {
			return false
		}
	}
	return true
}

func (c *pyChecker) attribute(n *ast.Attribute) bool {
	attr := string(n.Attr)
	if !asciiIdent.MatchString(attr) {
		return c.fail("malformed attribute %q", attr)
	}
	if n.Ctx != ast.Load {
		return c.fail("unexpected attribute context for .%s", attr)
	}
	if base, ok := n.Value.(*ast.Name); ok {
		if mod, isMod := c.modules[string(base.Id)]; isMod {
			if !modulePairs[mod][attr] {
				return c.fail("%s.%s is not allowlisted", mod, attr)
			}
			return true
		}
		if c.curSelf != "" && string(base.Id) == c.curSelf {
			if isDunder(attr) {
				return c.fail("self.%s is not allowlisted", attr)
			}
			return true
		}
	}
	if !c.expr(n.Value) {
		return false
	}
	switch attr {
	case "replace", "copy", "format":
		if !c.approved[n] {
			return c.fail(".%s is only allowed in its string/list form", attr)
		}
		return true
	}
	if !safeMethods[attr] {
		return c.fail("attribute .%s is not allowlisted", attr)
	}
	return true
}
