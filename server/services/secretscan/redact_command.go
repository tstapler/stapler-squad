package secretscan

import "strings"

// maxStoredCommandScan bounds the text redacted for a stored record, which keeps far less.
const maxStoredCommandScan = 8 * 1024

// StoredCommand is a command made safe to persist. Redact before truncating: a secret cut
// short no longer matches.
type StoredCommand struct {
	Text     string
	redacted bool
}

// RedactCommand removes secrets from a command that is about to be stored.
func RedactCommand(command string) StoredCommand {
	if len(command) > maxStoredCommandScan {
		command = command[:maxStoredCommandScan]
	}
	safe := RedactForModel(command)
	return StoredCommand{Text: safe, redacted: safe != command}
}

// Part keeps a value parsed from the original command only if redaction did not remove it:
// on its own it has lost the context that marked it as a secret.
func (c StoredCommand) Part(value string) string {
	if c.redacted && !strings.Contains(c.Text, value) {
		return ""
	}
	return value
}
