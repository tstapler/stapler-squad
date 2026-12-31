package secretscan

import "regexp"

const (
	// A quoted literal or a bare word; a variable reference or a flag is not a value.
	quotedValue  = `"[^"$\n][^"\n]*"|'[^'\n]+'`
	bareValue    = `[^\s"'$<>|;&()\-][^\s"'<>|;&()]*`
	commandValue = `(?:` + quotedValue + `|` + bareValue + `)`
	// The rest of one command: stops at a pipe or separator outside quotes.
	sameCommand = `(?:[^\n|;&"']|"[^"\n]*"|'[^'\n]*')*?`
	// The program name as a command word, not part of a path or a longer name.
	commandStart = `(?:^|[\s;&|(]|bin/)`
	curlUser     = `(` + commandStart + `curl` + sameCommand + `[ \t](?:-[a-zA-Z]*u[ \t]*|--user(?:=|[ \t]+))`
)

// commandRedactions cover secrets that a command takes without a telling name beside them.
// Each is tied to the program or flag that makes the word a secret, so that look-alikes
// such as "mkdir -p" or "ssh -p 22" are left alone. Other forms are not recognized.
var commandRedactions = []struct {
	pattern *regexp.Regexp
	replace string
}{
	{regexp.MustCompile(`((?:^|[\s"'])--token(?:=|[ \t]+))(?:` + quotedValue + `|[^\s"'$<>|;&()\-][^\s"'<>|;&()]{5,})`), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(`(` + commandStart + `sshpass(?:[ \t]+-v)*[ \t]+-p[ \t]*)` + commandValue), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(`(` + commandStart + `(?:mysql|mysqldump|mysqladmin|mysqlimport|mariadb|mariadb-dump)\b` + sameCommand + `[ \t]-p)` + commandValue), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(curlUser + `"[^":\n]*:)[^"$\n][^"\n]*`), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(curlUser + `'[^':\n]*:)[^'$\n][^'\n]*`), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(curlUser + `[^\s"':$]+:)` + bareValue), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(`(` + commandStart + `op[ \t]` + sameCommand + `--session(?:=|[ \t]+))` + commandValue), "${1}" + redactedPlaceholder},
	// The trailing group keeps "vault login -method=userpass username=bob" whole.
	{regexp.MustCompile(`(?m)(` + commandStart + `vault[ \t]+login(?:[ \t]+-[\w-]+(?:=\S+)?)*[ \t]+)(?:` + quotedValue + `|[^\s"'$<>|;&()\-=][^\s"'<>|;&()=]*)([ \t\n;&|<>)]|$)`), "${1}" + redactedPlaceholder + "${2}"},
	{regexp.MustCompile(`(\b(?:echo|printf)(?:[ \t]+-[neE]+|[ \t]+(?:'%s(?:\\n)?'|"%s(?:\\n)?"|%s))*[ \t]+)` + commandValue + `([ \t]*\|[^\n|;&]*[ \t](?:--password-stdin|--with-token)\b)`), "${1}" + redactedPlaceholder + "${2}"},
	{regexp.MustCompile(`((?:--password-stdin|--with-token)\b[^\n|;&]*?<<<[ \t]*)` + commandValue), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(`(` + commandStart + `aws[ \t]` + sameCommand + `configure[ \t]+set[ \t]+(?:[\w.-]+\.)?aws_(?:secret_access_key|session_token)[ \t]+)` + commandValue), "${1}" + redactedPlaceholder},
}

const secretName = `(?:secret|token|passw(?:or)?d|pwd|api[_-]?key|private[_-]?key|credential)`

// cutTailRedactions match a secret that text cut off mid-value leaves unterminated.
var cutTailRedactions = []struct {
	pattern *regexp.Regexp
	replace string
}{
	// An open quote after a secret name or a secret-taking argument.
	{regexp.MustCompile(`(?i)((?:\b[\w.-]*` + secretName + `[\w.-]*(?:\\?["'])?[ \t]*[:=]|aws_(?:secret_access_key|session_token)[ \t]|<<<)[ \t]*(?:\r?\n[ \t]*)?\\?)(?:"[^"]*|'[^']*)$`), "${1}" + redactedPlaceholder},
	// A flag value, which may be too short for the other rules once cut.
	{regexp.MustCompile(`((?:--[\w-]*(?i:` + secretName + `)[\w-]*(?:=|[ \t]+)|\bsshpass[ \t]+-p[ \t]*|\b(?:mysql|mariadb)[\w-]*\b[^\n|;&]*?[ \t]-p|--session(?:=|[ \t]+)))(?:"[^"]*|'[^']*|[^\s"'$\-][^\s"']*)$`), "${1}" + redactedPlaceholder},
	// scheme://user:password with the "@" cut off. A host and port also match.
	{regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^\s/?#"'<>@]*:[^\s/?#"'<>@]*$`), "${1}" + redactedPlaceholder},
}

// RedactCutTail removes what may be the start of a secret from the end of text known to have
// been cut short, where RedactForModel needs the whole value to recognize it.
func RedactCutTail(text string) string {
	for _, r := range cutTailRedactions {
		text = r.pattern.ReplaceAllString(text, r.replace)
	}
	return text
}
