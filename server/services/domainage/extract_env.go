package domainage

import (
	"path/filepath"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// mutations records which variables a command may change before a host reads them.
type mutations struct {
	all   bool // the command can run code this analysis cannot see
	names map[string]bool
}

func (m *mutations) mark(name string) {
	if m.names == nil {
		m.names = map[string]bool{}
	}
	m.names[name] = true
}

// programs that run other code, or whose effect on variables is not tracked here.
var (
	opaquePrograms = map[string]bool{
		"eval": true, "source": true, ".": true, "xargs": true, "let": true, "coproc": true,
		"bash": true, "sh": true, "zsh": true, "dash": true, "ksh": true, "fish": true, "ash": true,
	}
	// programs whose plain arguments name the variables they set.
	assigningPrograms = map[string]bool{"read": true, "getopts": true, "mapfile": true, "readarray": true, "unset": true}
)

// analyseMutations reports the variables command may change. A command that does not
// parse, or that can run code it does not show, may change any of them.
func analyseMutations(command string) mutations {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return mutations{all: true}
	}
	var m mutations
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Assign:
			if n.Name != nil {
				m.mark(n.Name.Value)
			}
		case *syntax.ForClause:
			if loop, ok := n.Loop.(*syntax.WordIter); ok && loop.Name != nil {
				m.mark(loop.Name.Value)
			}
		case *syntax.ArithmCmd, *syntax.ArithmExp, *syntax.LetClause:
			m.all = true // assignments inside arithmetic are not tracked
		case *syntax.ParamExp:
			if n.Exp != nil && (n.Exp.Op == syntax.AssignUnset || n.Exp.Op == syntax.AssignUnsetOrNull) && n.Param != nil {
				m.mark(n.Param.Value)
			}
		case *syntax.Redirect:
			if n.Op == syntax.Hdoc || n.Op == syntax.DashHdoc {
				m.all = true // a heredoc is usually the body of some interpreter
			}
		case *syntax.DeclClause:
			for _, arg := range n.Args {
				if arg.Name == nil && arg.Value != nil && strings.HasPrefix(wordText(arg.Value, nil), "-n") {
					m.all = true // declare -n makes one name an alias of another
				}
			}
		case *syntax.CallExpr:
			m.markCall(n)
		}
		return true
	})
	return m
}

func (m *mutations) markCall(call *syntax.CallExpr) {
	if len(call.Args) == 0 {
		return
	}
	words := make([]string, len(call.Args))
	for i, w := range call.Args {
		words[i] = wordText(w, nil)
	}
	program := filepath.Base(words[0])
	switch {
	case opaquePrograms[program]:
		m.all = true
	case assigningPrograms[program]:
		for _, w := range words[1:] {
			if !strings.HasPrefix(w, "-") {
				m.mark(strings.TrimSpace(w))
			}
		}
	case program == "printf":
		for i, w := range words[:len(words)-1] {
			if w == "-v" {
				m.mark(words[i+1])
			}
		}
	}
	for _, w := range words[1:] { // env NAME=value cmd, and similar wrappers
		if name, _, found := strings.Cut(w, "="); found && isVarName(name) {
			m.mark(name)
		}
	}
}

var varName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func isVarName(s string) bool { return varName.MatchString(s) }

// lookup returns a variable's value from env unless the command may change it.
type lookup func(name string) (string, bool)

func (m mutations) lookupIn(env map[string]string) lookup {
	if m.all || len(env) == 0 {
		return nil
	}
	return func(name string) (string, bool) {
		if m.names[name] {
			return "", false
		}
		value, ok := env[name]
		return value, ok
	}
}

var varRef = regexp.MustCompile(`\$(?:\{([A-Za-z_][A-Za-z0-9_]*)\}|([A-Za-z_][A-Za-z0-9_]*))`)

// expandText substitutes the variables lookup can answer, leaving every other
// reference as written.
func expandText(text string, get lookup) string {
	if get == nil {
		return text
	}
	return varRef.ReplaceAllStringFunc(text, func(ref string) string {
		sub := varRef.FindStringSubmatch(ref)
		name := sub[1] + sub[2]
		if value, ok := get(name); ok {
			return value
		}
		return ref
	})
}

// plainRef reports whether p is a bare $NAME or ${NAME}, with no operator.
func plainRef(p *syntax.ParamExp) bool {
	return p.Param != nil && p.Exp == nil && p.Index == nil && p.Slice == nil && p.Repl == nil &&
		!p.Length && !p.Excl && !p.Width && p.Names == 0
}
