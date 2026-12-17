package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/domain"
)

// UserPRSource supplies a host's open PRs from somewhere other than GitHub's
// GraphQL API. Hosts register one with RegisterUserPRSource, or declare an
// external command in user-pr-sources.json so organisation-specific code can
// live outside this repository.
type UserPRSource interface {
	FetchUserPRs(ctx context.Context, host, login string) ([]UserPR, error)
}

var (
	userPRSourcesMu sync.RWMutex
	userPRSources   = map[string]UserPRSource{}
)

// RegisterUserPRSource routes host's PR polling to src instead of GraphQL.
func RegisterUserPRSource(host string, src UserPRSource) {
	userPRSourcesMu.Lock()
	defer userPRSourcesMu.Unlock()
	userPRSources[domain.NormalizeHost(host)] = src
}

func userPRSourceFor(host string) (UserPRSource, bool) {
	host = domain.NormalizeHost(host)
	userPRSourcesMu.RLock()
	src, ok := userPRSources[host]
	userPRSourcesMu.RUnlock()
	if ok {
		return src, true
	}
	return externalUserPRSourceFor(host)
}

const userPRSourcesFileName = "user-pr-sources.json"

// externalSourceConfig is one entry of user-pr-sources.json, keyed by host:
//
//	{"ghe.example.com": {"command": ["/path/to/prog", "--flag"]}}
//
// Arguments may reference set environment variables ($HOME/...); references
// to unset ones are passed through. The program receives STAPLER_SQUAD_PR_HOST
// and STAPLER_SQUAD_PR_LOGIN in its environment and prints a JSON array of UserPR objects on stdout. It never
// receives a GitHub token.
type externalSourceConfig struct {
	Command []string `json:"command"`
}

func externalUserPRSourceFor(host string) (UserPRSource, bool) {
	dir, err := config.GetConfigDir()
	if err != nil {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, userPRSourcesFileName))
	if err != nil {
		return nil, false
	}
	var cfg map[string]externalSourceConfig
	if json.Unmarshal(raw, &cfg) != nil {
		return nil, false
	}
	for h, c := range cfg {
		if domain.NormalizeHost(h) == host && len(c.Command) > 0 {
			cmd := make([]string, len(c.Command))
			for i, a := range c.Command {
				cmd[i] = expandSetEnv(a) // lets a shared file say $HOME/bin/prog
			}
			return execUserPRSource{command: cmd}, true
		}
	}
	return nil, false
}

var envRef = regexp.MustCompile(`\$(\{[A-Za-z_][A-Za-z0-9_]*\}|[A-Za-z_][A-Za-z0-9_]*)`)

// expandSetEnv is os.ExpandEnv that leaves unset references alone, so
// `sh -c '... $STAPLER_SQUAD_PR_LOGIN'` still resolves in the child.
func expandSetEnv(s string) string {
	return envRef.ReplaceAllStringFunc(s, func(ref string) string {
		if v, ok := os.LookupEnv(strings.Trim(ref, "${}")); ok {
			return v
		}
		return ref
	})
}

const execSourceMaxStdout = 8 << 20

// cappedBuffer keeps at most max bytes and records whether it dropped any.
type cappedBuffer struct {
	bytes.Buffer
	max       int
	truncated bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.Len(); len(p) > room {
		if room > 0 {
			b.Buffer.Write(p[:room])
		}
		b.truncated = true
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

type execUserPRSource struct{ command []string }

func (e execUserPRSource) FetchUserPRs(ctx context.Context, host, login string) ([]UserPR, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := safeexec.CommandContext(ctx, e.command[0], e.command[1:]...)
	// Minimal environment: never inherit GH_TOKEN/GITHUB_TOKEN or other secrets.
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"),
		"STAPLER_SQUAD_PR_HOST=" + host, "STAPLER_SQUAD_PR_LOGIN=" + login,
	}
	var stdout, stderr cappedBuffer
	stdout.max, stderr.max = execSourceMaxStdout, 4096
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("PR source %q: %w: %s", e.command[0], err, redactedSnippet(stderr.Bytes(), 300))
	}
	if stdout.truncated {
		return nil, fmt.Errorf("PR source %q: output exceeds %d bytes", e.command[0], execSourceMaxStdout)
	}
	out := stdout.Bytes()
	var prs []UserPR
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, fmt.Errorf("PR source %q: decode output: %w", e.command[0], err)
	}
	for i := range prs {
		prs[i].Host = host
		prs[i].AccountLogin = login
	}
	return prs, nil
}

var errNoLoginForREST = errors.New("REST PR source needs the account login")
