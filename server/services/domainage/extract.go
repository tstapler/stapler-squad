package domainage

import (
	"net"
	"net/netip"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/net/publicsuffix"
	"mvdan.cc/sh/v3/syntax"
)

// Unverified stands in for a host the extractor cannot name. It contains "$", so
// IsNewlyRegistered reports it as a host that cannot be looked up and the caller asks.
const Unverified = "$unverified"

// ExtractDomainsFromCommand returns the registered domain of every host a command
// contacts, or Unverified when it cannot say. It is built to fail closed: only commands
// in a small grammar (simple commands joined by && || ; | and &, with plain or quoted
// words) yield a host list, and a client invoked with any option, wrapper or word the
// tables below do not classify makes the whole command Unverified. A command outside
// the grammar is Unverified when it can run code the reader cannot see, or when it
// mentions a network client at all.
func ExtractDomainsFromCommand(command string) []string {
	r := &reader{hosts: &hostSet{}}
	for _, raw := range rawURL.FindAllString(command, -1) {
		r.urlHost(raw[strings.Index(raw, "://")+3:])
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		r.unsupported = true
	} else {
		syntax.Walk(file, r.visit)
	}
	mentioned := mentionsClient.MatchString(command)
	if r.opaque || (r.unsupported || r.interpreter) && mentioned {
		r.hosts.unverify()
	}
	return r.hosts.list
}

// hostSet collects registered domains in the order first seen.
type hostSet struct {
	seen map[string]bool
	list []string
}

func (s *hostSet) unverify() { s.addRegistered(Unverified) }

func (s *hostSet) addRegistered(registered string) {
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	if !s.seen[registered] {
		s.seen[registered] = true
		s.list = append(s.list, registered)
	}
}

// add records host. Loopback, private and link-local addresses have no registration to
// age; any other address cannot be judged and is Unverified.
func (s *hostSet) add(host string) {
	host = strings.ToLower(strings.TrimRight(strings.Trim(host, "[]"), ".:"))
	if host == "" {
		return
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() {
			s.unverify()
		}
		return
	}
	if net.ParseIP(host) != nil { // forms netip rejects, such as zone-less legacy spellings
		s.unverify()
		return
	}
	registered, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil || registered == "" {
		registered = host
	}
	s.addRegistered(registered)
}

var (
	// rawURL finds URLs anywhere in a command text, including strings handed to other programs.
	rawURL         = regexp.MustCompile("(?i)(?:https?|ssh|git|ftps?|sftp|rsync)://[^\\s'\"`<>]+")
	mentionsClient = regexp.MustCompile(`(?i)\b(?:curl|wget|ssh|scp|sftp|rsync|nc|ncat|telnet|git|http|https|ftp|xh)\b`)
)

// reader walks one command's syntax tree and records what it finds.
type reader struct {
	hosts *hostSet
	// opaque: the command can run code the reader cannot see, whatever it mentions.
	opaque bool
	// unsupported: outside the grammar, so only a mention of a client makes it Unverified.
	unsupported bool
	// interpreter: the command runs a program that can start clients from its own text.
	interpreter bool
}

func (r *reader) visit(node syntax.Node) bool {
	switch n := node.(type) {
	case nil: // Walk calls back with nil after a node's children
	case *syntax.File, *syntax.Comment, *syntax.Lit, *syntax.DblQuoted, *syntax.Word, *syntax.Assign, *syntax.ParamExp, *syntax.TimeClause:
	case *syntax.Stmt:
		r.opaque = r.opaque || n.Coprocess
	case *syntax.BinaryCmd:
		r.unsupported = r.unsupported || (n.Op != syntax.AndStmt && n.Op != syntax.OrStmt && n.Op != syntax.Pipe && n.Op != syntax.PipeAll)
	case *syntax.SglQuoted:
		r.unsupported = r.unsupported || n.Dollar // $'\x65vil': escapes the reader does not decode
	case *syntax.Redirect:
		r.unsupported = r.unsupported || n.Op == syntax.Hdoc || n.Op == syntax.DashHdoc || n.Op == syntax.WordHdoc
	case *syntax.CallExpr:
		r.call(n)
	default:
		r.unsupported = true // clauses, subshells, functions, substitutions, declarations, arithmetic
	}
	return true
}

// word is a shell word after quote removal.
type word struct {
	text    string
	dynamic bool // the shell decides part of it: a variable, substitution, glob or brace
	bare    bool // dynamic and not inside double quotes, so it can split into several words
}

func newWord(w *syntax.Word) word {
	var out word
	var b strings.Builder
	writeWord(&b, w.Parts, false, &out)
	out.text = b.String()
	return out
}

func writeWord(b *strings.Builder, parts []syntax.WordPart, quoted bool, out *word) {
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value, quoted))
			if !quoted && strings.ContainsAny(p.Value, "*?[{~") {
				out.dynamic, out.bare = true, true
			}
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			writeWord(b, p.Parts, true, out)
		case *syntax.ParamExp:
			b.WriteString("$")
			if p.Param != nil {
				b.WriteString(p.Param.Value)
			}
			out.dynamic = true
			out.bare = out.bare || !quoted
		default:
			b.WriteString("$")
			out.dynamic, out.bare = true, true
		}
	}
}

// unescape removes backslashes as the shell would; inside double quotes only before
// the characters it treats specially.
func unescape(s string, quoted bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (!quoted || strings.IndexByte("$`\"\\\n", s[i+1]) >= 0) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

var (
	// opaquePrograms run other code, or change what later commands mean.
	opaquePrograms = map[string]bool{
		"eval": true, "source": true, ".": true, "trap": true, "exec": true, "command": true, "builtin": true,
		"xargs": true, "coproc": true, "alias": true, "declare": true, "typeset": true, "local": true,
		"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "fish": true, "ash": true,
	}
	// interpreters start clients from their own text.
	interpreters = map[string]bool{
		"python": true, "python3": true, "perl": true, "ruby": true, "node": true, "php": true, "lua": true,
		"awk": true, "gawk": true, "find": true, "make": true, "osascript": true,
	}
	// wrappers run the program that follows; the value is the options they accept, with
	// the number of arguments each takes.
	wrappers = map[string]map[string]int{
		"sudo": {"-n": 0, "-E": 0, "-H": 0, "-S": 0, "-k": 0, "-u": 1, "-g": 1}, "doas": {"-n": 0, "-u": 1},
		"env": {"-i": 0, "-u": 1}, "time": {"-p": 0}, "nohup": {}, "nice": {"-n": 1}, "timeout": {"--foreground": 0, "-s": 1, "-k": 1},
	}
)

func (r *reader) call(c *syntax.CallExpr) {
	if len(c.Args) == 0 {
		return
	}
	words := make([]word, len(c.Args))
	for i, w := range c.Args {
		words[i] = newWord(w)
	}
	i := 0
	for i < len(words) {
		if words[i].dynamic {
			r.opaque = true // the program itself is chosen by the shell
			return
		}
		name := filepath.Base(words[i].text)
		if opaquePrograms[name] {
			r.opaque = true
			return
		}
		options, wrapper := wrappers[name]
		if !wrapper {
			r.program(name, words[i+1:])
			return
		}
		var ok bool
		if i, ok = skipWrapper(words, i+1, name, options); !ok {
			r.opaque = true
			return
		}
	}
}

// skipWrapper returns the index of the program a wrapper runs, or false when it is
// given an option it does not know.
func skipWrapper(words []word, i int, name string, options map[string]int) (int, bool) {
	for i < len(words) {
		w := words[i]
		switch {
		case w.dynamic:
			return i, false
		case strings.HasPrefix(w.text, "-"):
			arity, known := options[w.text]
			if !known {
				return i, false
			}
			i += 1 + arity
		case name == "env" && strings.Contains(w.text, "="):
			i++
		case name == "timeout" && duration.MatchString(w.text):
			return i + 1, true
		default:
			return i, true
		}
	}
	return i, true
}

var duration = regexp.MustCompile(`^[0-9.]+[smhd]?$`)

// program handles the program a call runs, with the words after it.
func (r *reader) program(name string, args []word) {
	if interpreters[name] {
		r.interpreter = true
		return
	}
	if name == "printf" {
		for _, a := range args {
			if strings.HasPrefix(a.text, "-v") {
				r.opaque = true // writes a variable the later words may read
			}
		}
		return
	}
	switch name {
	case "git":
		r.git(args)
	case "curl", "wget":
		r.hostArgs(args, clients[name], urlArgs)
	case "ssh", "telnet", "nc", "ncat":
		r.hostArgs(args, clients[name], firstArg)
	case "scp", "sftp", "rsync":
		r.hostArgs(args, clients[name], remoteArgs)
	case "http", "https", "xh", "ftp":
		r.hostArgs(args, clients[name], itemArgs)
	}
}

// How a client's positional arguments name hosts.
const (
	urlArgs    = iota // every one is a URL or host
	firstArg          // the first is the host
	remoteArgs        // those written host:path or user@host:path
	itemArgs          // every one that is not a method or a key=value item
)

// options maps each option a client accepts, short ("-s") or long ("--silent"), to the
// number of arguments it takes. An option not listed makes the command Unverified.
type options map[string]int

func flags(names ...string) options {
	o := options{}
	for _, n := range names {
		o["-"+n] = 0
	}
	return o
}

func (o options) with(arity int, names ...string) options {
	for _, n := range names {
		if len(n) == 1 {
			o["-"+n] = arity
		} else {
			o["--"+n] = arity
		}
	}
	return o
}

var clients = map[string]options{
	"curl": flags("s", "S", "L", "f", "k", "v", "i", "I", "J", "O", "g", "G", "N", "#", "4", "6", "q").
		with(0, "silent", "show-error", "location", "fail", "insecure", "verbose", "include", "head", "remote-name", "compressed", "globoff",
			"no-progress-meter", "fail-with-body", "retry-connrefused", "progress-bar", "no-buffer").
		with(1, "o", "H", "d", "X", "A", "u", "m", "w", "D", "b", "c", "e", "F", "T", "r", "C", "y", "Y", "z", "E",
			"output", "output-dir", "header", "data", "data-raw", "data-binary", "data-urlencode", "request", "user", "max-time",
			"connect-timeout", "retry", "retry-delay", "user-agent", "referer", "cookie", "cookie-jar", "form", "upload-file",
			"write-out", "dump-header", "json", "range", "cacert", "cert", "key", "max-redirs"),
	"wget": flags("q", "v", "c", "N", "r", "k", "p", "S", "4", "6", "n").
		with(0, "quiet", "no-verbose", "continue", "no-check-certificate", "no-clobber", "timestamping", "recursive", "no-parent",
			"server-response", "spider", "content-disposition", "show-progress").
		with(1, "O", "o", "P", "U", "T", "t", "w", "a",
			"output-document", "output-file", "directory-prefix", "user-agent", "header", "timeout", "tries", "wait", "post-data",
			"user", "password", "limit-rate", "referer"),
	"ssh":    flags("4", "6", "A", "a", "C", "f", "g", "K", "k", "M", "N", "n", "q", "s", "T", "t", "V", "v", "X", "x", "Y", "y").with(1, "p", "l", "i", "c", "m"),
	"telnet": flags(),
	"nc":     flags("v", "z", "n", "u", "4", "6", "k", "l").with(1, "w", "p"),
	"ncat":   flags("v", "z", "n", "u", "4", "6", "k", "l").with(1, "w", "p"),
	"scp":    flags("3", "4", "6", "B", "C", "p", "q", "r", "T", "v").with(1, "P", "i", "c", "l"),
	"sftp":   flags("4", "6", "C", "q", "v").with(1, "P", "i", "c", "l"),
	"rsync": flags("a", "v", "q", "r", "z", "u", "n", "h", "c", "l", "p", "t", "g", "o", "D", "P", "i", "H", "A", "X", "S", "x").
		with(0, "archive", "verbose", "quiet", "recursive", "compress", "update", "dry-run", "human-readable", "checksum", "links", "perms",
			"times", "group", "owner", "devices", "progress", "partial", "delete", "delete-after", "delete-before", "delete-during",
			"inplace", "stats", "itemize-changes").with(1, "exclude", "include", "bwlimit"),
	"http": flags(), "https": flags(), "xh": flags(), "ftp": flags(),
}

// hostArgs reads a client's arguments with its option table and records the hosts of
// its positional arguments.
func (r *reader) hostArgs(args []word, known options, mode int) {
	positional, ok := splitOptions(args, known)
	if !ok {
		r.hosts.unverify()
	}
	for n, w := range positional {
		switch {
		case w.dynamic || strings.HasPrefix(w.text, "@"):
			r.hosts.unverify() // a variable, glob or file decides the destination
		case mode == firstArg && n > 0:
		case mode == remoteArgs && !remoteSpec(w.text):
		case mode == itemArgs && (strings.ContainsAny(w.text, "=") || isMethod(w.text)):
		default:
			r.hostOf(w.text)
		}
	}
}

// splitOptions separates a client's positional arguments from its options. It is false
// when an option is not in the table, takes the wrong number of arguments, or when a
// word the shell would split or expand stands where it could change the arguments.
func splitOptions(args []word, known options) ([]word, bool) {
	var positional []word
	for i := 0; i < len(args); i++ {
		w := args[i]
		if w.bare {
			return positional, false
		}
		text := w.text
		switch {
		case text == "--":
			positional = append(positional, args[i+1:]...)
			return positional, true
		case strings.HasPrefix(text, "--"):
			name, _, attached := strings.Cut(text, "=")
			arity, ok := known[name]
			if !ok || (arity == 0 && attached) {
				return positional, false
			}
			if arity == 1 && !attached {
				i++
				if i >= len(args) || args[i].bare {
					return positional, false
				}
			}
		case strings.HasPrefix(text, "-") && len(text) > 1:
			var ok bool
			if i, ok = bundle(args, i, known); !ok {
				return positional, false
			}
		default:
			positional = append(positional, w)
		}
	}
	return positional, true
}

// bundle reads a group of short options such as -sSL or -XPOST starting at args[i], and
// returns the index of the last argument it used.
func bundle(args []word, i int, known options) (int, bool) {
	text := args[i].text
	for k := 1; k < len(text); k++ {
		arity, ok := known["-"+string(text[k])]
		if !ok {
			return i, false
		}
		if arity == 0 {
			continue
		}
		if k == len(text)-1 { // the value is the next argument
			if i+1 >= len(args) || args[i+1].bare {
				return i, false
			}
			return i + 1, true
		}
		return i, true // the rest of the bundle is the value
	}
	return i, true
}

// remoteSpec reports whether w is host:path, user@host:path or an rsync:// style URL.
func remoteSpec(w string) bool {
	colon := strings.Index(w, ":")
	return colon > 0 && !strings.Contains(w[:colon], "/")
}

func isMethod(w string) bool {
	return w != "" && strings.ToUpper(w) == w && strings.Trim(w, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
}

// hostOf records the host of a URL or a scheme-less host argument.
func (r *reader) hostOf(w string) {
	if i := strings.Index(w, "://"); i >= 0 {
		r.urlHost(w[i+3:])
		return
	}
	r.urlHost(w)
}

// urlHost reads the text after "scheme://" (or a scheme-less host argument). A
// backslash is a path separator to some clients and an escape to others, so both
// readings are kept.
func (r *reader) urlHost(rest string) {
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	readings := []string{rest}
	if before, _, found := strings.Cut(rest, `\`); found {
		readings = append(readings, before)
	}
	for _, authority := range readings {
		host := authority[strings.LastIndex(authority, "@")+1:] // userinfo is not the host
		if strings.HasPrefix(host, "[") {
			host, _, _ = strings.Cut(strings.TrimPrefix(host, "["), "]")
		} else if h, _, found := strings.Cut(host, ":"); found && !strings.Contains(h, "::") {
			host = h
		}
		if end := strings.IndexFunc(host, func(c rune) bool { return !isHostRune(c) }); end >= 0 {
			host = host[:end]
		}
		r.hosts.add(host)
	}
}

// isHostRune also accepts shell expansion characters, so an unexpanded host is
// reported rather than silently cut short.
func isHostRune(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80 || strings.ContainsRune(".-_:$%*{}", c)
}

var networkSubcommands = map[string]bool{"clone": true, "fetch": true, "pull": true, "push": true, "ls-remote": true, "remote": true, "submodule": true}

var gitOptions = flags("q", "v", "f", "u", "n", "d", "b", "C").
	with(0, "quiet", "verbose", "force", "tags", "set-upstream", "all", "prune", "recursive", "single-branch", "no-tags", "bare", "mirror",
		"progress", "no-recurse-submodules", "rebase", "ff-only", "no-ff", "dry-run", "follow-tags", "delete")

// git reads the options before the subcommand, then, for a subcommand that contacts a
// remote, its words. A remote named in git's configuration is not visible here.
func (r *reader) git(args []word) {
	i := 0
	for ; i < len(args) && strings.HasPrefix(args[i].text, "-"); i++ {
		switch args[i].text {
		case "--no-pager", "-P", "--paginate", "-p", "--bare":
		default:
			r.hosts.unverify() // -c, -C, --git-dir and the rest can change where it connects
			return
		}
	}
	if i >= len(args) || !networkSubcommands[args[i].text] {
		return
	}
	for _, w := range args[i+1:] {
		switch {
		case w.dynamic:
			r.hosts.unverify()
		case strings.HasPrefix(w.text, "-"):
			if name, _, _ := strings.Cut(w.text, "="); !isGitOption(name) {
				r.hosts.unverify()
			}
		case strings.Contains(w.text, "://") || remoteSpec(w.text):
			r.hostOf(strings.TrimPrefix(w.text, "ssh://"))
		}
	}
}

func isGitOption(name string) bool {
	if _, ok := gitOptions[name]; ok {
		return true
	}
	switch name {
	case "--depth", "--branch", "--jobs", "--origin", "-j":
		return true
	}
	return false
}

// legacyURLPattern and ExtractDomainsLegacy are the extraction used before the
// stricter one. Non-interactive sessions keep it until their policy is decided.
var legacyURLPattern = regexp.MustCompile(`https?://([^\s/'"\\]+)`)

func ExtractDomainsLegacy(command string) []string {
	seen := make(map[string]bool)
	var domains []string
	for _, m := range legacyURLPattern.FindAllStringSubmatch(command, -1) {
		host := m[1]
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if net.ParseIP(host) != nil {
			continue
		}
		registered, err := publicsuffix.EffectiveTLDPlusOne(host)
		if err != nil || registered == "" {
			registered = host
		}
		registered = strings.ToLower(registered)
		if !seen[registered] {
			seen[registered] = true
			domains = append(domains, registered)
		}
	}
	return domains
}
