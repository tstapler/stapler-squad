package sshconfig

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const maxIncludeDepth = 16

// scanResult is what the config pre-scan learns without evaluating anything.
type scanResult struct {
	hostPatterns [][]string // one entry per Host line
	files        []fileStamp
	matchExec    bool
}

type fileStamp struct {
	path  string
	mtime time.Time
	size  int64
}

// scanner reads Host and Match lines only, following Include. It never evaluates Match.
type scanner struct {
	home string
	stat func(string) (os.FileInfo, error)
	open func(string) (*os.File, error)
	glob func(string) ([]string, error)
}

func (s scanner) scan(root string) (scanResult, error) {
	var res scanResult
	seen := map[string]bool{}
	if err := s.scanFile(root, 0, &res, seen, true); err != nil {
		return res, err
	}
	return res, nil
}

func (s scanner) scanFile(path string, depth int, res *scanResult, seen map[string]bool, required bool) error {
	if depth > maxIncludeDepth || seen[path] {
		return nil
	}
	seen[path] = true
	info, err := s.stat(path)
	if err != nil {
		if os.IsNotExist(err) && !required {
			return nil
		}
		if os.IsNotExist(err) {
			res.files = append(res.files, fileStamp{path: path})
			return nil
		}
		return err
	}
	f, err := s.open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	res.files = append(res.files, fileStamp{path: path, mtime: info.ModTime(), size: info.Size()})
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		key, args := splitDirective(sc.Text())
		switch key {
		case "host":
			res.hostPatterns = append(res.hostPatterns, args)
		case "match":
			if matchHasExec(args) {
				res.matchExec = true
			}
		case "include":
			for _, pattern := range args {
				for _, p := range s.expandInclude(pattern) {
					if err := s.scanFile(p, depth+1, res, seen, false); err != nil {
						return err
					}
				}
			}
		}
	}
	return sc.Err()
}

func (s scanner) expandInclude(pattern string) []string {
	pattern = expandTilde(pattern, s.home)
	if !filepath.IsAbs(pattern) {
		pattern = filepath.Join(s.home, ".ssh", pattern)
	}
	matches, err := s.glob(pattern)
	if err != nil {
		return nil
	}
	sort.Strings(matches)
	return matches
}

func expandTilde(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

// matchOneArg lists Match criteria that take one argument; the rest (all, canonical, final) take none.
var matchOneArg = map[string]bool{
	"host": true, "originalhost": true, "user": true, "localuser": true,
	"localnetwork": true, "tagged": true, "exec": true, "sessiontype": true, "command": true,
}

// matchHasExec reports whether a Match line carries an exec criterion, negated or not.
func matchHasExec(args []string) bool {
	for i := 0; i < len(args); i++ {
		crit := strings.TrimPrefix(strings.ToLower(args[i]), "!")
		if crit == "exec" {
			return true
		}
		if matchOneArg[crit] {
			i++
		}
	}
	return false
}

// splitDirective splits one config line into a lower-cased keyword and its arguments. It honors
// double quotes and the keyword=value form and drops comments.
func splitDirective(line string) (string, []string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", nil
	}
	toks := tokenize(line)
	if len(toks) == 0 {
		return "", nil
	}
	key := toks[0]
	rest := toks[1:]
	if k, v, ok := strings.Cut(key, "="); ok {
		key = k
		if v != "" {
			rest = append([]string{v}, rest...)
		}
	}
	if len(rest) > 0 && rest[0] == "=" {
		rest = rest[1:]
	} else if len(rest) > 0 && strings.HasPrefix(rest[0], "=") {
		rest[0] = strings.TrimPrefix(rest[0], "=")
	}
	return strings.ToLower(key), rest
}

func tokenize(line string) []string {
	var toks []string
	var cur strings.Builder
	inQuote, has := false, false
	flush := func() {
		if has {
			toks = append(toks, cur.String())
			cur.Reset()
			has = false
		}
	}
	for _, r := range line {
		switch {
		case r == '"':
			inQuote = !inQuote
			has = true
		case inQuote:
			cur.WriteRune(r)
			has = true
		case r == ' ' || r == '\t':
			flush()
		case r == '#' && !has:
			flush()
			return toks
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	flush()
	return toks
}

// hostMatches reports whether alias matches one Host line's patterns: some positive pattern
// matches and no negated one does.
func hostMatches(patterns []string, alias string) bool {
	matched := false
	for _, p := range patterns {
		if strings.HasPrefix(p, "!") {
			if globMatch(p[1:], alias) {
				return false
			}
			continue
		}
		if globMatch(p, alias) {
			matched = true
		}
	}
	return matched
}

// isCatchAll is a pattern with no literal character, such as "*". Matching it proves nothing about
// the alias being an operator-defined name, so it does not count towards membership.
func isCatchAll(p string) bool { return strings.Trim(p, "*?") == "" }

func hasLiteralMatch(patterns []string, alias string) bool {
	var real []string
	for _, p := range patterns {
		if strings.HasPrefix(p, "!") || !isCatchAll(p) {
			real = append(real, p)
		}
	}
	return hostMatches(real, alias)
}

func globMatch(pattern, s string) bool {
	pattern, s = strings.ToLower(pattern), strings.ToLower(s)
	var rec func(p, s string) bool
	rec = func(p, s string) bool {
		for len(p) > 0 {
			switch p[0] {
			case '*':
				for len(p) > 0 && p[0] == '*' {
					p = p[1:]
				}
				if p == "" {
					return true
				}
				for i := 0; i <= len(s); i++ {
					if rec(p, s[i:]) {
						return true
					}
				}
				return false
			case '?':
				if s == "" {
					return false
				}
				p, s = p[1:], s[1:]
			default:
				if s == "" || s[0] != p[0] {
					return false
				}
				p, s = p[1:], s[1:]
			}
		}
		return s == ""
	}
	return rec(pattern, s)
}

// concreteAliases lists Host names that contain no wildcard or negation, sorted and de-duplicated.
func concreteAliases(hostPatterns [][]string) []string {
	set := map[string]bool{}
	for _, line := range hostPatterns {
		for _, p := range line {
			if strings.HasPrefix(p, "!") || strings.ContainsAny(p, "*?") {
				continue
			}
			set[p] = true
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
