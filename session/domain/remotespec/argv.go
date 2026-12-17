package remotespec

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	placeholderTarget = "{target}"
	placeholderName   = "{name}"
	doubleDash        = "--"
)

var (
	targetPattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@:/-]{0,127}$`)
	remoteNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

// TargetName is the workspace/host identifier substituted for {target}. It
// cannot start with "-", contains no separators or control bytes, and has no
// ".." path segment.
type TargetName string

// NewTargetName validates s.
func NewTargetName(s string) (TargetName, error) {
	if s == "" {
		return "", errors.New("target name is empty")
	}
	if strings.HasPrefix(s, "-") {
		return "", fmt.Errorf("target name %q must not start with \"-\"", s)
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return "", fmt.Errorf("target name %q contains a \"..\" path segment", s)
		}
	}
	if !targetPattern.MatchString(s) {
		return "", fmt.Errorf("target name %q has invalid characters or is too long", s)
	}
	return TargetName(s), nil
}

func (t TargetName) String() string { return string(t) }

// ValidateRemoteName checks the grammar of a command-bearing remote's name
// (known_hosts treats whitespace and "* ? ! , |" specially). {name} is substituted as a whole
// argv element, so a leading "-" (an option) and "." or ".." are refused.
func ValidateRemoteName(name string) error {
	if !remoteNamePattern.MatchString(name) {
		return fmt.Errorf("remote name %q must match %s", name, remoteNamePattern)
	}
	if strings.HasPrefix(name, "-") || name == "." || name == ".." {
		return fmt.Errorf("remote name %q must not start with \"-\" or be \".\" or \"..\"", name)
	}
	return nil
}

// CommandArgv is the operator-supplied wrapper argv, run with no shell.
type CommandArgv []string

// Validate checks the argv for a saved remote of the given kind: closed
// placeholder set (whole elements only), balanced braces, a literal binary and,
// where the kind's table row says so, a literal "--" before the remote command.
func (a CommandArgv) Validate(kind RemoteKind) error {
	caps, ok := capabilityTable[kind]
	if !ok {
		return fmt.Errorf("unknown remote kind %q", kind)
	}
	if !caps.hasField(FieldCommand) {
		return fmt.Errorf("remote kind %q takes no command", kind)
	}
	if len(a) == 0 || a[0] == "" {
		return errors.New("command is empty")
	}
	if strings.ContainsAny(a[0], "{}") {
		return errors.New("command binary must be a literal path, not a placeholder")
	}
	hasDash := false
	for _, el := range a {
		if strings.ContainsRune(el, 0) {
			return errors.New("command element contains a NUL byte")
		}
		if err := validateElement(el); err != nil {
			return err
		}
		if el == doubleDash {
			hasDash = true
		}
	}
	if caps.RequiresDoubleDash && !hasDash {
		return errors.New(`missing "--" before remote command`)
	}
	return nil
}

// validateElement allows an element to be a literal or exactly one known placeholder.
func validateElement(el string) error {
	if !strings.ContainsAny(el, "{}") {
		return nil
	}
	if err := checkBalanced(el); err != nil {
		return err
	}
	if el == placeholderTarget || el == placeholderName {
		return nil
	}
	// Balanced and not a whole known placeholder: name the first token.
	start := strings.IndexByte(el, '{')
	end := strings.IndexByte(el[start:], '}') + start
	tok := el[start : end+1]
	if tok != placeholderTarget && tok != placeholderName {
		return fmt.Errorf("unknown placeholder %s", tok)
	}
	return fmt.Errorf("placeholder %s must be a whole element", tok)
}

func checkBalanced(el string) error {
	open := false
	for _, r := range el {
		switch r {
		case '{':
			if open {
				return errors.New("unbalanced brace")
			}
			open = true
		case '}':
			if !open {
				return errors.New("unbalanced brace")
			}
			open = false
		}
	}
	if open {
		return errors.New("unbalanced brace")
	}
	return nil
}

// Expand substitutes {target} and {name} as whole elements and returns a new
// slice. The argv must already pass Validate for its kind; a value is checked
// again here so a hand-built TargetName cannot smuggle an option.
func (a CommandArgv) Expand(target TargetName, name string) ([]string, error) {
	out := make([]string, len(a))
	for i, el := range a {
		switch el {
		case placeholderTarget:
			if _, err := NewTargetName(string(target)); err != nil {
				return nil, err
			}
			out[i] = string(target)
		case placeholderName:
			if err := ValidateRemoteName(name); err != nil {
				return nil, err
			}
			out[i] = name
		default:
			if err := validateElement(el); err != nil {
				return nil, err
			}
			out[i] = el
		}
	}
	return out, nil
}
