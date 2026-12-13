// Package termcheck is the termcheck command shared by cmd/termcheck and
// `promoguard termcheck`.
package termcheck

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tstapler/stapler-squad/tools/promolib/gitbase"
	"github.com/tstapler/stapler-squad/tools/promolib/termscan"
)

// AllowlistPath is the repo-relative allow-list file.
const AllowlistPath = "tools/promo/termcheck/allowlist.txt"

// BudgetsPath and OCRAllowlistPath are the repo-relative defaults for media-text mode.
const (
	BudgetsPath      = "tools/promo/budgets.json"
	OCRAllowlistPath = "tools/promo/ocr-allowlist.txt"
)

// Exit codes.
const (
	ExitOK       = 0
	ExitFindings = 1
	ExitError    = 2
)

// Run executes termcheck with args (without the program name) and returns the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("termcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	mode := fs.String("mode", "source", "source (tracked files), dist (built site dir) or media-text (DOM text dump dir)")
	repo := fs.String("repo", ".", "repository root (source mode)")
	base := fs.String("base", "", "read the allow-list from this base commit instead of the working tree (CI uses HEAD^1)")
	allowPath := fs.String("allowlist", AllowlistPath, "allow-list path, repo-relative")
	dir := fs.String("dir", "", "directory to scan (dist and media-text modes)")
	budgets := fs.String("budgets", BudgetsPath, "budgets file read for ocrMinConfidence (media-text mode; absent means the default)")
	ocrAllow := fs.String("ocr-allowlist", OCRAllowlistPath, "OCR false-positive allow-list, shot-name:reason (media-text mode; absent means empty)")
	minWords := fs.Int("min-words", 0, "media-text mode: fail unless OCR recognised at least this many words in total")
	minPerSource := fs.Int("min-words-per-source", 0, "media-text mode: fail unless OCR recognised at least this many words in each image or video")
	leakIgnore := fs.String("leak-ignore", "", "leak mode: comma-separated documented fake path prefixes removed before matching (tests/demo/scenario/leak_test.go)")
	hosts := fs.String("capture-hosts", "", "leak mode: comma-separated host names that must not appear; this host's name is always added")
	redact := fs.Bool("redact", false, "name only the file and line of a finding, never the term (CI logs are public)")
	patterns := fs.String("patterns", "banned", "banned (trademark terms) or leak (paths, tokens, emails; needs -dir)")
	if err := fs.Parse(args); err != nil {
		return ExitError
	}
	if *patterns == "leak" {
		return runLeak(*dir, *redact, splitList(*leakIgnore), splitList(*hosts), stdout, stderr)
	}
	if *patterns != "banned" {
		fmt.Fprintf(stderr, "termcheck: unknown -patterns %q (want banned or leak)\n", *patterns)
		return ExitError
	}
	if *mode == "media-text" {
		return runMediaText(*dir, *budgets, *ocrAllow, wordFloors{*minWords, *minPerSource}, redactor(*redact), stdout, stderr)
	}
	res, err := run(*mode, *repo, *base, *allowPath, *dir)
	if err != nil {
		fmt.Fprintln(stderr, "termcheck:", err)
		return ExitError
	}
	show := redactor(*redact)
	for _, f := range res.Findings {
		fmt.Fprintln(stdout, show(f.String()))
	}
	for _, s := range res.Stale {
		fmt.Fprintf(stdout, "stale allow-list entry (file no longer contains a banned term): %s\n", s)
	}
	if res.Clean() {
		return ExitOK
	}
	return ExitFindings
}

var quotedTerm = regexp.MustCompile(`banned term "(?:[^"\\]|\\.)*"`)

// redactor returns the identity, or a function that drops the quoted term from a diagnostic
// line and any banned term in the file name it names.
func redactor(on bool) func(string) string {
	if !on {
		return func(s string) string { return s }
	}
	return func(s string) string {
		return termscan.RedactTerms(quotedTerm.ReplaceAllString(s, "banned term (redacted)"))
	}
}

func run(mode, repoDir, base, allowPath, dir string) (termscan.Result, error) {
	switch mode {
	case "source":
		return runSource(repoDir, base, allowPath)
	case "dist":
		if dir == "" {
			return termscan.Result{}, fmt.Errorf("-dir is required for -mode=%s", mode)
		}
		return termscan.Scan(termscan.DirSource{Dir: dir}, termscan.Options{AllPaths: true, ScanNames: true})
	default:
		return termscan.Result{}, fmt.Errorf("unknown -mode %q (want source, dist or media-text)", mode)
	}
}

func runSource(repoDir, base, allowPath string) (termscan.Result, error) {
	r, err := gitbase.Open(repoDir)
	if err != nil {
		return termscan.Result{}, err
	}
	data, err := readAllowlist(r, repoDir, base, allowPath)
	if err != nil {
		return termscan.Result{}, err
	}
	allow, err := termscan.ParseAllowlist(data)
	if err != nil {
		return termscan.Result{}, err
	}
	return termscan.Scan(termscan.GitSource{Repo: r, Root: repoDir}, termscan.Options{Allow: allow})
}

// readAllowlist returns the allow-list bytes; an absent file is an empty list.
func readAllowlist(r *gitbase.Repo, repoDir, base, allowPath string) ([]byte, error) {
	var data []byte
	var err error
	if base != "" {
		data, err = r.ReadBlob(base, allowPath)
		if errors.Is(err, gitbase.ErrNotFound) {
			return nil, nil
		}
		return data, err
	}
	data, err = os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(allowPath)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func runLeak(dir string, redact bool, ignore, hosts []string, stdout, stderr io.Writer) int {
	if dir == "" {
		fmt.Fprintln(stderr, "termcheck: -dir is required for -patterns=leak")
		return ExitError
	}
	// The media is scanned on the machine that captured it, so its name must not be in it.
	own, err := os.Hostname()
	if err != nil {
		fmt.Fprintln(stderr, "termcheck:", err)
		return ExitError
	}
	found, err := termscan.ScanLeaks(termscan.DirSource{Dir: dir}, ignore, termscan.HostPatterns(append(hosts, own))...)
	if err != nil {
		fmt.Fprintln(stderr, "termcheck:", err)
		return ExitError
	}
	for _, f := range found {
		if redact {
			// The match is the leaked text itself; CI logs are public.
			fmt.Fprintln(stdout, termscan.RedactTerms(fmt.Sprintf("%s:%d: leak (%s)", f.Path, f.Line, f.Pattern)))
			continue
		}
		fmt.Fprintln(stdout, f)
	}
	if len(found) > 0 {
		return ExitFindings
	}
	return ExitOK
}
