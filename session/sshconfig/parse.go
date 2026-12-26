package sshconfig

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
)

const defaultKnownHosts = "~/.ssh/known_hosts ~/.ssh/known_hosts2"

// directive applies one `ssh -G` line to r. warn records a set-but-ignored directive; a non-nil
// error is a *BlockedError.
type directive func(r *ResolvedSSHConfig, val string, warn func(string)) error

var directives = map[string]directive{
	"hostname":     func(r *ResolvedSSHConfig, v string, _ func(string)) error { r.Host = v; return nil },
	"user":         func(r *ResolvedSSHConfig, v string, _ func(string)) error { r.User = v; return nil },
	"hostkeyalias": func(r *ResolvedSSHConfig, v string, _ func(string)) error { r.HostKeyAlias = v; return nil },
	"port": func(r *ResolvedSSHConfig, v string, _ func(string)) error {
		r.Port, _ = strconv.Atoi(v)
		return nil
	},
	"serveraliveinterval": func(r *ResolvedSSHConfig, v string, _ func(string)) error {
		r.ServerAliveSeconds, _ = strconv.Atoi(v)
		return nil
	},
	"identityfile": func(r *ResolvedSSHConfig, v string, _ func(string)) error {
		r.IdentityFiles = append(r.IdentityFiles, v)
		return nil
	},
	"identitiesonly": func(r *ResolvedSSHConfig, v string, _ func(string)) error {
		r.IdentitiesOnly = truthy(v)
		return nil
	},
	"proxyjump": func(r *ResolvedSSHConfig, v string, _ func(string)) error {
		if !isNone(v) {
			r.ProxyJump = v
		}
		return nil
	},
	"proxycommand": func(r *ResolvedSSHConfig, v string, _ func(string)) error {
		if !isNone(v) {
			r.ProxyCommand = v
		}
		return nil
	},
	"userknownhostsfile": func(r *ResolvedSSHConfig, v string, warn func(string)) error {
		r.UserKnownHostsFile = v
		if v != defaultKnownHosts {
			warn("userknownhostsfile")
		}
		return nil
	},
	"canonicalizehostname": func(_ *ResolvedSSHConfig, v string, _ func(string)) error {
		if truthy(v) || strings.EqualFold(v, "always") {
			return &BlockedError{Directive: "CanonicalizeHostname"}
		}
		return nil
	},
	"certificatefile": func(_ *ResolvedSSHConfig, _ string, warn func(string)) error {
		warn("certificatefile")
		return nil
	},
	"forwardagent":  warnUnlessOff("forwardagent"),
	"controlmaster": warnUnlessOff("controlmaster"),
	"stricthostkeychecking": func(r *ResolvedSSHConfig, v string, warn func(string)) error {
		v = strings.ToLower(v)
		switch {
		case falsy(v):
			v = "no"
			warn("stricthostkeychecking=no")
		case v == "accept-new":
			warn("stricthostkeychecking=accept-new")
		}
		r.StrictHostKeyChecking = v
		return nil
	},
}

func warnUnlessOff(name string) directive {
	return func(_ *ResolvedSSHConfig, v string, warn func(string)) error {
		if v != "" && !falsy(v) {
			warn(name)
		}
		return nil
	}
}

// parseG parses `ssh -G` output ("key value" per line, keys lower-cased by ssh) and returns the
// supported fields plus the names of set-but-ignored directives, in order of appearance. The error is
// a *BlockedError when the output shows a directive that makes the resolved host untrustworthy.
func parseG(out []byte) (ResolvedSSHConfig, error) {
	var r ResolvedSSHConfig
	seen := map[string]bool{}
	warn := func(name string) {
		if !seen[name] {
			seen[name] = true
			r.Unsupported = append(r.Unsupported, name)
		}
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		key, val, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		apply, ok := directives[strings.ToLower(key)]
		if !ok {
			continue
		}
		if err := apply(&r, strings.TrimSpace(val), warn); err != nil {
			return r, err
		}
	}
	return r, sc.Err()
}

func truthy(v string) bool {
	switch strings.ToLower(v) {
	case "yes", "true", "on":
		return true
	}
	return false
}

func falsy(v string) bool {
	switch strings.ToLower(v) {
	case "no", "false", "off", "none":
		return true
	}
	return false
}

func isNone(v string) bool { return v == "" || strings.EqualFold(v, "none") }
