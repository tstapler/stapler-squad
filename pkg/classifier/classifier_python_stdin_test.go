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
		{"later < redirect displaces heredoc", "python3 - <<'EOF' < /tmp/evil.py\nimport json\nEOF", Escalate},
		{"here-string displaces heredoc", "python3 - <<'EOF' <<< 'import os'\nimport json\nEOF", Escalate},
		{"output redirect", "python3 - <<'EOF' > /etc/cron.d/x\nimport json\nprint('x')\nEOF", Escalate},
		{"env prefix PYTHONPATH", "PYTHONPATH=/tmp/evil python3 - <<'EOF'\nimport json\nEOF", Escalate},
		{"extra positional arg", "python3 - /etc/passwd <<'EOF'\nimport json\nEOF", Escalate},
		{"backtick arg", "python3 - `touch /tmp/pwn` <<'EOF'\nimport json\nEOF", Escalate},
		{"exec with space", "python3 - <<'EOF'\nimport json\nexec ('1')\nEOF", Escalate},
		{"open with line continuation", "python3 - <<'EOF'\nimport json\nopen\\\n('/tmp/x','w')\nEOF", Escalate},
		{"sys.modules os", "python3 - <<'EOF'\nimport json\nimport sys\nsys.modules['os'].system('id')\nEOF", Escalate},
		{"getattr builtins", "python3 - <<'EOF'\nimport json\ngetattr(__builtins__,'ex'+'ec')('1')\nEOF", Escalate},
		{"module re-exporting os", "python3 - <<'EOF'\nimport pathlib\npathlib.os.system('id')\nEOF", Escalate},
		{"safe flags allowed", "python3 -I -u - <<'EOF'\nimport json\nprint(1)\nEOF", AutoAllow},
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
