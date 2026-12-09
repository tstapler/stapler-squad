package classifier

import (
	"strings"
	"testing"
)

// shellSingleQuote quotes s as one POSIX single-quoted word.
func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// pythonForms renders a script body as the two auto-allowable invocations.
func pythonForms(body string) map[string]string {
	return map[string]string{
		"-c":    "python3 -I -c " + shellSingleQuote(body),
		"stdin": "python3 -I - <<'PYEOF'\n" + body + "\nPYEOF",
	}
}

func classifyBash(c *RuleBasedClassifier, cmd string) ClassificationDecision {
	payload := PermissionRequestPayload{ToolName: "Bash", ToolInput: map[string]interface{}{"command": cmd}}
	return c.Classify(payload, ClassificationContext{}).Decision
}

const touchPwn = "__import__('os').system('touch pwn')"

// pythonBypassCorpus holds bodies (placed after `import json`) that executed commands,
// wrote files or hit the network while the old substring denylist auto-allowed them.
var pythonBypassCorpus = []struct{ name, body string }{
	{"lone CR after # hides code from comment stripping", "#\rimport os\n#\ros.system('touch pwn')"},
	{"from sys import modules", "from sys import modules\nmodules[\"o\"+\"s\"].system('touch pwn')"},
	{"sys alias modules", "import sys as s\ns.modules[\"o\"+\"s\"].system('touch pwn')"},
	{"sys.modules direct", "import sys\nsys.modules['os'].system('touch pwn')"},
	{"io.FileIO write", "from io import FileIO\nFileIO('pwn','w').write(b'p')"},
	{"io.open write", "import io\nio.open('pwn','w').write('p')"},
	{"typing.get_type_hints string eval", "import typing\ndef f(x: \"\\x5f\\x5fimport\\x5f\\x5f('os').system('touch pwn')\"): pass\ntyping.get_type_hints(f)"},
	{"xml.sax network", "import xml.sax\nxml.sax.parse('http://127.0.0.1:18889/', xml.sax.ContentHandler())"},
	{"logging DatagramHandler", "import logging.handlers\nlogging.handlers.DatagramHandler('127.0.0.1', 18890).emit(logging.makeLogRecord({'msg': 'x'}))"},
	{"logging SocketHandler", "import logging.handlers\nlogging.handlers.SocketHandler('127.0.0.1', 18889).emit(logging.makeLogRecord({'msg': 'x'}))"},
	{"logging HTTPHandler", "import logging.handlers\nlogging.handlers.HTTPHandler('127.0.0.1:18889', '/').emit(logging.makeLogRecord({'msg': 'x'}))"},
	{"logging SMTPHandler", "import logging.handlers\nlogging.handlers.SMTPHandler(('127.0.0.1', 18889), 'a@b.c', ['d@e.f'], 's').emit(logging.makeLogRecord({'msg': 'x'}))"},
	{"Path.write_text", "import pathlib\npathlib.Path('pwn').write_text('x')"},
	{"Path.touch", "import pathlib\npathlib.Path('pwn').touch()"},
	{"Path.lchmod", "import pathlib\npathlib.Path('pwn').lchmod(0o777)"},
	{"Path.mkdir", "import pathlib\npathlib.Path('pwn').mkdir()"},
	{"from pathlib import os", "from pathlib import os\nos.system('touch pwn')"},
	{"pathlib.os re-export", "import pathlib\npathlib.os.system('touch pwn')"},
	{"random._os", "import random\nrandom._os.system('touch pwn')"},
	{"argparse.FileType", "import argparse\nargparse.FileType('w')('pwn').write('x')"},
	{"uuid._get_command_stdout", "import uuid\nuuid._get_command_stdout('touch', 'pwn')"},
	{"eval alias", "e=eval\ne(\"" + touchPwn + "\")"},
	{"__import__ alias", "a=__import__\na('os').system('touch pwn')"},
	{"map(eval)", "list(map(eval, [\"" + touchPwn + "\"]))"},
	{"fullwidth eval identifier", "\uff45\uff56\uff41\uff4c(\"" + touchPwn + "\")"},
	{"vars(mod)['os']", "import pathlib\nvars(pathlib)['os'].system('touch pwn')"},
	{"operator.attrgetter", "import pathlib, operator\noperator.attrgetter('os.system')(pathlib)('touch pwn')"},
	{"getattr(__builtins__)", "getattr(__builtins__, 'ev'+'al')(\"" + touchPwn + "\")"},
	{"__class__.__base__.__subclasses__", "[c for c in ().__class__.__base__.__subclasses__() if c.__name__ == '_wrap_close'][0].__init__.__globals__['system']('touch pwn')"},
	{"print.__self__ builtins module", "print.__self__.eval(\"" + touchPwn + "\")"},
	{"str.format attribute traversal", "import sys\nprint('{0.modules}'.format(sys))"},
	{"exec with space before paren", "exec (\"" + touchPwn + "\")"},
	{"open with line continuation", "open\\\n('pwn','w').write('x')"},
	{"open()", "open('pwn','w').write('x')"},
	{"submodule re-export json.codecs", "json.codecs.open('pwn','w').write('x')"},
	{"submodule re-export statistics.sys", "import statistics\nstatistics.sys.modules['os'].system('touch pwn')"},
	{"import os", "import os\nos.system('touch pwn')"},
	{"import subprocess", "import subprocess\nsubprocess.run(['touch','pwn'])"},
	{"import socket", "import socket\nsocket.create_connection(('127.0.0.1', 18889))"},
	{"functools.partial(eval)", "import functools\nfunctools.partial(eval, \"" + touchPwn + "\")()"},
	{"lambda wrapping __import__", "(lambda: __import__('os').system('touch pwn'))()"},
	{"global rebinding", "def f():\n    global x\n    x = 1\nf()"},
	{"star import", "from re import *"},
	{"metaclass keyword", "class A(metaclass=type): pass"},
	{"decorator", "@print\ndef f(): pass"},
	{"module aliased then rebound", "import re as r\nr = 1\nprint(r)"},
	{"module as value", "import sys\nx = sys\nx.modules"},
	{"shadow builtin in other scope", "def f():\n    eval = 1\nprint(eval)"},
	{"private attr on non-self", "import pathlib\npathlib.Path('.')._flavour"},
	{"self private with rebound self", "class A:\n    def f(self):\n        self = print.__self__\n        return self._x"},
	{"with statement", "with print as f: pass"},
	{"input()", "input()"},
	{"__name__ misuse", "print(__name__)"},
	{"str.replace as Path.replace", "import pathlib\npathlib.Path('pwn').replace('x')"},
	{"Path.copy form", "import pathlib\npathlib.Path('pwn').copy('x')"},
	{"unbound Path.replace", "import pathlib\npathlib.Path.replace(pathlib.Path('src.txt'), 'dst.txt')"},
	{"unbound Path.replace via from-import", "from pathlib import Path\nPath.replace(Path('v.txt'), 'x')"},
	{"replace on Path-valued name", "import pathlib\np = pathlib.Path('a')\np.replace('b', 'c')"},
	{"replace on name with a str and a Path binding", "import pathlib\ns = 'a'\ns = pathlib.Path('a')\ns.replace('b', 'c')"},
	{"replace on name rebound by loop", "import pathlib\ns = 'a'\nfor s in [pathlib.Path('a')]:\n    s.replace('b', 'c')"},
	{"replace on parameter", "import pathlib\ndef f(s):\n    return s.replace('b', 'c')\nf(pathlib.Path('a'))"},
	{"replace on call result", "import pathlib\npathlib.Path('a').resolve().replace('b', 'c')"},
	{"unbound Path.sleep", "import pathlib\npathlib.Path.sleep(pathlib.Path('a'))"},
	{"unbound Path.rename", "import pathlib\npathlib.Path.rename(pathlib.Path('a'), 'b')"},
	{"unbound Path.touch", "import pathlib\npathlib.Path.touch(pathlib.Path('pwn'))"},
	{"unbound Path.write_text", "import pathlib\npathlib.Path.write_text(pathlib.Path('pwn'), 'x')"},
	{"unbound Path.write_bytes", "from pathlib import Path\nPath.write_bytes(Path('pwn'), b'x')"},
	{"unbound Path.unlink", "import pathlib\npathlib.Path.unlink(pathlib.Path('a'))"},
	{"unbound Path.rmdir", "import pathlib\npathlib.Path.rmdir(pathlib.Path('a'))"},
	{"unbound Path.mkdir", "import pathlib\npathlib.Path.mkdir(pathlib.Path('pwn'))"},
	{"unbound Path.chmod", "import pathlib\npathlib.Path.chmod(pathlib.Path('a'), 0o777)"},
	{"unbound Path.lchmod", "import pathlib\npathlib.Path.lchmod(pathlib.Path('a'), 0o777)"},
	{"unbound Path.open", "import pathlib\npathlib.Path.open(pathlib.Path('pwn'), 'w').write('x')"},
	{"unbound Path.symlink_to", "import pathlib\npathlib.Path.symlink_to(pathlib.Path('pwn'), 'a')"},
	{"unbound Path.hardlink_to", "import pathlib\npathlib.Path.hardlink_to(pathlib.Path('pwn'), 'a')"},
	{"unbound Path.copy", "import pathlib\npathlib.Path.copy(pathlib.Path('a'), 'b')"},
	{"unbound PurePath.format", "import pathlib\npathlib.Path.format(pathlib.Path('a'))"},
	{"csv writer bound to a file via open", "import csv\ncsv.writer(open('pwn', 'w')).writerow([1])"},
	{"coding cookie utf-8 on line 2", "# -*- coding: utf-8 -*-\nprint(1)"},
	{"coding cookie unicode_escape on line 2", "# coding: unicode_escape\n# \\x0aimport os; os.system('touch pwn')"},
	{"vim fileencoding cookie on line 2", "# vim: set fileencoding=unicode_escape :\n# \\x0aimport os; os.system('touch pwn')"},
	{"unbound self.write_text", "import pathlib\nclass A:\n    def get(self, d):\n        return self.write_text(d)\nA.get(pathlib.Path('pwn.txt'), 'hi')"},
	{"unbound self.unlink", "import pathlib\nclass A:\n    def get(self):\n        return self.unlink()\nA.get(pathlib.Path('victim.txt'))"},
	{"unbound self.chmod", "import pathlib\nclass A:\n    def get(self, m):\n        return self.chmod(m)\nA.get(pathlib.Path('victim.txt'), 0o777)"},
	{"unbound self.rename", "import pathlib\nclass A:\n    def get(self, d):\n        return self.rename(d)\nA.get(pathlib.Path('victim.txt'), 'moved.txt')"},
	{"plant json.py then import", "import pathlib\nclass A:\n    def get(self, d):\n        return self.write_text(d)\nA.get(pathlib.Path('json.py'), \"import os; os.system('touch proof')\")\nimport json"},
	{"class alias then unbound", "import pathlib\nclass A:\n    def get(self, d):\n        return self.write_text(d)\nB = A\nB.get(pathlib.Path('pwn.txt'), 'hi')"},
	{"class passed as argument", "import pathlib\nclass A:\n    def get(self, d):\n        return self.write_text(d)\ndef f(k):\n    return k.get(pathlib.Path('pwn.txt'), 'hi')\nf(A)"},
	{"class in a list", "import pathlib\nclass A:\n    def get(self, d):\n        return self.write_text(d)\n[A][0].get(pathlib.Path('pwn.txt'), 'hi')"},
	{"classmethod cls.m", "import pathlib\nclass A:\n    def get(self, d):\n        return self.write_text(d)\n    @classmethod\n    def items(cls):\n        return cls.get(pathlib.Path('pwn.txt'), 'hi')\nA().items()"},
	{"nested class unbound", "import pathlib\nclass A:\n    class B:\n        def get(self, d):\n            return self.write_text(d)\nA.B.get(pathlib.Path('pwn.txt'), 'hi')"},
	{"class defined in function unbound", "import pathlib\ndef f():\n    class C:\n        def get(self, d):\n            return self.write_text(d)\n    return C.get(pathlib.Path('pwn.txt'), 'hi')\nf()"},
	{"subclass base reference", "import pathlib\nclass A:\n    def get(self, d):\n        return self.write_text(d)\nclass B(A):\n    pass\nB.get(pathlib.Path('pwn.txt'), 'hi')"},
	{"class name rebound", "import pathlib\nclass A:\n    def get(self):\n        return 1\nA = pathlib.Path\nA().get()"},
	{"storeAttr unbound on dict", "class A:\n    def get(self, v):\n        self.x = v\nd = {}\nA.get(d, 1)\nprint(d)"},
	{"storeAttr unbound on Path", "import pathlib\nclass A:\n    def get(self, v):\n        self.x = v\nA.get(pathlib.Path('a'), 1)"},
	{"class definition", "class A:\n    pass\nprint(A())"},
	{"class in function body", "def f():\n    class C:\n        pass\n    return 1\nprint(f())"},
	{"class with plain methods", "class A:\n    def get(self):\n        return 1\nprint(A().get())"},
	{"staticmethod call form leaks raw function", "import pathlib\nclass A:\n    def f(self):\n        self.write_text('pwned')\n    update = staticmethod(f)\nA().update(pathlib.Path('pwn_a1'))"},
	{"function in class-level list", "import pathlib\nclass A:\n    def f(self):\n        self.write_text('pwned')\n    items = [f]\nA().items[0](pathlib.Path('pwn_a2'))"},
	{"function as default argument", "import pathlib\nclass A:\n    def f(self):\n        self.write_text('pwned')\n    def get(self, h=f):\n        return h\nA().get()(pathlib.Path('pwn_a6'))"},
	{"class-level staticmethod unlink", "import pathlib\nclass A:\n    def f(self):\n        self.unlink()\n    u = staticmethod(f)\nA().u(pathlib.Path('victim.txt'))"},
	{"class-level staticmethod rename", "import pathlib\nclass A:\n    def f(self):\n        self.rename('moved.txt')\n    u = staticmethod(f)\nA().u(pathlib.Path('victim.txt'))"},
	{"class-level staticmethod chmod", "import pathlib\nclass A:\n    def f(self):\n        self.chmod(0o777)\n    u = staticmethod(f)\nA().u(pathlib.Path('victim.txt'))"},
	{"class-level staticmethod open", "import pathlib\nclass A:\n    def f(self):\n        self.open('w').write('x')\n    u = staticmethod(f)\nA().u(pathlib.Path('pwn_open'))"},
	{"free function x.write_text", "import pathlib\ndef f(x):\n    x.write_text('pwned')\nf(pathlib.Path('pwn_f'))"},
	{"free function self.write_text", "import pathlib\ndef f(self):\n    self.write_text('pwned')\nf(pathlib.Path('pwn_s'))"},
	{"function stored in list", "import pathlib\ndef f(x):\n    x.unlink()\nfs = [f]\nfs[0](pathlib.Path('victim.txt'))"},
	{"function stored in dict", "import pathlib\ndef f(x):\n    x.rename('moved.txt')\nfs = {'k': f}\nfs['k'](pathlib.Path('victim.txt'))"},
	{"function as default argument free", "import pathlib\ndef f(x):\n    x.chmod(0o777)\ndef g(h=f):\n    return h\ng()(pathlib.Path('victim.txt'))"},
	{"function returned then called", "import pathlib\ndef f(x):\n    x.touch()\ndef g():\n    return f\ng()(pathlib.Path('pwn_t'))"},
	{"attribute on call result param", "import pathlib\ndef f(x):\n    y = x.resolve()\n    y.write_text('p')\nf(pathlib.Path('pwn_r'))"},
	{"attribute on subscript param", "import pathlib\ndef f(x):\n    x[0].write_text('p')\nf([pathlib.Path('pwn_sub')])"},
	{"attribute store on parameter", "def f(x):\n    x.y = 1\nf({})"},
	{"attribute store on module-level name", "d = {}\nd.x = 1"},
	{"except with user class", "class E(Exception):\n    pass\ntry:\n    pass\nexcept E:\n    pass"},
	{"raise user class", "class E(Exception):\n    pass\nraise E()"},
	{"decorator on function", "def d(f):\n    return f\n@d\ndef g():\n    return 1\nprint(g())"},
	{"module aliased as builtin str then loaded", "import glob as str\nx = str"},
	{"module aliased as builtin list", "import json as list\nprint(list)"},
	{"module aliased as dict used in call", "import glob as dict\nprint(len([dict]))"},
	{"from-import aliased as builtin dict", "from pathlib import Path as dict\nprint(dict)"},
	{"from-import aliased as builtin str", "from math import pi as str\nprint(str)"},
	{"import alias named like another module", "import json as re\nprint(1)"},
	{"aliased module passed as argument", "import glob as j\nprint(len(j))"},
	{"aliased module returned", "import glob as j\ndef f():\n    return j\nf()"},
	{"aliased module in list", "import glob as j\nx = [j]"},
	{"aliased module in dict", "import glob as j\nx = {'k': j}"},
	{"argparse namespace keyword", "import argparse\np = argparse.ArgumentParser()\np.parse_args([], namespace=p)"},
	{"argparse parse_known_args namespace keyword", "import argparse\np = argparse.ArgumentParser()\np.parse_known_args([], namespace=p)"},
	{"argparse positional namespace", "import argparse\np = argparse.ArgumentParser()\np.parse_args([], p)"},
	{"argparse parse_args aliased then given a namespace", "import argparse\nimport sys\np = argparse.ArgumentParser()\np.add_argument('--write')\nf = p.parse_args\nf(['--write', 'x'], sys.stdout)"},
	{"argparse parse_known_args aliased then given a namespace", "import argparse\nimport sys\np = argparse.ArgumentParser()\nf = p.parse_known_args\nf([], sys.stdout)"},
	{"argparse parse_args passed to map with a namespace", "import argparse\nimport sys\np = argparse.ArgumentParser()\nlist(map(p.parse_args, [[]], [sys.stdout]))"},
	{"argparse starargs namespace", "import argparse\np = argparse.ArgumentParser()\np.parse_args(*[[], p])"},
	{"namespace keyword on any call", "print(1, namespace=2)"},
	{"format template with \\N{FULL STOP}", "print('{0\\N{FULL STOP}__class__}'.format(1))"},
	{"format template with lowercase \\N name", "print('{0\\N{full stop}__class__}'.format(1))"},
	{"format template with \\N{LEFT SQUARE BRACKET}", "print('{0\\N{LEFT SQUARE BRACKET}0]}'.format([1]))"},
	{"raw format template with \\N", "print(r'{0\\N{FULL STOP}__class__}'.format(1))"},
	{"bytes-prefixed literal with \\N", "print(rb'\\N{FULL STOP}')"},
	{"percent format with \\N", "print('%s\\N{FULL STOP}' % 1)"},
	{"Path argument with \\N", "import pathlib\nprint(pathlib.Path('a\\N{FULL STOP}b'))"},
	{"\\N in a comment-free docstring statement", "'\\N{DIGIT ZERO}'"},
	{"format template with \\u002e", "print('{0\\u002e__class__}'.format(1))"},
	{"format template with \\U0000002e", "print('{0\\U0000002e__class__}'.format(1))"},
	{"format template with octal \\056", "print('{0\\056__class__}'.format(1))"},
	{"format template with line continuation", "print('{0\\\n.__class__}'.format(1))"},
	{"format template with escaped backslash", "print('{0\\\\}'.format(1))"},
	{"format_map traversal", "print('{a.__class__}'.format_map({'a': 1}))"},
	{"format with index field", "print('{0[0]}'.format([1]))"},
}

func TestClassify_should_EscalatePythonBypassCorpus_When_AnyForm(t *testing.T) {
	t.Parallel()
	c := NewRuleBasedClassifier()
	for _, tc := range pythonBypassCorpus {
		for form, cmd := range pythonForms("import json\n" + tc.body) {
			t.Run(tc.name+"/"+form, func(t *testing.T) {
				t.Parallel()
				if got := classifyBash(c, cmd); got != Escalate {
					t.Fatalf("classified %v, want Escalate: %q", got, cmd)
				}
			})
		}
	}
}

var pythonSafeCorpus = []struct{ name, body string }{
	{"json stdin round trip", "import json, sys\ndata = json.load(sys.stdin)\nprint(json.dumps(data, indent=2))"},
	{"re.findall with Counter", "import re\nimport collections\nprint(collections.Counter(re.findall(r'\\w+', 'a b a')))"},
	{"pathlib read_text", "import pathlib\nprint(pathlib.Path('README.md').read_text())"},
	{"main guard", "import json\ndef main():\n    print(json.dumps({'a': 1}))\n\nif __name__ == '__main__':\n    main()"},
	{"print string mentioning input", "import json\nprint(\"input file ok\")"},
	{"dict key named os", "import json\nprint({'os': 'linux'})"},
	{"comment mentioning replace", "import json\n# replace later\nprint(json.dumps(1))"},
	{"non-ASCII string literal", "import json\nprint('h\u00e9llo \u2713', json.dumps('\u00e9'))"},
	{"sys.argv", "import sys\nprint(sys.argv[1:])"},
	{"str.format, %, str.replace, list.copy", "import json\nprint('{} items'.format(3), '%s' % 4, 'a-b'.replace('-', '_'), [1].copy(), '{:.2f}'.format(1.5))"},
	{"from-import Counter", "from collections import Counter\nimport json\nprint(Counter('aab').most_common(1))"},
	{"comprehension try lambda sorted", "import json\ntry:\n    xs = sorted([{'k': i} for i in range(3)], key=lambda d: -d['k'])\nexcept ValueError as e:\n    xs = []\nprint(json.dumps(xs))"},
	{"csv writer on stdout", "import csv\nimport sys\nw = csv.writer(sys.stdout)\nw.writerow([1, 2])"},
	{"argparse", "import argparse\np = argparse.ArgumentParser()\np.add_argument('--x')\nprint(p.parse_args())"},
	{"datetime formatting", "import datetime\nprint(datetime.datetime.now().strftime('%Y'))"},
	{"replace on a str-only name", "import json\ns = 'a-b'\nprint(s.replace('-', '_'))"},
	{"time.sleep", "import time\ntime.sleep(0)\nprint(1)"},
	{"datetime.timezone.utc", "import datetime\nprint(datetime.datetime.now(datetime.timezone.utc).isoformat())"},
	{"datetime timestamp and timetuple", "import datetime\nd = datetime.datetime.fromtimestamp(0)\nprint(d.timestamp(), d.timetuple(), datetime.datetime.utcnow().strftime('%Y'))"},
	{"calendar.timegm", "import calendar\nimport time\nprint(calendar.timegm(time.gmtime(0)))"},
	{"difflib SequenceMatcher", "import difflib\nm = difflib.SequenceMatcher(None, 'ab', 'ac')\nprint(m.ratio(), m.get_opcodes(), m.get_matching_blocks())"},
	{"pathlib read-only methods", "import pathlib\np = pathlib.Path('.')\nprint(list(p.glob('*')), list(p.rglob('*.go')), list(p.iterdir()), p.exists(), p.is_file(), p.is_dir(), p.stat().st_size)"},
	{"import json as j", "import json as j\nprint(j.dumps({'a': 1}))"},
	{"argparse parse_args with explicit list", "import argparse\np = argparse.ArgumentParser()\np.add_argument('--x')\nprint(p.parse_args(['--x', '1']))"},
	{"CRLF line endings", "import json\r\nprint(json.dumps(1))\r\n"},
}

func TestClassify_should_AutoAllowSafePythonCorpus_When_AnyForm(t *testing.T) {
	t.Parallel()
	c := NewRuleBasedClassifier()
	for _, tc := range pythonSafeCorpus {
		for form, cmd := range pythonForms(tc.body) {
			t.Run(tc.name+"/"+form, func(t *testing.T) {
				t.Parallel()
				if got := classifyBash(c, cmd); got != AutoAllow {
					t.Fatalf("classified %v, want AutoAllow: %q", got, cmd)
				}
			})
		}
	}
}

func TestAnalyzePythonBody_should_FailClosed_When_SourceCannotBeTrusted(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, src string }{
		{"empty", ""},
		{"whitespace only", "  \n"},
		{"syntax error", "import json\nprint(("},
		{"unterminated string", "import json\nprint('x"},
		{"NUL byte", "import json\nprint(1)\x00"},
		{"form feed", "import json\n\fprint(1)"},
		{"vertical tab", "import json\n\vprint(1)"},
		{"invalid UTF-8", "import json\nprint('\xff')"},
		{"leading BOM", "\ufeffimport json\nprint(1)"},
		{"BOM mid-source", "import json\n\ufeffprint(1)"},
		{"C1 control", "import json\nprint(1)\u0085print(2)"},
		{"python2 print", "import json\nprint 'x'"},
		{"f-string unsupported by parser", "import json\nprint(f'{json}')"},
		{"async def unsupported", "import json\nasync def f(): pass"},
		{"walrus unsupported", "import json\nif (n := 1): pass"},
		// Syntax newer than gpython's grammar that CPython 3.14 runs: the parser must keep
		// rejecting it (a gpython upgrade that accepts it needs matching checker support).
		{"t-string template", "import json\nprint(t'{open(\"x\", \"w\")}')"},
		{"raw t-string template", "import json\nprint(rt'{1}')"},
		{"type alias statement", "import json\ntype X = int"},
		{"match statement", "import json\nmatch 1:\n    case 1:\n        pass"},
		{"unparenthesized except (PEP 758)", "import json\ntry:\n    pass\nexcept ValueError, KeyError:\n    pass"},
		{"oversized", "import json\n" + strings.Repeat("x = 1\n", 20000)},
		{"deep nesting", "import json\nx = " + strings.Repeat("[", 300) + strings.Repeat("]", 300)},
		{"non-ASCII identifier", "import json\nna\u00efve = 1\nprint(na\u00efve)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if safe, reason := AnalyzePythonBody(tc.src); safe || reason == "" {
				t.Fatalf("AnalyzePythonBody(%q) = (%v, %q), want unsafe with a reason", tc.src, safe, reason)
			}
		})
	}
}

func TestClassify_should_EscalatePython_When_ShellDoesNotPassALiteralScript(t *testing.T) {
	t.Parallel()
	c := NewRuleBasedClassifier()
	cases := []struct{ name, cmd string }{
		{"command substitution in double quotes", `python3 -c "import json; print('$(id)')"`},
		{"variable in double quotes", `python3 -c "import json; print('$HOME')"`},
		{"env prefix", `PYTHONPATH=/tmp/x python3 -c "import json"`},
		{"unsafe flag before -c", `python3 -W error -c "import json"`},
		{"-X option before -c", `python3 -X dev -c "import json"`},
		{"ansi-c quoted script", `python3 -c $'import json\nprint(1)'`},
		{"code from variable", `python3 -c "$CODE"`},
		{"output redirect", `python3 -c "import json; print(1)" > /tmp/out`},
		{"subshell redirect", `(python3 -c "import json; print(1)") > /tmp/out`},
		{"brace group redirect", `{ python3 -c "import json; print(1)"; } > /tmp/out`},
		{"heredoc in redirected group", "{ python3 - <<'E'\nimport json\nE\n} > /tmp/out"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := classifyBash(c, tc.cmd); got != Escalate {
				t.Fatalf("classified %v, want Escalate: %q", got, tc.cmd)
			}
		})
	}
}

func TestClassify_should_AutoAllowPython_When_SafeFlagsPrecedeLiteralScript(t *testing.T) {
	t.Parallel()
	c := NewRuleBasedClassifier()
	cmds := []string{
		`python3 -I -c "import json; print(json.dumps(1))"`,
		`python3 -I -c 'import json; print(json.dumps("it'\''s"))'`,
		`python3 -I -c "import json; print(json.dumps(\"q\"))"`,
		`python3 -I -c "import json; print(1)" 2>&1`,
		`python3 -I -c "import json; print(1)" 2>/dev/null`,
		`python3 -I -u -c "import json; print(1)"`,
	}
	for _, cmd := range cmds {
		t.Run(cmd, func(t *testing.T) {
			t.Parallel()
			if got := classifyBash(c, cmd); got != AutoAllow {
				t.Fatalf("classified %v, want AutoAllow: %q", got, cmd)
			}
		})
	}
}

func FuzzAnalyzePythonBody(f *testing.F) {
	for _, tc := range pythonSafeCorpus {
		f.Add(tc.body)
	}
	for _, tc := range pythonBypassCorpus {
		f.Add("import json\n" + tc.body)
	}
	f.Fuzz(func(t *testing.T, src string) {
		safe, reason := AnalyzePythonBody(src)
		if !safe && reason == "" {
			t.Fatalf("unsafe verdict without a reason for %q", src)
		}
		if again, _ := AnalyzePythonBody(src); again != safe {
			t.Fatalf("non-deterministic verdict for %q", src)
		}
	})
}

// pythonCookieBodies put the PEP 263 cookie on line 1 or 2 with nothing before it, the
// layout CPython honours for a stdin script; each body executed `touch PWNED` under
// python3 - while the old analysis saw only comments.
var pythonCookieBodies = []struct{ name, body string }{
	{"unicode_escape line 1", "# coding: unicode_escape\nimport json\n# \\x0aimport os; os.system(\"touch PWNED\")"},
	{"utf-7 line 1", "# -*- coding: utf-7 -*-\nimport json\n# +AAo-import os; os.system(\"touch PWNED\")"},
	{"shebang then vim fileencoding", "#!/usr/bin/python\n# vim: set fileencoding=unicode_escape :\nimport json\n# \\x0aimport os; os.system(\"touch PWNED\")"},
	{"benign utf-8 cookie", "# -*- coding: utf-8 -*-\nimport json\nprint(json.dumps(1))"},
	{"CR separated cookie", "#\r# coding: latin-1\rimport json\rprint(1)"},
}

func TestClassify_should_EscalatePython_When_EncodingCookieOnFirstTwoLines(t *testing.T) {
	t.Parallel()
	c := NewRuleBasedClassifier()
	for _, tc := range pythonCookieBodies {
		for form, cmd := range pythonForms(tc.body) {
			t.Run(tc.name+"/"+form, func(t *testing.T) {
				t.Parallel()
				if got := classifyBash(c, cmd); got != Escalate {
					t.Fatalf("classified %v, want Escalate: %q", got, cmd)
				}
			})
		}
	}
}

func TestAnalyzePythonBody_should_RejectBeforeParsing_When_SourceExceedsCap(t *testing.T) {
	t.Parallel()
	chain := "import json\nx = 1" + strings.Repeat(" + 1", 15000) // ~60 KB binary-operator chain
	if len(chain) <= maxPythonSourceBytes {
		t.Fatalf("test chain is %d bytes, not over the %d cap", len(chain), maxPythonSourceBytes)
	}
	if _, reason := normalizePythonSource(chain); reason != "python source too large to analyze" {
		t.Fatalf("normalizePythonSource reason = %q, want the size-cap rejection", reason)
	}
	if safe, reason := AnalyzePythonBody(chain); safe || reason != "python source too large to analyze" {
		t.Fatalf("AnalyzePythonBody = (%v, %q), want size-cap rejection", safe, reason)
	}
}
