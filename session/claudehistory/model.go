package claudehistory

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// history.jsonl carries no model, so it is read from the tail of each conversation
// file. A conversation whose last assistant turn starts before the largest window
// reports no model.
var modelTailWindows = []int64{16 * 1024, 256 * 1024}

// modelByFile caches path -> modelStamp so a reload only re-reads files that changed.
var modelByFile sync.Map

type modelStamp struct {
	size    int64
	modTime time.Time
	model   string
}

// conversationFiles maps session ID to <projectsDir>/<project>/<sessionID>.jsonl.
// Unreadable directories are skipped: the model is optional metadata.
func conversationFiles(projectsDir string) map[string]string {
	files := make(map[string]string)
	projects, err := os.ReadDir(projectsDir)
	if err != nil {
		return files
	}
	for _, project := range projects {
		dir := filepath.Join(projectsDir, project.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if id, ok := strings.CutSuffix(e.Name(), ".jsonl"); ok && !e.IsDir() {
				files[id] = filepath.Join(dir, e.Name())
			}
		}
	}
	return files
}

// conversationModel returns the model of the latest assistant turn in path, or "".
func conversationModel(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if v, ok := modelByFile.Load(path); ok {
		if s := v.(modelStamp); s.size == info.Size() && s.modTime.Equal(info.ModTime()) {
			return s.model
		}
	}
	file, err := os.Open(path) // #nosec G304 -- path comes from conversationFiles' directory listing
	if err != nil {
		return ""
	}
	defer file.Close() //nolint:errcheck

	model := ""
	for _, window := range modelTailWindows {
		start := max(info.Size()-window, 0)
		tail, err := io.ReadAll(io.NewSectionReader(file, start, info.Size()-start))
		if err != nil {
			return ""
		}
		if model = lastAssistantModel(tail); model != "" || start == 0 {
			break
		}
	}
	modelByFile.Store(path, modelStamp{size: info.Size(), modTime: info.ModTime(), model: model})
	return model
}

func lastAssistantModel(tail []byte) string {
	lines := bytes.Split(tail, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		if !bytes.Contains(lines[i], []byte(`"model"`)) {
			continue
		}
		var turn struct {
			Type    string `json:"type"`
			Message struct {
				Model string `json:"model"`
			} `json:"message"`
		}
		// "<synthetic>" marks turns Claude Code wrote itself, such as API errors.
		if json.Unmarshal(lines[i], &turn) == nil && turn.Type == "assistant" &&
			turn.Message.Model != "" && turn.Message.Model != "<synthetic>" {
			return turn.Message.Model
		}
	}
	return ""
}
