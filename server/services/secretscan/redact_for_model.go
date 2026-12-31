package secretscan

import "regexp"

// modelRedactions are broader than secretPatterns: they only remove text on its way
// to a model, where over-redaction costs little, and never decide a deny. Order
// matters: whole blocks and URL userinfo before the name/value forms.
var modelRedactions = []struct {
	pattern *regexp.Regexp
	replace string
}{
	{regexp.MustCompile(`(?s)-----BEGIN[A-Z ]*PRIVATE KEY(?: BLOCK)?-----.*?(?:-----END[A-Z ]*PRIVATE KEY(?: BLOCK)?-----|\z)`), redactedPlaceholder},
	// A key body without its header: base64 of a DER, OpenSSH or PEM prefix.
	{regexp.MustCompile(`\b(?:MII|b3BlbnNzaC1rZXktdjE|LS0tLS1CRUdJTi)[A-Za-z0-9+/]{16,}={0,2}(?:\s+[A-Za-z0-9+/]{16,}={0,2})*`), redactedPlaceholder},
	// scheme://userinfo@host, where userinfo may itself contain "@".
	{regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^\s/?#"'<>]+@`), "${1}" + redactedPlaceholder + "@"},
	{regexp.MustCompile(`(?:glpat-[A-Za-z0-9_-]{16,}|AIza[0-9A-Za-z_-]{30,}|ASIA[0-9A-Z]{16}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`), redactedPlaceholder},
	{regexp.MustCompile(`(?i)((?:set-)?cookie["']?[ \t]*:[ \t]*)[^\r\n"']+`), "${1}" + redactedPlaceholder},
	// Authorization headers of any scheme, then bare Bearer credentials (Basic is an ordinary word; its header form is the rule above).
	{regexp.MustCompile(`(?i)(authorization["']?[ \t]*[:=][ \t]*["']?)[^\r\n"']+`), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(`(?i)\b(bearer)([ \t]+)[A-Za-z0-9._~+/=-]{8,}`), "${1}${2}" + redactedPlaceholder},
	// A name containing a secret word anywhere, with its value on this line or the next.
	{regexp.MustCompile(`(?i)(\b[\w.-]*(?:secret|token|passw(?:or)?d|pwd|api[_-]?key|private[_-]?key|credential)[\w.-]*["']?[ \t]*[:=][ \t]*(?:\r?\n[ \t]*)?)(?:"[^"\r\n]*"|'[^'\r\n]*'|[^\s"'&]+)`), "${1}" + redactedPlaceholder},
}

// RedactForModel removes secrets from text that is about to be sent to a model.
func RedactForModel(text string) string {
	for _, r := range commandRedactions {
		text = r.pattern.ReplaceAllString(text, r.replace)
	}
	for _, r := range modelRedactions {
		text = r.pattern.ReplaceAllString(text, r.replace)
	}
	text, _ = RedactSecrets(text)
	return text
}
