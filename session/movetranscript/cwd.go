package movetranscript

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

// CWDPolicy is how embedded working-directory paths are handled on placement.
// SP-1 (project_plans/session-move-federation/spikes/sp1-resume.md) showed the
// CLI tolerates a stale embedded cwd, so bytes are copied unmodified; Place never
// rewrites a transcript. Re-run SP-1 if a CLI upgrade breaks resume.
const CWDPolicy = "copy_as_is"

const maxTranscriptLine = 16 << 20

// EmbeddedCWDs returns the distinct "cwd" values found in a transcript, sorted, for
// the audit record. Lines that are not JSON objects are skipped and counted.
func EmbeddedCWDs(r io.Reader) (cwds []string, skipped int, err error) {
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxTranscriptLine)
	for sc.Scan() {
		var rec struct {
			CWD string `json:"cwd"`
		}
		if json.Unmarshal(sc.Bytes(), &rec) != nil {
			skipped++
			continue
		}
		if rec.CWD != "" {
			seen[rec.CWD] = true
		}
	}
	if err := sc.Err(); err != nil {
		return nil, skipped, fmt.Errorf("movetranscript: scan transcript: %w", err)
	}
	for c := range seen {
		cwds = append(cwds, c)
	}
	sort.Strings(cwds)
	return cwds, skipped, nil
}
