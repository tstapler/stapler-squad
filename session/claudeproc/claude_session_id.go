package claudeproc

import (
	"encoding/json"
	"strings"
)

// ParseJSONField extracts a string field value from a JSON blob.
// Works with both --output-format json (single object) and stream-json (one
// JSON object per line). Searches recursively through nested objects, so it
// handles both top-level fields (e.g. "result") and nested fields (e.g.
// "session_id" inside a "data" sub-object). Returns empty string if the field
// is not found or its value is not a string.
func ParseJSONField(output, field string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, field) {
			continue
		}
		var tree interface{}
		if err := json.Unmarshal([]byte(line), &tree); err != nil {
			continue
		}
		if s := searchJSONString(tree, field); s != "" {
			return s
		}
	}
	return ""
}

// searchJSONString recursively searches a parsed JSON tree for the first
// occurrence of a string-valued field with the given key.
func searchJSONString(v interface{}, field string) string {
	switch val := v.(type) {
	case map[string]interface{}:
		if s, ok := val[field]; ok {
			if str, ok := s.(string); ok {
				return str
			}
		}
		for _, child := range val {
			if s := searchJSONString(child, field); s != "" {
				return s
			}
		}
	case []interface{}:
		for _, item := range val {
			if s := searchJSONString(item, field); s != "" {
				return s
			}
		}
	}
	return ""
}

// ParseClaudeSessionID extracts the "session_id" value from a JSON blob
// (both --output-format json and --output-format stream-json).
// Returns empty string if not found.
func ParseClaudeSessionID(output string) string {
	return ParseJSONField(output, "session_id")
}
