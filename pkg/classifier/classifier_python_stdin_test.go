package classifier

import "testing"

func TestClassify_should_DecidePythonStdinHeredoc_By_ItsLiteralBody(t *testing.T) {
	t.Parallel()
	c := NewRuleBasedClassifier()
	cases := []struct {
		name string
		cmd  string
		want ClassificationDecision
	}{
		{"safe stdlib body", "python3 -I - <<'EOF'\nimport json\nprint(json.dumps(1))\nEOF", AutoAllow},
		{"safe body after cd", "cd /tmp/x && python3 - <<'EOF'\nimport json, sys\nprint(sys.argv)\nEOF", AutoAllow},
		{"non-stdlib import", "python3 - <<'EOF'\nimport os\nos.system('rm -rf x')\nEOF", Escalate},
		{"banned open()", "python3 - <<'EOF'\nimport json\nopen('/tmp/x','w').write('a')\nEOF", Escalate},
		{"unsafe body after cd", "cd /tmp/x && python3 - <<'EOF'\nimport os\nos.system('x')\nEOF", Escalate},
		{"expanding heredoc", "python3 - <<EOF\nimport json\nprint($(whoami))\nEOF", Escalate},
		{"stdin with no heredoc", "python3 -", Escalate},
		{"no imports", "python3 - <<'EOF'\nprint('x')\nEOF", Escalate},
		{"trailing rm still escalates", "python3 - <<'EOF'\nimport json\nEOF\nrm -rf /tmp/zz", Escalate},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := PermissionRequestPayload{ToolName: "Bash", ToolInput: map[string]interface{}{"command": tc.cmd}}
			got := c.Classify(payload, ClassificationContext{}).Decision
			if got != tc.want {
				t.Fatalf("Classify(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}
