package classifier

import (
	"fmt"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// A command that runs python -c or python - is auto-allowed only when the whole command
// has a shape in which nothing else can plant code for the interpreter to import, feed
// its stdin, or change what `python3` resolves to. The shell (zsh especially) can do many
// things around a python call that the script analyzer never sees: a bare redirect writes
// a file (NULLCMD), a pipe plus a heredoc concatenates onto stdin (MULTIOS), an assignment
// or export poisons PATH/PYTHONPATH, a glob qualifier executes code. So the gate is a
// whitelist over the shell AST: `&&`, `||`, `;` and pipes joining plain-word commands
// from a tiny set that cannot write or execute regardless of flags, plus the python call.

// plantFreePrograms are the only non-python commands allowed beside a python call. printf
// and test are excluded: in bash `printf -v 'a[$(cmd)]'` and `test -v 'a[$(cmd)]'` evaluate
// the subscript, and printf -v assigns variables such as PATH.
var plantFreePrograms = words("cd pwd ls true false echo")

// allowedPythonPaths are the only path-qualified interpreter spellings accepted; a bare
// name resolves through PATH, any other path may be a repo-local fake.
var allowedPythonPaths = words("/usr/bin/python3 /usr/bin/python /opt/homebrew/bin/python3 /opt/homebrew/bin/python")

var lsFlag = regexp.MustCompile(`^-[laAh1R]+$`)

// runsPythonScript reports whether sub is a python interpreter running -c code or stdin.
func runsPythonScript(sub ParsedCommand) bool {
	switch detectPythonMode(sub.Program, sub.Args) {
	case "inline", "inline-multiline", "stdin":
		return true
	}
	return false
}

// guardPythonRun downgrades an AutoAllow for a Bash command that runs a python script
// inside a shell shape the gate does not recognise.
func guardPythonRun(payload PermissionRequestPayload, res ClassificationResult) ClassificationResult {
	if !strings.EqualFold(payload.ToolName, "Bash") {
		return res
	}
	cmd, _ := payload.ToolInput["command"].(string)
	if res.Decision == Escalate {
		return hintMissingIsolatedFlag(cmd, res)
	}
	if res.Decision != AutoAllow {
		return res
	}
	// A command mvdan cannot parse is split by text, which drops arguments; a python call
	// hidden in it would be judged per fragment without the shell gate. Fail closed.
	if _, err := syntax.NewParser().Parse(strings.NewReader(cmd), ""); err != nil && mentionsPython(cmd) {
		return ClassificationResult{
			Decision:  Escalate,
			RiskLevel: RiskMedium,
			Reason:    "Unparseable command containing python; escalated for manual review.",
		}
	}
	runs := false
	for _, sub := range ExtractAllCommands(cmd) {
		// A wrapper (timeout, env, nice, xargs, sudo, command, nohup, rtk, ...) is classified
		// through a quote-stripped inner string that no python check sees, so python behind
		// one is never auto-allowed. Nested wrappers keep the python word in the outer args.
		if ExtractInnerCommand(sub.Program, sub.Args) != "" && mentionsPython(strings.Join(sub.Args, " ")) {
			return ClassificationResult{
				Decision:  Escalate,
				RiskLevel: RiskMedium,
				Reason:    "Python run behind a wrapper command (" + sub.Program + ") is not auto-approved; escalated for manual review.",
			}
		}
		if !runsPythonScript(sub) {
			continue
		}
		runs = true
		// Compound sub-commands are classified from a quote-stripped re-parse (Raw); judge
		// the script the shell really passes, from the original parse, before trusting that.
		if !pythonCommandIsSafe(sub) {
			return ClassificationResult{
				Decision:  Escalate,
				RiskLevel: RiskMedium,
				Reason:    "Python script in a compound command did not pass the allowlist as the shell passes it; escalated for manual review.",
			}
		}
	}
	if !runs {
		return res
	}
	if reason := pythonRunShapeProblem(cmd); reason != "" {
		return ClassificationResult{
			Decision:  Escalate,
			RiskLevel: RiskMedium,
			Reason:    "Python script run in a shell shape that is not auto-approved (" + reason + "); escalated for manual review.",
		}
	}
	return res
}

var pythonWordHidden = strings.NewReplacer(`'`, "", `"`, "", "\\", "", "$", "", "{", "", "}", "", "`", "")

// mentionsPython reports whether text may name a python interpreter, ignoring quoting
// and expansion punctuation that could split or hide the word.
func mentionsPython(cmd string) bool {
	t := strings.ToLower(pythonWordHidden.Replace(cmd))
	return strings.Contains(t, "python") || strings.Contains(t, "pypy")
}

// hintMissingIsolatedFlag tells the user why a script that passed the analyzer still
// escalated when the only problem is a missing -I.
func hintMissingIsolatedFlag(cmd string, res ClassificationResult) ClassificationResult {
	for _, sub := range ExtractAllCommands(cmd) {
		if runsPythonScript(sub) && !pythonCommandSafe(sub, true) && pythonCommandSafe(sub, false) {
			res.Reason += " Python is not run in isolated mode: add -I (isolated mode) to auto-approve."
			return res
		}
	}
	return res
}

// pythonRunShapeProblem returns "" when cmd is a chain of allowed commands, else why not.
func pythonRunShapeProblem(cmd string) string {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		return "unparseable"
	}
	problem := ""
	var visit func(s *syntax.Stmt, inPipe bool)
	visit = func(s *syntax.Stmt, inPipe bool) {
		if problem != "" {
			return
		}
		if s.Background || s.Coprocess || s.Negated {
			problem = "background, coproc or negated statement"
			return
		}
		switch c := s.Cmd.(type) {
		case *syntax.CallExpr:
			problem = callShapeProblem(s, c, inPipe)
		case *syntax.BinaryCmd:
			pipe := c.Op == syntax.Pipe || c.Op == syntax.PipeAll
			if !pipe && c.Op != syntax.AndStmt && c.Op != syntax.OrStmt {
				problem = "unsupported operator"
				return
			}
			if len(s.Redirs) > 0 {
				problem = "redirect on a command chain"
				return
			}
			visit(c.X, inPipe || pipe)
			visit(c.Y, inPipe || pipe)
		default:
			problem = fmt.Sprintf("%T is not an allowed construct", s.Cmd)
		}
	}
	for _, st := range f.Stmts {
		visit(st, false)
	}
	return problem
}

func callShapeProblem(s *syntax.Stmt, c *syntax.CallExpr, inPipe bool) string {
	if len(c.Assigns) > 0 {
		return "variable assignment"
	}
	if len(c.Args) == 0 {
		return "statement without a command"
	}
	vals := make([]string, len(c.Args))
	for i, w := range c.Args {
		v, ok := literalWordValue(w)
		if !ok {
			return "a word is not a plain literal"
		}
		vals[i] = v
	}
	prog, args := vals[0], vals[1:]
	if base := prog[strings.LastIndex(prog, "/")+1:]; isPythonProgram(base) {
		return pythonCallProblem(s, prog, base, args, inPipe)
	}
	return plantFreeProblem(s, prog, args)
}

// pythonCallProblem judges a python interpreter call: -c, or - with one fd-0 heredoc.
func pythonCallProblem(s *syntax.Stmt, prog, base string, args []string, inPipe bool) string {
	if strings.Contains(prog, "/") && !allowedPythonPaths[prog] {
		return "path-qualified interpreter"
	}
	switch detectPythonMode(base, args) {
	case "inline", "inline-multiline":
		return ""
	case "stdin":
		if inPipe {
			return "python reading stdin inside a pipeline"
		}
		if len(s.Redirs) != 1 || s.Redirs[0].Op != syntax.Hdoc || (s.Redirs[0].N != nil && s.Redirs[0].N.Value != "0") {
			return "python stdin is not a single fd-0 heredoc"
		}
		return ""
	}
	return "python invocation other than -c or stdin"
}

// plantFreeProblem judges a non-python command: only the plant-free set, no redirects.
func plantFreeProblem(s *syntax.Stmt, prog string, args []string) string {
	if strings.Contains(prog, "/") || !plantFreePrograms[prog] {
		return "command " + prog + " is not in the plant-free set"
	}
	if len(s.Redirs) > 0 {
		return "redirect on " + prog
	}
	switch prog {
	case "ls":
		for _, a := range args {
			if strings.HasPrefix(a, "-") && !lsFlag.MatchString(a) {
				return "ls flag"
			}
		}
	case "pwd", "true", "false":
		if len(args) > 0 {
			return prog + " takes no arguments here"
		}
	case "cd":
		if len(args) != 1 {
			return "cd takes exactly one literal directory"
		}
	}
	return ""
}
