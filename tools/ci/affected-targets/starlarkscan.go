package main

import (
	"sort"
	"strings"
)

// scanString returns the end index (exclusive, clamped to len(src)) of the string literal opening at src[i],
// honouring backslash escapes and triple quotes. An unterminated literal ends at len(src).
func scanString(src string, i int) int {
	q := src[i : i+1]
	if strings.HasPrefix(src[i:], strings.Repeat(q, 3)) {
		q = strings.Repeat(q, 3)
	}
	for j := i + len(q); j < len(src); j++ {
		switch {
		case src[j] == '\\':
			j++
		case strings.HasPrefix(src[j:], q):
			return j + len(q)
		}
	}
	return len(src)
}

// stripStarlark removes comments and the contents of string literals, so identifier checks see only code.
func stripStarlark(src string) string {
	var b strings.Builder
	for i := 0; i < len(src); i++ {
		switch c := src[i]; {
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case c == '"' || c == '\'':
			i = scanString(src, i) - 1
			b.WriteString(`""`)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// statementsCalling returns the sorted, whitespace- and comment-free text of every top-level statement whose
// callee is in names, whole statements even when they span lines.
func statementsCalling(src string, names map[string]bool) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	flush := func() {
		if t := cur.String(); t != "" {
			if i := strings.IndexByte(t, '('); i > 0 && names[t[:i]] {
				out = append(out, t)
			}
		}
		cur.Reset()
	}
	for i := 0; i < len(src); i++ {
		switch c := src[i]; {
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			i--
		case c == '"' || c == '\'':
			end := scanString(src, i)
			cur.WriteString(src[i:end])
			i = end - 1
		case c == '(' || c == '[' || c == '{':
			depth++
			cur.WriteByte(c)
		case c == ')' || c == ']' || c == '}':
			depth--
			cur.WriteByte(c)
		case c == '\n' && depth <= 0:
			flush()
			depth = 0
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	sort.Strings(out)
	return out
}

// firstString returns the first string literal's contents in a statement, "" when there is none.
func firstString(stmt string) string {
	for i := 0; i < len(stmt); i++ {
		if stmt[i] == '"' || stmt[i] == '\'' {
			end := scanString(stmt, i)
			lit := stmt[i:end]
			lit = strings.Trim(lit, `"'`)
			return lit
		}
	}
	return ""
}
