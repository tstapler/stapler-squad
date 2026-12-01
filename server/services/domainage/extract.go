package domainage

import (
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/publicsuffix"
	"mvdan.cc/sh/v3/syntax"
)

// hostSet collects registered domains in the order first seen.
type hostSet struct {
	seen map[string]bool
	list []string
}

func (s *hostSet) add(host string) {
	host = strings.ToLower(strings.TrimRight(host, ".:"))
	// IP addresses have no registration record.
	if host == "" || net.ParseIP(strings.Trim(host, "[]")) != nil {
		return
	}
	registered, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil || registered == "" {
		registered = host
	}
	if !s.seen[registered] {
		if s.seen == nil {
			s.seen = map[string]bool{}
		}
		s.seen[registered] = true
		s.list = append(s.list, registered)
	}
}

// rawURL finds URLs anywhere in a command, including heredocs and unparsable text.
var rawURL = regexp.MustCompile("(?i)(?:https?|ssh|git|ftps?|sftp|rsync)://[^\\s'\"`<>]+")

var wordURL = regexp.MustCompile(`(?i)(?:https?|ssh|git|ftps?|sftp|rsync)://`)

// ExtractDomainsFromCommand returns the registered domain of every host a command
// names: URLs anywhere in it, and the host arguments of HTTP clients. It reads the
// command both as text and as shell words, and keeps every reading that could be
// the host contacted.
func ExtractDomainsFromCommand(command string) []string {
	return ExtractDomainsFromCommandWithEnv(command, nil)
}

// ExtractDomainsFromCommandWithEnv is ExtractDomainsFromCommand, reading a variable
// from env when nothing in the command can change it. Any other variable stays in a
// host as "$name", which is reported like any host that cannot be looked up.
func ExtractDomainsFromCommandWithEnv(command string, env map[string]string) []string {
	get := analyseMutations(command).lookupIn(env)
	hosts := &hostSet{}
	for _, raw := range rawURL.FindAllString(expandText(command, get), -1) {
		addURLHosts(hosts, raw[strings.Index(raw, "://")+3:])
	}
	addShellHosts(hosts, command, 0, get)
	return hosts.list
}

// addURLHosts reads the text after "scheme://" (or a scheme-less host argument).
// A backslash is a path separator to some clients and an escape to others, so both
// readings are kept.
func addURLHosts(hosts *hostSet, rest string) {
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	readings := []string{rest}
	if before, _, found := strings.Cut(rest, `\`); found {
		readings = append(readings, before)
	}
	for _, authority := range readings {
		host := authority[strings.LastIndex(authority, "@")+1:] // userinfo is not the host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !strings.HasPrefix(host, "[") {
			if end := strings.IndexFunc(host, func(r rune) bool { return !isHostRune(r) }); end >= 0 {
				host = host[:end]
			}
		}
		hosts.add(host) // never percent-decoded: "%2f" stays in the name and is reported
	}
}

// isHostRune also accepts shell expansion characters, so an unexpanded host is
// reported rather than silently cut short.
func isHostRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(".-_:$%*{}", r)
}

// Which positional arguments of a client name a host.
const (
	allPositional   = iota // every one: HTTP clients
	firstPositional        // the first: ssh, nc
	remoteSpecs            // those written host:path or user@host: scp, rsync, git
)

type clientSpec struct {
	hostArgs int
	// options are the short and long options whose next argument is not a host.
	options []string
}

var clients = map[string]clientSpec{
	"curl": {allPositional, []string{"-o", "-d", "-H", "-F", "-T", "-u", "-A", "-e", "-b", "-c", "-K", "-X", "-w", "-m", "-D", "-E", "-r", "-C", "-y", "-Y", "-z",
		"--output", "--output-dir", "--data", "--data-raw", "--data-binary", "--data-urlencode", "--json", "--header", "--form", "--upload-file",
		"--user", "--user-agent", "--referer", "--cookie", "--cookie-jar", "--config", "--request", "--write-out", "--max-time",
		"--dump-header", "--cert", "--key", "--cacert", "--connect-timeout", "--retry", "--range", "--resolve"}},
	"wget": {allPositional, []string{"-O", "-o", "-P", "-a", "-U", "-e", "-t", "-T", "--output-document", "--output-file", "--directory-prefix", "--header",
		"--user-agent", "--post-data", "--post-file", "--user", "--password", "--tries", "--timeout"}},
	"http": {allPositional, nil}, "https": {allPositional, nil}, "xh": {allPositional, nil},
	"ssh": {firstPositional, []string{"-i", "-p", "-o", "-l", "-J", "-F", "-L", "-R", "-D", "-b", "-c", "-E", "-e", "-S", "-W", "-w", "-I", "-m", "-O", "-Q"}},
	"nc":  {firstPositional, []string{"-p", "-s", "-w", "-i", "-I", "-O", "-T", "-X", "-x"}}, "ncat": {firstPositional, []string{"-p", "-s", "-w", "-i"}},
	"telnet": {firstPositional, nil},
	"scp":    {remoteSpecs, []string{"-i", "-P", "-o", "-F", "-J", "-l", "-S", "-c"}},
	"rsync":  {remoteSpecs, []string{"-e", "--rsh", "--port", "--exclude", "--include", "--filter", "--log-file"}},
	"sftp":   {remoteSpecs, []string{"-i", "-P", "-o", "-F", "-J", "-l", "-S", "-b", "-c"}},
	"git":    {remoteSpecs, []string{"-c", "-C", "--branch", "-b", "--depth", "--origin", "-o", "--template", "--config"}},
}

const maxNestedShell = 3

func addShellHosts(hosts *hostSet, command string, depth int, get lookup) {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return // the text scan still applies
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		if call, ok := node.(*syntax.CallExpr); ok {
			addCallHosts(hosts, call, depth, get)
		}
		return true
	})
}

// wrappers run the program that follows them; the value is how many arguments after
// each option they take.
var wrappers = map[string]map[string]int{
	"sudo": {"-u": 1, "-g": 1, "-h": 1, "-p": 1, "-C": 1, "-r": 1, "-t": 1, "-U": 1, "-D": 1, "-R": 1}, "doas": {"-u": 1, "-C": 1},
	"env": {"-u": 1, "-C": 1, "-S": 1}, "time": {"-f": 1, "-o": 1}, "nohup": nil, "command": nil, "exec": {"-a": 1}, "builtin": nil,
	"setsid": nil, "stdbuf": nil, "nice": {"-n": 1}, "ionice": {"-c": 1, "-n": 1, "-p": 1}, "timeout": {"-s": 1, "-k": 1},
	"xargs": {"-I": 1, "-n": 1, "-P": 1, "-d": 1, "-L": 1, "-E": 1, "-s": 1, "-a": 1},
}

// clientIndex is the index of the program a call runs, once wrappers are skipped, if it
// is a known client; otherwise -1. A client name that is only an argument is no client.
func clientIndex(words []string) int {
	for i := 0; i < len(words); {
		name := filepath.Base(words[i])
		options, wrapper := wrappers[name]
		if !wrapper {
			if _, ok := clients[name]; ok {
				return i
			}
			return -1
		}
		i = skipWrapperArgs(words, i+1, name, options)
	}
	return -1
}

// skipWrapperArgs returns the index of the word after a wrapper's own options and
// operands (env assignments, timeout's duration).
func skipWrapperArgs(words []string, i int, name string, options map[string]int) int {
	for i < len(words) {
		w := words[i]
		switch {
		case strings.HasPrefix(w, "-"):
			i += 1 + options[w]
		case name == "env" && strings.Contains(w, "="):
			i++
		default:
			if name == "timeout" && isDuration(w) {
				i++
			}
			return i
		}
	}
	return i
}

var duration = regexp.MustCompile(`^[0-9.]+[smhd]?$`)

func isDuration(s string) bool { return duration.MatchString(s) }

func addCallHosts(hosts *hostSet, call *syntax.CallExpr, depth int, get lookup) {
	words := make([]string, len(call.Args))
	for i, w := range call.Args {
		words[i] = wordText(w, get)
	}
	idx := clientIndex(words)
	var client clientSpec
	if idx >= 0 {
		client = clients[filepath.Base(words[idx])]
	}
	var skipNext bool
	positional := 0
	for i, word := range words {
		if loc := wordURL.FindStringIndex(word); loc != nil {
			addURLHosts(hosts, word[loc[1]:])
		}
		if depth < maxNestedShell && strings.ContainsAny(word, " \n") {
			addShellHosts(hosts, word, depth+1, nil) // e.g. bash -c "curl host"
		}
		if idx < 0 || i <= idx {
			continue
		}
		switch {
		case skipNext:
			skipNext = false
		case strings.HasPrefix(word, "-"):
			if name, value, joined := strings.Cut(word, "="); joined && (name == "--url" || name == "--proxy") {
				addBareHost(hosts, value, allPositional)
			} else if !joined {
				skipNext = takesValue(client.options, word)
			}
		default:
			positional++
			if client.hostArgs != firstPositional || positional == 1 {
				addBareHost(hosts, word, client.hostArgs)
			}
		}
	}
}

// takesValue also covers bundled short flags such as -sSLo.
func takesValue(options []string, flag string) bool {
	if !strings.HasPrefix(flag, "--") && len(flag) > 2 {
		flag = "-" + flag[len(flag)-1:]
	}
	return slices.Contains(options, flag)
}

// addBareHost accepts a scheme-less argument only when it ends in a public suffix. A
// word that is just a shell expansion is added as is, so it is reported as unverified.
func addBareHost(hosts *hostSet, word string, mode int) {
	if strings.Contains(word, "://") || strings.ContainsAny(word, " =") {
		return
	}
	if mode == remoteSpecs && !strings.ContainsAny(word, ":@") {
		return // a local path
	}
	authority, _, _ := strings.Cut(word, "/")
	host := authority[strings.LastIndex(authority, "@")+1:]
	host, _, _ = strings.Cut(host, ":")
	if strings.ContainsAny(host, "$`{") && mode != remoteSpecs {
		hosts.add(host)
		return
	}
	if !strings.Contains(host, ".") || strings.IndexFunc(host, func(r rune) bool { return !isHostRune(r) }) >= 0 {
		return
	}
	if _, icann := publicsuffix.PublicSuffix(strings.ToLower(host)); icann {
		hosts.add(host)
	}
}

// wordText is a shell word after quote removal; expansions keep their "$" form.
func wordText(word *syntax.Word, get lookup) string {
	var b strings.Builder
	writeParts(&b, word.Parts, false, get)
	return b.String()
}

func writeParts(b *strings.Builder, parts []syntax.WordPart, quoted bool, get lookup) {
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value, quoted))
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			writeParts(b, p.Parts, true, get)
		case *syntax.ParamExp:
			writeParam(b, p, get)
		default:
			b.WriteString("$")
		}
	}
}

func writeParam(b *strings.Builder, p *syntax.ParamExp, get lookup) {
	if p.Param == nil {
		return
	}
	if get != nil && plainRef(p) {
		if value, ok := get(p.Param.Value); ok {
			b.WriteString(value)
			return
		}
	}
	b.WriteString("$" + p.Param.Value)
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
