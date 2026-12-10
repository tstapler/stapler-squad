package classifier

import (
	"strings"
	"testing"
)

// The quote-stripped inner string a wrapper rebuilds judges only `import json` here; python
// itself would evaluate the whole -c body. Every wrapper form must escalate.
func TestClassify_should_EscalatePython_When_BehindARecursiveEvalWrapper(t *testing.T) {
	t.Parallel()
	c := NewRuleBasedClassifier()
	const py = `python3 -I -c '"import json" if 0 else type'`
	heredoc := "python3 -I - <<'E'\nimport json\nprint(1)\nE"
	wrapped := []string{
		"timeout 5 " + py, "env " + py, "nice " + py, "xargs " + py, "sudo " + py,
		"command " + py, "nohup " + py, "rtk " + py,
		"env timeout 5 " + py, "timeout 5 env " + py, "sudo env nice " + py,
		"timeout 5 " + heredoc, "env " + heredoc, "xargs " + heredoc,
		"timeout 5 python3 -I -c 'import json'", "env python3 -I -c import\\ json",
		"echo hi && timeout 5 " + py, "timeout 5 " + py + " && echo hi",
	}
	for _, cmd := range wrapped {
		t.Run(cmd, func(t *testing.T) {
			t.Parallel()
			if got := classifyBash(c, cmd); got != Escalate {
				t.Fatalf("classified %v, want Escalate: %q", got, cmd)
			}
		})
	}
}

// Each compound layer must hold on its own: the rule-level origSub check (guard bypassed
// by calling classifyInternal) and the guard (rule layer bypassed by a fabricated AutoAllow).
func TestPythonCompound_should_EscalateOnEachLayerAlone_When_RawReparseDiffers(t *testing.T) {
	t.Parallel()
	c := NewRuleBasedClassifier()
	bashPayload := func(cmd string) PermissionRequestPayload {
		return PermissionRequestPayload{ToolName: "Bash", ToolInput: map[string]interface{}{"command": cmd}}
	}
	payload := bashPayload(`echo hi && python3 -I -c 'import\ json'`)
	if got := c.classifyInternal(payload, ClassificationContext{}, 0).Decision; got != Escalate {
		t.Errorf("rule layer alone classified %v, want Escalate", got)
	}
	if got := guardPythonRun(payload, ClassificationResult{Decision: AutoAllow}).Decision; got != Escalate {
		t.Errorf("guard alone classified %v, want Escalate", got)
	}
	wrapped := bashPayload("timeout 5 python3 -I -c 'import json'")
	if got := guardPythonRun(wrapped, ClassificationResult{Decision: AutoAllow}).Decision; got != Escalate {
		t.Errorf("guard wrapper clause classified %v, want Escalate", got)
	}
}

func TestAnalyzePythonBody_should_RejectForTheSpecificCheck_When_BypassShapeIsPresent(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, src, reason string }{
		{"import alias rebound", "import json\njson = 1", "rebound"},
		{"aliased import rebound", "import json as j\nj = 2", "rebound"},
		{"parameter is another binding of a str-only name", "import json\nx = 'a'\ndef f(x):\n    return x.replace(1, 2)", ".replace is only allowed"},
		{"dunder binding", "import json\n__x = 1", "dunder"},
		{"rebinding a builtin", "import json\nopen = 1", "rebinding builtin"},
		{"attribute store", "import json\nx = []\nx.y = 1", "attribute assignment"},
		{"control character", "import json\nprint(1)\x01", "control character"},
		{"lone CR is a newline so the import is seen", "import json\n#\rimport os", `"os"`},
		{"CRLF is a newline so the import is seen", "import json\r\nimport os\r\n", `"os"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			safe, reason := AnalyzePythonBody(tc.src)
			if safe || !strings.Contains(reason, tc.reason) {
				t.Fatalf("AnalyzePythonBody(%q) = (%v, %q), want unsafe with reason containing %q", tc.src, safe, reason, tc.reason)
			}
		})
	}
}

func TestClassify_should_EscalatePython_When_ThereIsNoImport(t *testing.T) {
	t.Parallel()
	c := NewRuleBasedClassifier()
	for _, cmd := range []string{"python3 -I -c 'print(1)'", "python3 -I - <<'E'\nprint(1)\nE"} {
		if got := classifyBash(c, cmd); got != Escalate {
			t.Errorf("classified %v, want Escalate: %q", got, cmd)
		}
	}
}
