package domainage

import (
	"net"
	"net/netip"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
	"golang.org/x/text/unicode/norm"
	"mvdan.cc/sh/v3/syntax"
)

// Unverified stands in for a host the extractor cannot name. It contains "$", so
// IsNewlyRegistered reports it as a host that cannot be looked up and the caller asks.
const Unverified = "$unverified"

// ExtractDomainsFromCommand returns the registered domain of every host a command
// contacts, or Unverified when it cannot say. It is a best-effort gate that asks when
// unsure, not a security boundary: it fails closed by judging a command only when every
// simple command in it is either a known local program (localPrograms, a few git and go
// subcommands) or a network client whose options it fully reads (clients, git network
// subcommands). Any other program, wrapper, construct or host spelling makes the command
// Unverified. It is best effort and not a boundary. Accepted limits: go test and go build run
// repo code, git commit runs hooks and git log may run a configured pager, none of which
// is visible here; go build/test/vet can fetch modules, git clone --recursive reads
// .gitmodules, and curl -L follows redirects. URLs handed to other tools, such as an MCP
// tool or WebFetch, are not examined. The silent set is kept small on purpose: sed, find,
// sort, uniq, git rebase/merge/tag/restore/worktree, arithmetic on variables, environment
// assignments outside a short list, and writes outside the working tree (a dot directory,
// "..", "~", absolute paths other than /tmp) ask. What remains is an accepted limit of a
// best-effort check: obfuscation that needs a deliberately adversarial agent, such as values
// the shell computes from variables assigned elsewhere, transforms not listed, or other
// environment spellings, is not chased. Also accepted: cp and mv option abbreviations such
// as --targ=, curl -O with brace globs or -J, a lone variable as a git operand, a bare
// unassigned variable (such as $BASH_ENV) as a write target, rm, and mv deleting a source
// that is not judged. The driver's approval-prompt match (session/driver) relies on the Bash
// dialog's own indentation plus the pane being in the needs-approval state; tmux renders
// terminal control sequences before capture (not verified here), and the driver cannot
// cross-check the pending hook approval.
func ExtractDomainsFromCommand(command string) []string {
	r := &reader{hosts: &hostSet{}, assigned: map[string]bool{}}
	for _, raw := range rawURL.FindAllString(command, -1) {
		r.hostOf(raw)
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		r.hosts.unverify()
	} else {
		r.collectAssigned(file)
		syntax.Walk(file, r.visit)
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

// addIP skips loopback, private and link-local addresses, which have no registration to
// age; any other address cannot be judged and is Unverified.
func (s *hostSet) addIP(ip netip.Addr) {
	ip = ip.Unmap()
	if !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() {
		s.unverify()
	}
}

// add records host after the normalisation clients apply: Unicode compatibility forms,
// IDNA dots and labels, case, and the numeric spellings of an address. A name with no
// dot (other than localhost) resolves through the search domains, so it is Unverified.
func (s *hostSet) add(host string) {
	host = strings.TrimRight(strings.Trim(host, "[]"), ".:")
	if host == "" {
		return
	}
	if ip, err := netip.ParseAddr(strings.ToLower(host)); err == nil {
		s.addIP(ip)
		return
	}
	ascii, err := idna.Lookup.ToASCII(norm.NFKC.String(host))
	if err != nil {
		s.unverify()
		return
	}
	host = strings.ToLower(strings.TrimRight(ascii, "."))
	switch {
	case host == "":
	case numericLabel.MatchString(host[strings.LastIndex(host, ".")+1:]):
		if ip, ok := legacyIPv4(host); ok {
			s.addIP(ip)
		} else {
			s.unverify()
		}
	case strings.Contains(host, ":") || (!strings.Contains(host, ".") && host != "localhost"):
		s.unverify()
	default:
		registered, err := publicsuffix.EffectiveTLDPlusOne(host)
		if err != nil || registered == "" {
			registered = host
		}
		s.addRegistered(registered)
	}
}

var numericLabel = regexp.MustCompile(`^(?:0[xX][0-9a-fA-F]*|[0-9]+)$`)

// legacyIPv4 reads a host as inet_aton does: one to four parts, each decimal, octal
// (leading 0) or hex (0x), the last filling the remaining bytes.
func legacyIPv4(host string) (netip.Addr, bool) {
	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return netip.Addr{}, false
	}
	var value uint64
	for i, p := range parts {
		n, ok := legacyNumber(p)
		if !ok {
			return netip.Addr{}, false
		}
		if i < len(parts)-1 {
			if n > 255 {
				return netip.Addr{}, false
			}
			value = value<<8 | n
			continue
		}
		shift := 8 * (4 - i)
		if n >= uint64(1)<<shift {
			return netip.Addr{}, false
		}
		value = value<<shift | n
	}
	return netip.AddrFrom4([4]byte{byte(value >> 24), byte(value >> 16), byte(value >> 8), byte(value)}), true
}

func legacyNumber(p string) (uint64, bool) {
	var n uint64
	var err error
	switch {
	case strings.HasPrefix(p, "0x") || strings.HasPrefix(p, "0X"):
		n, err = strconv.ParseUint(p[2:], 16, 32)
	case len(p) > 1 && p[0] == '0':
		n, err = strconv.ParseUint(p[1:], 8, 32)
	default:
		n, err = strconv.ParseUint(p, 10, 32)
	}
	return n, err == nil
}

// rawURL finds URLs anywhere in a command text, including strings handed to other programs.
var rawURL = regexp.MustCompile("(?i)(?:https?|ssh|git|ftps?|sftp|rsync|wss?)://[^\\s'\"`<>]+")

// reader walks one command's syntax tree and records what it finds.
type reader struct {
	hosts    *hostSet
	assigned map[string]bool // variables the command assigns
}

// visit accepts the node types whose contents are judged through their own simple
// commands (Walk reaches every command inside a substitution, clause or function body);
// any other node leaves the command Unverified.
func (r *reader) visit(node syntax.Node) bool {
	switch n := node.(type) {
	case nil: // Walk calls back with nil after a node's children
	case *syntax.File, *syntax.Comment, *syntax.Lit, *syntax.DblQuoted, *syntax.Word, *syntax.TimeClause,
		*syntax.Subshell, *syntax.Block, *syntax.IfClause, *syntax.WhileClause, *syntax.ForClause, *syntax.WordIter,
		*syntax.CaseClause, *syntax.CaseItem, *syntax.CmdSubst, *syntax.ProcSubst, *syntax.FuncDecl, *syntax.Assign,
		*syntax.BinaryArithm, *syntax.UnaryArithm, *syntax.ParenArithm, *syntax.TestClause, *syntax.ParenTest, *syntax.BraceExp, *syntax.SglQuoted:
	case *syntax.Stmt:
		if n.Coprocess {
			r.hosts.unverify()
		}
	case *syntax.BinaryCmd:
		if n.Op != syntax.AndStmt && n.Op != syntax.OrStmt && n.Op != syntax.Pipe && n.Op != syntax.PipeAll {
			r.hosts.unverify()
		}
	case *syntax.Redirect:
		r.redirect(n)
	case *syntax.ParamExp:
		r.checkParam(n)
	case *syntax.UnaryTest:
		if n.Op == syntax.TsVarSet || n.Op == syntax.TsRefVar {
			r.hosts.unverify() // -v and -R read a variable named by a value that may be a subscript
		}
	case *syntax.DeclClause:
		r.declaration(n)
	case *syntax.ArithmExp, *syntax.ArithmCmd, *syntax.CStyleLoop:
		r.numericOnly(n)
	case *syntax.BinaryTest:
		if arithmeticTest[n.Op] {
			r.numericOnly(n)
		}
	case *syntax.CallExpr:
		r.call(n)
	default:
		r.hosts.unverify() // declarations, let, coproc, extended globs and the like
	}
	return true
}

// arithmeticTest are the [[ ]] operators that evaluate their operands as arithmetic.
var arithmeticTest = map[syntax.BinTestOperator]bool{
	syntax.TsEql: true, syntax.TsNeq: true, syntax.TsLss: true, syntax.TsGtr: true, syntax.TsLeq: true, syntax.TsGeq: true,
}

var numberLiteral = regexp.MustCompile(`^(?:[0-9]+|0[xX][0-9a-fA-F]+)$`)

// numericOnly leaves the command alone only when every operand in node is a number: bash
// evaluates a variable named in arithmetic as an expression, which can run a substitution.
func (r *reader) numericOnly(node syntax.Node) {
	syntax.Walk(node, func(n syntax.Node) bool {
		if w, ok := n.(*syntax.Word); ok {
			if !numberLiteral.MatchString(newWord(w).text) { // a word with an expansion never reads as a number
				r.hosts.unverify()
			}
		}
		return true
	})
}

// socketPath is bash's /dev/tcp and /dev/udp, which open a connection from a redirection.
var socketPath = regexp.MustCompile(`/dev/(?:tcp|udp)\b`)

// word is a shell word after quote removal.
type word struct {
	text    string
	dynamic bool // the shell decides part of it: a variable, substitution, glob or brace
	bare    bool // dynamic and not inside double quotes, so it can split into several words
	ansiC   bool // contains a $'...' string, whose escapes are not decoded
	// variable names the variable when the word is only that one plain expansion ($A, ${A}, "$A").
	variable string
	// plainVariables is true when the only expansions in the word are plain variables.
	plainVariables bool
	// tmpdirTail is the literal text after $TMPDIR when the word is $TMPDIR followed by only literal text.
	tmpdirTail string
}

func newWord(w *syntax.Word) word {
	var out word
	var b strings.Builder
	writeWord(&b, w.Parts, false, &out)
	out.text = b.String()
	out.variable, out.tmpdirTail = loneVariable(w.Parts)
	out.plainVariables = onlyPlainVariables(w.Parts)
	return out
}

func writeWord(b *strings.Builder, parts []syntax.WordPart, quoted bool, out *word) {
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			atStart := b.Len() == 0
			b.WriteString(unescape(p.Value, quoted))
			tilde := atStart && strings.HasPrefix(p.Value, "~")                               // ~ expands only at the start of a word
			if !quoted && p.Value != "[" && (tilde || strings.ContainsAny(p.Value, "*?[{")) { // "[" alone is the test command
				out.dynamic, out.bare = true, true
			}
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
			out.dynamic = out.dynamic || p.Dollar // $'\x65vil': escapes this reader does not decode
			out.ansiC = out.ansiC || p.Dollar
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
	// localPrograms never reach a network on their own. find, rg, sort, go and git also
	// have options that run other programs; localArguments refuses those.
	localPrograms = map[string]bool{
		"ls": true, "cat": true, "echo": true, "pwd": true, "cd": true, "grep": true, "rg": true,
		"mkdir": true, "touch": true, "rm": true, "cp": true, "mv": true, "head": true, "tail": true,
		"wc": true, "printf": true, "true": true, "false": true,
		"test": true, "[": true, "jq": true, "sleep": true, "chmod": true,
		"tee": true, "date": true, "which": true, "whoami": true, "diff": true, "basename": true, "dirname": true,
	}
	// wrappers run the program that follows; the value is the options they accept, with
	// the number of arguments each takes. Any other wrapper is an unknown program.
	wrappers = map[string]map[string]int{
		"sudo": {"-n": 0, "-E": 0, "-H": 0, "-S": 0, "-k": 0, "-u": 1, "-g": 1}, "doas": {"-n": 0, "-u": 1},
		"env": {"-i": 0, "-u": 1}, "time": {"-p": 0}, "nohup": {}, "nice": {"-n": 1}, "timeout": {"--foreground": 0, "-s": 1, "-k": 1},
	}
)

// declaration accepts export, whose assignments are checked like any others.
func (r *reader) declaration(d *syntax.DeclClause) {
	if d.Variant == nil || d.Variant.Value != "export" {
		r.hosts.unverify()
		return
	}
	for _, a := range d.Args {
		r.assignment(a)
	}
}

// assignment asks about an assignment whose name is computed, is not on the harmless list, or
// has a subscript that is not a number.
func (r *reader) assignment(a *syntax.Assign) {
	if a.Name == nil {
		r.hosts.unverify() // the variable's name is chosen by the shell
		return
	}
	r.environment(a.Name.Value)
	r.numericExpr(a.Index)
}

func (r *reader) call(c *syntax.CallExpr) {
	for _, a := range c.Assigns {
		r.assignment(a)
	}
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
			r.hosts.unverify() // the program itself is chosen by the shell
			return
		}
		if !trustedProgramPath(words[i].text) {
			r.hosts.unverify() // a script or binary named by path runs code this reader cannot see
			return
		}
		name := filepath.Base(words[i].text)
		options, wrapper := wrappers[name]
		if !wrapper {
			r.program(name, words[i+1:])
			return
		}
		var ok bool
		if i, ok = r.skipWrapper(words, i+1, name, options); !ok {
			r.hosts.unverify()
			return
		}
	}
}

// trustedProgramPath accepts a bare program name or one under a system bin directory.
func trustedProgramPath(program string) bool {
	if !strings.Contains(program, "/") {
		return true
	}
	switch filepath.Dir(program) {
	case "/bin", "/usr/bin", "/usr/local/bin":
		return true
	}
	return false
}

// environment asks about any variable assignment not on the short harmless list.
func (r *reader) environment(name string) {
	if !harmlessEnvironment[name] {
		r.hosts.unverify()
	}
}

// skipWrapper returns the index of the program a wrapper runs, or false when it is
// given an option it does not know.
func (r *reader) skipWrapper(words []word, i int, name string, options map[string]int) (int, bool) {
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
			r.environment(w.text[:strings.Index(w.text, "=")])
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

// program handles the program a call runs, with the words after it. Anything that is
// neither a known client nor a known local program is Unverified.
func (r *reader) program(name string, args []word) {
	switch {
	case name == "git":
		r.git(args)
	case name == "go":
		r.goTool(args)
	case clients[name] != nil:
		r.clientTargets(name, args, clients[name])
		r.hostArgs(args, clients[name], clientModes[name])
	case localPrograms[name]:
		r.localProgram(name, args)
	default:
		r.hosts.unverify()
	}
}

// riskyLocalOptions are the options of local programs that run other programs.
var riskyLocalOptions = map[string]func(word) bool{
	"rg": func(w word) bool {
		return w.dynamic || strings.HasPrefix(w.text, "--pre") || strings.HasPrefix(w.text, "--hostname-bin")
	},
	"printf": func(w word) bool { return strings.HasPrefix(w.text, "-v") },
	"test":   func(w word) bool { return w.text == "-v" || w.text == "-R" },
	"[":      func(w word) bool { return w.text == "-v" || w.text == "-R" },
}

// pathPrograms take path operands that are judged as write targets.
var pathPrograms = map[string]bool{"cp": true, "mv": true, "touch": true, "mkdir": true, "chmod": true, "cd": true, "tee": true}

// localProgram accepts a known local program unless an option can run another program.
// Where such options exist, a word the shell decides could be one, so it is refused too.
func (r *reader) localProgram(name string, args []word) {
	if pathPrograms[name] {
		r.pathProgram(name, args)
		return
	}
	risky, guarded := riskyLocalOptions[name]
	for _, a := range args {
		if guarded && risky(a) {
			r.hosts.unverify()
			return
		}
	}
}

var (
	goSubcommands   = map[string]bool{"build": true, "test": true, "vet": true, "fmt": true}
	goRunnerOptions = regexp.MustCompile(`^-{1,2}(?:exec|toolexec|vettool|overlay|modfile|ldflags|gcflags|asmflags|gccgoflags|compiler|pkgconfig)\b`)
	// goOutputOptions name a file the go command writes.
	goOutputOptions = map[string]bool{"o": true, "coverprofile": true, "cpuprofile": true, "memprofile": true, "trace": true, "blockprofile": true, "mutexprofile": true}
)

// goTool accepts go build, test, vet and fmt, without the options that run another program.
func (r *reader) goTool(args []word) {
	if len(args) == 0 || args[0].dynamic || !goSubcommands[args[0].text] {
		r.hosts.unverify()
		return
	}
	for i := 1; i < len(args); i++ {
		a := args[i]
		if a.dynamic && strings.HasPrefix(a.text, "-") || goRunnerOptions.MatchString(a.text) {
			r.hosts.unverify()
			return
		}
		name, value, attached := strings.Cut(strings.TrimLeft(a.text, "-"), "=")
		if !strings.HasPrefix(a.text, "-") || !goOutputOptions[name] {
			continue
		}
		switch {
		case attached:
			r.writeTarget(word{text: value, dynamic: a.dynamic})
		case i+1 < len(args):
			r.writeTarget(args[i+1])
			i++
		}
	}
}

// How a client's positional arguments name hosts.
const (
	urlArgs    = iota // every one is a URL or host
	firstArg          // the first is the host
	remoteArgs        // those written host:path or user@host:path
	itemArgs          // every one that is not a method or a key=value item
	sftpArgs          // the first is host, user@host or user@host:path
)

var clientModes = map[string]int{
	"curl": urlArgs, "wget": urlArgs, "ssh": firstArg, "telnet": firstArg, "nc": firstArg, "ncat": firstArg,
	"scp": remoteArgs, "rsync": remoteArgs, "sftp": sftpArgs, "http": itemArgs, "https": itemArgs, "xh": itemArgs, "ftp": itemArgs,
}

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
		with(0, "silent", "show-error", "location", "fail", "insecure", "verbose", "include", "head", "remote-name", "remote-name-all", "compressed", "globoff",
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
		case (mode == firstArg || mode == sftpArgs) && n > 0:
		case mode == remoteArgs && !remoteSpec(w.text):
			r.writeTarget(w) // a local path scp or rsync reads or writes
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

// schemeColon is a URL scheme written without its slashes, as in http:host.
var schemeColon = regexp.MustCompile(`(?i)^(?:https?|ftps?|sftp|ssh|scp|rsync|git|wss?):`)

// leadingScheme is a scheme at the start of a word; a "://" further in is part of a path or query.
var leadingScheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://`)

// hostOf records the host of a URL or a scheme-less host argument. Clients accept a
// scheme with fewer or more slashes than usual, or none ("//host"), so all are read.
func (r *reader) hostOf(w string) {
	if scheme := leadingScheme.FindString(w); scheme != "" {
		w = w[len(scheme):]
	} else {
		w = schemeColon.ReplaceAllString(w, "")
	}
	if w = strings.TrimLeft(w, "/"); strings.HasPrefix(w, `\`) {
		r.hosts.unverify() // clients differ on what a leading backslash means
		return
	}
	r.urlHost(w)
}

// urlHost reads the text after the scheme (or a scheme-less host argument). A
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
		if _, err := netip.ParseAddr(host); err == nil {        // an IPv6 address written without brackets
			r.hosts.add(host)
			continue
		}
		if strings.HasPrefix(host, "[") {
			host, _, _ = strings.Cut(strings.TrimPrefix(host, "["), "]")
		} else if h, _, found := strings.Cut(host, ":"); found {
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

var (
	// localGit never contacts a remote. Any subcommand in neither list is Unverified.
	localGit = map[string]bool{"status": true, "diff": true, "log": true, "add": true, "commit": true, "branch": true, "checkout": true, "show": true,
		"stash": true, "rev-parse": true}
	networkGit      = map[string]bool{"clone": true, "fetch": true, "pull": true, "push": true, "ls-remote": true}
	gitOptions      = flags("q", "v", "f", "u", "n", "d", "b", "C").with(0, "quiet", "verbose", "force", "tags", "set-upstream", "all", "prune", "recursive", "single-branch", "no-tags", "bare", "mirror", "progress", "no-recurse-submodules", "rebase", "ff-only", "no-ff", "dry-run", "follow-tags", "delete")
	gitValueOptions = map[string]bool{"--depth": true, "--branch": true, "--jobs": true, "--origin": true, "-j": true}
)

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
	if i >= len(args) {
		return
	}
	sub := args[i]
	switch {
	case sub.dynamic:
		r.hosts.unverify()
	case localGit[sub.text]:
		r.localGitArgs(sub.text, args[i+1:])
	case networkGit[sub.text]:
		r.gitRemotes(args[i+1:])
	default:
		r.hosts.unverify() // archive, lfs, svn, send-email, bundle, remote, submodule, config and the rest
	}
}

func (r *reader) gitRemotes(words []word) {
	for _, w := range words {
		switch {
		case w.dynamic, strings.Contains(w.text, "::"): // "ext::ssh host" runs a helper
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
	_, ok := gitOptions[name]
	return ok || gitValueOptions[name]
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
