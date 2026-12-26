package scenario

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	modelSonnet = "claude-sonnet-4-6"
	modelOpus   = "claude-opus-4-8"
	modelHaiku  = "claude-haiku-4-5"
)

type conversation struct {
	project, prompt, reply string
	age                    time.Duration
	model                  string
}

func conversations() []conversation {
	const day = 24 * time.Hour
	return []conversation{
		{"checkout-service", "Fix the flaky checkout test", "I pinned the clock and removed a real sleep; the test passed 50 runs in a row.", 3 * time.Hour, modelSonnet},
		{"search-service", "Rebuild the stale search index", "The index job now records its high-water mark, so a restart resumes where it stopped.", 9 * time.Hour, modelOpus},
		{"order-service", "Add pagination to order history", "The endpoint returns 50 orders per page with an opaque cursor.", 26 * time.Hour, modelSonnet},
		{"infra-modules", "Tune the autoscaling thresholds", "I raised the target CPU to 65 percent and added a scale-down delay.", 50 * time.Hour, modelOpus},
		{"storefront", "Add a dark mode toggle", "The toggle follows the system setting until the shopper overrides it.", 74 * time.Hour, modelHaiku},
		{"checkout-service", "Explain the retry backoff", "Retries double from 200 ms and stop after five attempts.", 98 * time.Hour, modelHaiku},
		{"search-service", "Plan the search ranking rewrite", "I wrote the plan in three steps, starting with a golden set of queries.", 40 * day, modelOpus},
		{"order-service", "Rename the order status column", "The migration adds the new column, backfills it and drops the old one later.", 55 * day, modelSonnet},
	}
}

// Claude keeps its history index and transcripts in ~/.claude, which the History page reads.
func historyBundle(ref time.Time) Bundle {
	var index bytes.Buffer
	enc := json.NewEncoder(&index)
	convs := conversations()
	files := make([]HomeFile, 0, len(convs)+1)
	for i, c := range convs {
		id := fmt.Sprintf("00000000-0000-4000-9000-%012d", i+1)
		at := ago(ref, c.age)
		project := "/demo/shop/" + c.project
		// Encoding plain maps of strings and numbers cannot fail.
		_ = enc.Encode(map[string]any{"display": c.prompt, "timestamp": at.UnixMilli(), "project": project, "sessionId": id})
		var body bytes.Buffer
		te := json.NewEncoder(&body)
		for j, m := range []struct{ role, text string }{{"user", c.prompt}, {"assistant", c.reply}} {
			msg := map[string]any{"role": m.role, "content": []map[string]any{{"type": "text", "text": m.text}}}
			if m.role == "assistant" {
				msg["model"] = c.model
			}
			_ = te.Encode(map[string]any{
				"type": m.role, "sessionId": id, "uuid": fmt.Sprintf("%s-%d", id, j), "cwd": project,
				"timestamp": at.Add(time.Duration(j) * 20 * time.Second).UTC().Format(time.RFC3339), "message": msg,
			})
		}
		files = append(files, HomeFile{Path: "projects/" + strings.ReplaceAll(project, "/", "-") + "/" + id + ".jsonl", Body: body.String(), ModTime: at})
	}
	files = append(files, HomeFile{Path: "history.jsonl", Body: index.String(), ModTime: ago(ref, time.Hour)})
	return Bundle{HomeFiles: files}
}
