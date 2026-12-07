package classifier

import "testing"

func TestClassify_should_EscalatePythonDashC_When_TheBodyUsesATokenBypass(t *testing.T) {
	t.Parallel()
	c := NewRuleBasedClassifier()
	for _, body := range []string{"import json; e=eval; e('1')", "from pathlib import os; os.system('id')", "import random; random._os.system('id')"} {
		payload := PermissionRequestPayload{ToolName: "Bash", ToolInput: map[string]interface{}{"command": "python3 -c \"" + body + "\""}}
		if got := c.Classify(payload, ClassificationContext{}).Decision; got != Escalate {
			t.Fatalf("python3 -c %q = %v, want Escalate", body, got)
		}
	}
}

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
		{"from pathlib import os", "python3 - <<'EOF'\nimport json\nfrom pathlib import os\nos.system('id')\nEOF", Escalate},
		{"space after .os", "python3 - <<'EOF'\nimport json\nimport pathlib\npathlib.os .system('id')\nEOF", Escalate},
		{"random._os", "python3 - <<'EOF'\nimport random\nrandom._os.system('id')\nEOF", Escalate},
		{"argparse.FileType write", "python3 - <<'EOF'\nimport argparse\nargparse.FileType('w')('/tmp/x').write('x')\nEOF", Escalate},
		{"uuid private helper", "python3 - <<'EOF'\nimport uuid\nuuid._get_command_stdout('touch','/tmp/x')\nEOF", Escalate},
		{"eval alias", "python3 - <<'EOF'\nimport json\ne=eval\ne('1')\nEOF", Escalate},
		{"__import__ alias", "python3 - <<'EOF'\nimport json\nf=__import__\nf('os')\nEOF", Escalate},
		{"eval via map", "python3 - <<'EOF'\nimport json\nlist(map(eval,['1']))\nEOF", Escalate},
		{"write_text alias", "python3 - <<'EOF'\nimport pathlib\nw=pathlib.Path('/tmp/x').write_text\nw('a')\nEOF", Escalate},
		{"fullwidth eval", "python3 - <<'EOF'\nimport json\n\uff45\uff56\uff41\uff4c('1')\nEOF", Escalate},
		{"vars module", "python3 - <<'EOF'\nimport pathlib\nvars(pathlib)['os']\nEOF", Escalate},
		{"attrgetter", "python3 - <<'EOF'\nimport operator,pathlib\noperator.attrgetter('os.system')(pathlib)('id')\nEOF", Escalate},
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
