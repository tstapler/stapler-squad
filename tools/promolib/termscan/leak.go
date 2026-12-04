package termscan

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Pattern is one leak pattern: text that must never reach published media.
type Pattern struct {
	// Name says what the pattern guards against.
	Name string
	re   *regexp.Regexp
}

// Find returns the first match in text, or "" if none.
func (p Pattern) Find(text string) string { return p.re.FindString(text) }

// HostPatterns returns patterns for the given host names (the machines that captured or
// scan the media), each in full and by its first label. Short and generic names are skipped.
func HostPatterns(hosts []string) []Pattern {
	generic := map[string]bool{"localhost": true, "runner": true, "ubuntu": true, "debian": true, "fedora": true, "archlinux": true}
	seen := map[string]bool{}
	var out []Pattern
	for _, host := range hosts {
		host = strings.ToLower(strings.TrimSpace(host))
		first, _, _ := strings.Cut(host, ".")
		for _, name := range []string{host, first} {
			if len(name) < 4 || generic[name] || seen[name] {
				continue
			}
			seen[name] = true
			expr := `(?i)(?:^|[^a-z0-9])` + regexp.QuoteMeta(name) + `(?:$|[^a-z0-9])`
			out = append(out, Pattern{Name: "capture host name", re: regexp.MustCompile(expr)})
		}
	}
	return out
}

// LeakPatterns returns freshly compiled leak patterns (R14): developer and CI
// paths, hostnames, tokens and email addresses. It is a function, not a package
// variable, because gochecknoglobals covers this package; callers that loop
// should call it once.
func LeakPatterns() []Pattern {
	def := []struct{ name, expr string }{
		{"linux home directory", `/home/`},
		// OCR often reads a leading "/" as "J".
		{"macOS home directory", `(?:/|\b[Jj])Users/`},
		{"mktemp directory", `/tmp/tmp\.`},
		{"GitHub token", `ghp_[A-Za-z0-9]`},
		{"internal hostname", `\.internal\b`},
		{"Tailscale hostname", `(?i)\.ts\.net\b`},
		// A name before ".local", not itself dot-prefixed, keeps "~/.local/bin",
		// ".env.local" and "settings.local.json" out.
		{"mDNS hostname", `(?i)(?:^|[^.\w-])(?:[a-z0-9][a-z0-9-]*\.)+local(?:$|[^.\w-]|\.(?:$|\s))`},
		{"CI runner user", `\brunneradmin\b`},
		{"email address", `[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`},
	}
	out := make([]Pattern, len(def))
	for i, d := range def {
		out[i] = Pattern{Name: d.name, re: regexp.MustCompile(d.expr)}
	}
	return out
}

// LeakFinding is one leak pattern match.
type LeakFinding struct {
	Path    string
	Line    int
	Pattern string
	Match   string
}

func (f LeakFinding) String() string {
	return fmt.Sprintf("%s:%d: leak (%s): %q", f.Path, f.Line, f.Pattern, f.Match)
}

// ScanLeaks checks every readable text file of src against LeakPatterns and extra.
// Lines containing an entry of ignore (for example a documented fake path
// prefix) have that entry removed before matching.
func ScanLeaks(src Source, ignore []string, extra ...Pattern) ([]LeakFinding, error) {
	files, err := src.Files()
	if err != nil {
		return nil, err
	}
	pats := append(LeakPatterns(), extra...)
	var out []LeakFinding
	for _, p := range files {
		data, err := src.Read(p)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, err)
		}
		if data == nil || isBinary(data) {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			for _, ig := range ignore {
				line = strings.ReplaceAll(line, ig, "")
			}
			for _, pat := range pats {
				if m := pat.Find(line); m != "" {
					out = append(out, LeakFinding{Path: p, Line: i + 1, Pattern: pat.Name, Match: m})
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	return out, nil
}
