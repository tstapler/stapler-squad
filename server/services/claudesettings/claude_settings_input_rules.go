package claudesettings

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/tstapler/stapler-squad/pkg/classifier"
)

// commandToolNames are the tools whose specifier is a command glob.
var commandToolNames = []string{"", "Bash", "PowerShell", "Monitor"}

func isCommandTool(name string) bool {
	return slices.ContainsFunc(commandToolNames, func(t string) bool { return strings.EqualFold(t, name) })
}

// inputRule builds "tool(spec)" for a tool that is neither a command nor a file tool,
// following https://code.claude.com/docs/en/permissions#tool-specific-permission-rules.
// Allow entries approve nothing of their own. A deny in a form not understood here asks.
func inputRule(base classifier.Rule, tool, spec string) classifier.Rule {
	base.ToolName = tool
	if strings.EqualFold(tool, "Agent") || strings.EqualFold(tool, "Task") {
		base.ToolName, base.ToolPattern = "", toolsPattern([]string{"Agent", "Task"}) // one tool, renamed over time
	}
	match := func(classifier.PathTarget) bool { return false }
	if base.Decision == classifier.AutoDeny {
		var known bool
		if match, known = inputMatcher(tool, spec); !known {
			asAsk(&base, "This rule's specifier cannot be checked, so confirm the call")
			match = func(classifier.PathTarget) bool { return true }
		}
	}
	base.Path = &classifier.PathRule{Spec: spec, Match: match}
	return base
}

func inputMatcher(tool, spec string) (func(classifier.PathTarget) bool, bool) {
	if strings.HasPrefix(tool, "mcp__") && spec != "*" {
		return nil, false // Claude Code skips MCP rules with parentheses
	}
	if spec != "" && strings.Trim(spec, "*") == "" {
		return func(classifier.PathTarget) bool { return true }, true // the whole tool, as with Bash(*)
	}
	name, value, isParam := strings.Cut(spec, ":")
	name, value = strings.TrimSpace(name), strings.TrimSpace(value)
	switch {
	case strings.EqualFold(tool, "WebFetch"):
		if !isParam || name != "domain" {
			return nil, false
		}
		return domainMatcher(value), true
	case isParam:
		return paramMatcher(name, value), true
	case strings.EqualFold(tool, "Agent") || strings.EqualFold(tool, "Task"):
		return paramMatcher("subagent_type", spec), true
	default:
		return nil, false
	}
}

// paramMatcher compares one scalar input parameter; "*" matches any run of characters.
func paramMatcher(name, value string) func(classifier.PathTarget) bool {
	// (?s) lets "*" span newlines; \z ends the value exactly, where "$" would not.
	re := regexp.MustCompile(`(?s)\A` + strings.ReplaceAll(regexp.QuoteMeta(value), `\*`, ".*") + `\z`)
	return func(t classifier.PathTarget) bool {
		switch v := t.ToolInput[name].(type) {
		case string, bool, float64:
			return re.MatchString(fmt.Sprint(v))
		default:
			return false
		}
	}
}

// domainMatcher implements WebFetch(domain:...): a leading "*." matches any depth of
// subdomain, "*" alone matches everything, and any other "*" stays within one label.
func domainMatcher(pattern string) func(classifier.PathTarget) bool {
	pattern = strings.TrimSuffix(strings.ToLower(pattern), ".")
	expr := strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, `[^.]*`)
	if rest, ok := strings.CutPrefix(pattern, "*."); ok {
		expr = `.+\.` + strings.ReplaceAll(regexp.QuoteMeta(rest), `\*`, `[^.]*`)
	}
	if pattern == "*" {
		expr = ".*"
	}
	re := regexp.MustCompile("^" + expr + "$")
	return func(t classifier.PathTarget) bool {
		raw, _ := t.ToolInput["url"].(string)
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil {
			return true // a URL that cannot be read is not shown to be outside the rule
		}
		return re.MatchString(strings.TrimSuffix(strings.ToLower(u.Hostname()), "."))
	}
}
