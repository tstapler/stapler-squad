package classifier

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// ArgLiteral is the shell-resolved value of one command argument.
type ArgLiteral struct {
	Value string
	// OK is false when the argument contains an expansion, $'..' or $".." quoting, or
	// any construct whose value is not statically known.
	OK bool
}

// literalHeredocBody returns the heredoc body only when it is exactly what the program
// reads: every part is literal text and, for an unquoted delimiter, no backslash is
// present (the shell would process \$, \\ and \<newline> before the program sees them).
// A body containing $VAR, $(cmd) or backticks is shell-expanded, so "" is returned.
func literalHeredocBody(redir *syntax.Redirect) string {
	if redir.Hdoc == nil {
		return ""
	}
	quotedDelim := false
	if redir.Word != nil {
		for _, part := range redir.Word.Parts {
			lit, ok := part.(*syntax.Lit)
			if !ok || strings.Contains(lit.Value, `\`) {
				quotedDelim = true
			}
		}
	}
	var sb strings.Builder
	for _, part := range redir.Hdoc.Parts {
		lit, ok := part.(*syntax.Lit)
		if !ok || (!quotedDelim && strings.Contains(lit.Value, `\`)) {
			return ""
		}
		sb.WriteString(lit.Value)
	}
	return sb.String()
}

// literalWordValue resolves a shell word made only of literal text and plain quotes to
// the exact string the program receives; any expansion reports ok=false.
func literalWordValue(w *syntax.Word) (string, bool) {
	var sb strings.Builder
	for i, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if i == 0 && strings.HasPrefix(p.Value, "=") || !unquotedLitIsInert(p.Value) {
				return "", false
			}
			sb.WriteString(unescapeShellLit(p.Value, false))
		case *syntax.SglQuoted:
			if p.Dollar {
				return "", false
			}
			sb.WriteString(p.Value)
		case *syntax.DblQuoted:
			v, ok := doubleQuotedLiteral(p)
			if !ok {
				return "", false
			}
			sb.WriteString(v)
		default:
			return "", false
		}
	}
	return sb.String(), true
}

// unquotedLitIsInert reports whether unquoted literal text reaches the program
// unchanged. Backslash-escaped characters are inert; any unescaped character that bash
// or zsh may expand, glob, drop (`#` comments) or treat specially is not: brace `{`,
// glob `* ? [`, tilde `~`, `$`, backtick, history `!`, zsh `^` and `#`, and the
// separators/operators `; & | < > ( ) newline`. A word-initial `=` (zsh `=cmd`) is
// rejected by the caller.
func unquotedLitIsInert(v string) bool {
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '\\':
			i++
		case '{', '*', '?', '[', '~', '$', '`', '!', '^', '#', ';', '&', '|', '<', '>', '(', ')', '\n':
			return false
		}
	}
	return true
}

func doubleQuotedLiteral(p *syntax.DblQuoted) (string, bool) {
	if p.Dollar {
		return "", false
	}
	var sb strings.Builder
	for _, dp := range p.Parts {
		lit, ok := dp.(*syntax.Lit)
		if !ok {
			return "", false
		}
		sb.WriteString(unescapeShellLit(lit.Value, true))
	}
	return sb.String(), true
}

// unescapeShellLit removes shell backslash escapes. Unquoted, a backslash drops itself
// and a backslash-newline pair vanishes; inside double quotes only \$ \` \" \\ and
// backslash-newline are escapes.
func unescapeShellLit(v string, inDouble bool) string {
	if !strings.Contains(v, `\`) {
		return v
	}
	var sb strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] != '\\' || i+1 >= len(v) {
			sb.WriteByte(v[i])
			continue
		}
		next := v[i+1]
		switch {
		case next == '\n':
			i++
		case !inDouble || next == '$' || next == '`' || next == '"' || next == '\\':
			sb.WriteByte(next)
			i++
		default:
			sb.WriteByte(v[i])
		}
	}
	return sb.String()
}

// redirectTouchesFile reports whether a redirect opens a file other than /dev/null.
func redirectTouchesFile(op syntax.RedirOperator, target string) bool {
	switch op {
	case syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
		return false
	case syntax.DplOut, syntax.DplIn:
		// `>&2` and `<&-` duplicate or close a descriptor; `>&out.txt` writes a file.
		return !fdDupTarget.MatchString(target)
	}
	return target != "/dev/null"
}

var fdDupTarget = regexp.MustCompile(`^([0-9]+-?|-)$`)

// groupFileRedirects maps every command inside a redirected group (a subshell, brace
// group, loop or conditional) to the file redirects of that group, since the shell
// applies `( cmd ) > file` to cmd although the redirect is not on cmd's own statement.
func groupFileRedirects(root syntax.Node) map[*syntax.CallExpr][]string {
	out := map[*syntax.CallExpr][]string{}
	printer := syntax.NewPrinter()
	syntax.Walk(root, func(node syntax.Node) bool {
		stmt, ok := node.(*syntax.Stmt)
		if !ok || stmt.Cmd == nil || len(stmt.Redirs) == 0 {
			return true
		}
		if _, isCall := stmt.Cmd.(*syntax.CallExpr); isCall {
			return true
		}
		var targets []string
		for _, redir := range stmt.Redirs {
			var sb strings.Builder
			if redir.Word != nil && printer.Print(&sb, redir.Word) == nil && redirectTouchesFile(redir.Op, stripOuterQuotes(sb.String())) {
				targets = append(targets, stripOuterQuotes(sb.String()))
			}
		}
		if len(targets) == 0 {
			return true
		}
		syntax.Walk(stmt.Cmd, func(inner syntax.Node) bool {
			if call, isCall := inner.(*syntax.CallExpr); isCall {
				out[call] = append(out[call], targets...)
			}
			return true
		})
		return true
	})
	return out
}
