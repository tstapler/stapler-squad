package domainage

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Target-path rules. A command that writes is judged silent only when it writes to a plain
// relative path inside the working tree, or under /tmp or $TMPDIR: not through "..", a dot
// directory (.git, .ssh, .config, .bashrc and the like), "~", $HOME, or a name the shell
// expands. This is best effort: it asks about locations that commonly hold code or
// configuration, and does not try to follow values the shell computes.

// repoCodePath is a Go test file, which a later go command runs.
var repoCodePath = regexp.MustCompile(`_test\.go$`)

// safeStaticTarget accepts a path with no shell expansion.
func safeStaticTarget(p string) bool {
	if p == "/dev/null" {
		return true
	}
	if strings.HasPrefix(p, "~") || repoCodePath.MatchString(p) {
		return false
	}
	if strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "/tmp/") {
		return false
	}
	for _, component := range strings.Split(p, "/") {
		if component == ".." || (component != "." && strings.HasPrefix(component, ".")) {
			return false
		}
	}
	return true
}

var tmpdirTail = regexp.MustCompile(`^(?:/[A-Za-z0-9_+@%-][A-Za-z0-9._+@%-]*)+$`)

// loneVariable reports the name of the one plain expansion a word consists of, and, for a
// word that is $TMPDIR followed only by literal text, that text.
func loneVariable(parts []syntax.WordPart) (name, tmpdirTail string) {
	if len(parts) == 1 {
		if q, ok := parts[0].(*syntax.DblQuoted); ok {
			parts = q.Parts
		}
	}
	if len(parts) == 0 {
		return "", ""
	}
	p, ok := parts[0].(*syntax.ParamExp)
	if !ok || p.Param == nil || p.Exp != nil || p.Slice != nil || p.Repl != nil || p.Excl || p.Length || p.Width || p.IsSet || p.Index != nil || p.Names != 0 {
		return "", ""
	}
	if len(parts) == 1 {
		return p.Param.Value, ""
	}
	if p.Param.Value != "TMPDIR" {
		return "", ""
	}
	var tail strings.Builder
	for _, rest := range parts[1:] {
		lit, ok := rest.(*syntax.Lit)
		if !ok {
			return "", ""
		}
		tail.WriteString(lit.Value)
	}
	return "", tail.String()
}

// safeDynamicTarget accepts a single bare variable, or $TMPDIR followed by a literal tail,
// when nothing in the command assigns that variable.
func (r *reader) safeDynamicTarget(w word) bool {
	switch {
	case w.ansiC:
		return false
	case w.variable != "":
		return !r.assigned[w.variable]
	case w.tmpdirTail != "" && tmpdirTail.MatchString(w.tmpdirTail):
		return !r.assigned["TMPDIR"]
	}
	return false
}

// writeTarget leaves the command Unverified unless w names a safe place to write.
func (r *reader) writeTarget(w word) {
	if w.dynamic && !r.safeDynamicTarget(w) || !w.dynamic && !safeStaticTarget(w.text) {
		r.hosts.unverify()
	}
}

// directoryTarget is the lighter check for cd: going up is fine, entering a dot directory
// or one the shell computes is not.
func (r *reader) directoryTarget(w word) {
	if w.dynamic {
		if !r.safeDynamicTarget(w) {
			r.hosts.unverify()
		}
		return
	}
	for _, component := range strings.Split(w.text, "/") {
		if component != "." && component != ".." && strings.HasPrefix(component, ".") {
			r.hosts.unverify()
			return
		}
	}
}

// operands returns the words that are not options.
func operands(args []word) []word {
	var out []word
	for _, a := range args {
		if !strings.HasPrefix(a.text, "-") || a.text == "-" {
			out = append(out, a)
		}
	}
	return out
}

// pathProgram checks the path operands of cp, mv, touch, mkdir, chmod and cd.
func (r *reader) pathProgram(name string, args []word) {
	ops := operands(args)
	if name == "chmod" && len(ops) > 0 {
		ops = ops[1:] // the mode
	}
	for _, w := range ops {
		if name == "cd" {
			r.directoryTarget(w)
		} else {
			r.writeTarget(w)
		}
	}
}

// redirect judges a redirection: output redirections by their target, input ones only for
// bash's network device files, and here-documents not at all.
func (r *reader) redirect(n *syntax.Redirect) {
	if n.Word == nil {
		return
	}
	w := newWord(n.Word)
	switch n.Op {
	case syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
	case syntax.RdrIn:
		if opensSocket(w) {
			r.hosts.unverify()
		}
	default:
		r.writeTarget(w)
	}
}

// opensSocket reports whether a redirection target is, or could expand to, bash's
// /dev/tcp or /dev/udp.
func opensSocket(w word) bool {
	if socketPath.MatchString(w.text) {
		return true
	}
	return w.dynamic && (w.ansiC || strings.HasPrefix(w.text, "/dev") || socketSegment.MatchString(w.text))
}

var socketSegment = regexp.MustCompile(`/(?:tcp|udp)\b`)

// numericExpr leaves the command alone only when e is a number or absent.
func (r *reader) numericExpr(e syntax.ArithmExpr) {
	if e != nil {
		r.numericOnly(e)
	}
}

// checkParam asks about parameter expansions that evaluate a variable's value as code or
// as a variable name: transforms (@P, @E, @A, @a), indirection, and a slice or subscript
// that is not a number.
func (r *reader) checkParam(p *syntax.ParamExp) {
	if (p.Excl && p.Names == 0) || (p.Exp != nil && p.Exp.Op == syntax.OtherParamOps) {
		r.hosts.unverify()
	}
	if p.Slice != nil {
		r.numericExpr(p.Slice.Offset)
		r.numericExpr(p.Slice.Length)
	}
	r.numericExpr(p.Index)
}

// harmlessEnvironment are the variables an assignment may set without asking.
var harmlessEnvironment = map[string]bool{
	"CI": true, "NO_COLOR": true, "FORCE_COLOR": true, "GOOS": true, "GOARCH": true, "CGO_ENABLED": true,
	"TZ": true, "LANG": true, "LC_ALL": true, "DEBUG": true, "NODE_ENV": true,
	"TEST": true, "TESTING": true, "TEST_VERBOSE": true, "VERBOSE": true,
}

// collectAssigned records every variable the command assigns, so a bare variable used as a
// target is trusted only when the command does not set it.
func (r *reader) collectAssigned(file *syntax.File) {
	syntax.Walk(file, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.Assign:
			if x.Name != nil {
				r.assigned[x.Name.Value] = true
			}
		case *syntax.WordIter:
			if x.Name != nil {
				r.assigned[x.Name.Value] = true
			}
		}
		return true
	})
}

// clientOutputOptions are the options of each client that name a file to write.
var clientOutputOptions = map[string]map[string]bool{
	"curl": {"o": true, "D": true, "c": true, "output": true, "dump-header": true, "cookie-jar": true, "output-dir": true},
	"wget": {"O": true, "P": true, "o": true, "output-document": true, "directory-prefix": true, "output-file": true},
}

// clientTargets runs the file a client is told to write through writeTarget.
func (r *reader) clientTargets(name string, args []word, known options) {
	outputs := clientOutputOptions[name]
	for i := 0; i < len(args); i++ {
		text := args[i].text
		switch {
		case strings.HasPrefix(text, "--"):
			option, value, attached := strings.Cut(text[2:], "=")
			if !outputs[option] {
				i += skipValue(known, "--"+option, attached)
				continue
			}
			if attached {
				r.writeTarget(word{text: value, dynamic: args[i].dynamic})
			} else if i+1 < len(args) {
				r.writeTarget(args[i+1])
				i++
			}
		case strings.HasPrefix(text, "-") && len(text) > 1:
			i += r.shortOutput(args, i, outputs, known)
		}
	}
}

// skipValue is 1 when an option that was not attached with "=" takes the next argument.
func skipValue(known options, option string, attached bool) int {
	if arity, ok := known[option]; ok && arity == 1 && !attached {
		return 1
	}
	return 0
}

// shortOutput reads a bundle of short options starting at args[i] and returns how many
// following arguments it used.
func (r *reader) shortOutput(args []word, i int, outputs map[string]bool, known options) int {
	text := args[i].text
	for k := 1; k < len(text); k++ {
		option := string(text[k])
		isOutput := outputs[option]
		if !isOutput && known["-"+option] == 0 {
			continue
		}
		if k < len(text)-1 { // the rest of the bundle is the value
			if isOutput {
				r.writeTarget(word{text: text[k+1:], dynamic: args[i].dynamic})
			}
			return 0
		}
		if i+1 >= len(args) {
			return 0
		}
		if isOutput {
			r.writeTarget(args[i+1])
		}
		return 1
	}
	return 0
}
