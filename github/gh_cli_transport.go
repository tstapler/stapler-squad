package github

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/domain"
)

// GHCLIToken is the keychain value for an account imported from the gh CLI.
// It is a marker, not a credential: requests carrying it are executed through
// `gh api`, so gh keeps ownership of the real credential (which on managed gh
// builds is never exposed by `gh auth token`).
const GHCLIToken = "gh-cli:delegated"

const ghCLIBearer = "Bearer " + GHCLIToken

// ghCLIRoundTripper routes requests authenticated with GHCLIToken through
// `gh api`; every other request goes to next unchanged.
type ghCLIRoundTripper struct {
	next http.RoundTripper
	// run executes gh and returns its stdout; overridable in tests.
	run func(ctx context.Context, args []string, stdin []byte) ([]byte, error)
	// allowHost gates which hosts gh may be pointed at; nil uses knownGHHost.
	allowHost func(host string) bool
}

// knownGHHost reports whether host is github.com, a configured keychain
// account host, or a host the gh CLI itself is logged in to. It keeps a
// request-controlled URL from steering `gh api --hostname` at an arbitrary
// server (gh would send its credential there).
func knownGHHost(host string) bool {
	if host == "" || strings.HasPrefix(host, "-") || strings.ContainsAny(host, " \t\r\n/@") {
		return false
	}
	h := domain.NormalizeHost(host)
	if domain.IsGitHubCom(h) || h == "api.github.com" {
		return true
	}
	for _, ref := range ListKeychainAccounts() {
		if domain.NormalizeHost(ref.Host) == h {
			return true
		}
	}
	if cli, err := ListCLIHosts(); err == nil {
		for _, c := range cli {
			if domain.NormalizeHost(c.Host) == h {
				return true
			}
		}
	}
	return false
}

func (t *ghCLIRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("Authorization") != ghCLIBearer {
		return t.next.RoundTrip(req)
	}
	allow := t.allowHost
	if allow == nil {
		allow = knownGHHost
	}
	if !allow(req.URL.Host) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, fmt.Errorf("gh api: refusing unknown host %q", req.URL.Host)
	}
	var body []byte
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("gh api: read request body: %w", err)
		}
		body = b
	}
	args := ghAPIArgs(req, len(body) > 0)

	ctx, cancel := context.WithTimeout(req.Context(), 60*time.Second)
	defer cancel()
	run := t.run
	if run == nil {
		run = runGHAPI
	}
	out, err := run(ctx, args, body)
	// gh exits non-zero on 4xx/5xx but still prints the response with -i, so a
	// parseable response wins over the exit error.
	resp, perr := http.ReadResponse(bufio.NewReader(bytes.NewReader(out)), req)
	if perr != nil {
		if err != nil {
			return nil, fmt.Errorf("gh api: %w", err)
		}
		return nil, fmt.Errorf("gh api: parse response: %w", perr)
	}
	return resp, nil
}

// ghAPIArgs maps req onto `gh api` arguments. The host and endpoint come from
// the request URL and are passed as argv entries, never through a shell.
func ghAPIArgs(req *http.Request, hasBody bool) []string {
	host := req.URL.Host
	path := strings.TrimPrefix(req.URL.Path, "/")
	switch {
	case host == "api.github.com":
		host = "github.com"
	case strings.HasPrefix(path, "api/v3/"):
		path = strings.TrimPrefix(path, "api/v3/")
	case path == "api/graphql":
		path = "graphql"
	}
	endpoint := path
	if req.URL.RawQuery != "" {
		endpoint += "?" + req.URL.RawQuery
	}
	args := []string{"api", "-i", "--hostname", host, "-X", req.Method}
	for _, h := range []string{"Accept", "X-GitHub-Api-Version", "If-None-Match", "Content-Type"} {
		if v := req.Header.Get(h); v != "" {
			args = append(args, "-H", h+": "+v)
		}
	}
	if hasBody {
		args = append(args, "--input", "-")
	}
	return append(args, "--", endpoint)
}

func runGHAPI(ctx context.Context, args []string, stdin []byte) ([]byte, error) {
	cmd := safeexec.CommandContext(ctx, "gh", args...)
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	return runGHCLICommand(ctx, "api", func() ([]byte, error) { return cmd.Output() })
}
