package remotespec

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var aliasPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@:-]{0,127}$`)

// SSHConfigAlias is a Host alias handed to ssh as a positional argument. It
// can never start with "-" or contain "=" or whitespace, so it cannot be read
// as an option.
type SSHConfigAlias string

// NewSSHConfigAlias validates s.
func NewSSHConfigAlias(s string) (SSHConfigAlias, error) {
	if s == "" {
		return "", errors.New("ssh config alias is empty")
	}
	if strings.HasPrefix(s, "-") {
		return "", fmt.Errorf("ssh config alias %q must not start with \"-\"", s)
	}
	if strings.Contains(s, "=") {
		return "", fmt.Errorf("ssh config alias %q must not contain \"=\"", s)
	}
	if !aliasPattern.MatchString(s) {
		return "", fmt.Errorf("ssh config alias %q has invalid characters or is too long", s)
	}
	return SSHConfigAlias(s), nil
}

func (a SSHConfigAlias) String() string { return string(a) }
