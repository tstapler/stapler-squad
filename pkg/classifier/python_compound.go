package classifier

import "slices"

// readOnlyPrograms are commands that cannot plant or fetch a file (or code) that a later
// python in the same compound could import: python puts the working directory first on
// sys.path (unless -I), so a sibling `tee json.py` or `git clone` turns `import json`
// into attacker code.
var readOnlyPrograms = words(`cd ls cat grep rg egrep fgrep echo printf pwd head tail wc uniq cut tr
	jq test [ true false date basename dirname realpath stat file diff which sleep sort find git`)

// readOnlyGitSubcommands are the git subcommands that only read the repository.
var readOnlyGitSubcommands = words("status log diff show rev-parse ls-files describe blame shortlog")

// canPlantFiles reports whether sub may create or fetch files or code.
func canPlantFiles(sub ParsedCommand) bool {
	if len(sub.FileRedirects) > 0 || !readOnlyPrograms[sub.Program] {
		return true
	}
	hasArg := func(prefixes ...string) bool {
		for _, a := range sub.Args {
			for _, p := range prefixes {
				if len(a) >= len(p) && a[:len(p)] == p {
					return true
				}
			}
		}
		return false
	}
	switch sub.Program {
	case "git":
		if hasArg("--output", "--ext-diff", "--textconv") {
			return true
		}
		for _, a := range sub.Args {
			if a != "" && a[0] != '-' {
				return !readOnlyGitSubcommands[a]
			}
		}
		return true
	case "find":
		return hasArg("-exec", "-ok", "-delete", "-fprint", "-fls")
	case "sort":
		return hasArg("-o", "--output")
	}
	return false
}

// runsPythonScript reports whether sub is a python interpreter running -c code or stdin.
func runsPythonScript(sub ParsedCommand) bool {
	switch detectPythonMode(sub.Program, sub.Args) {
	case "inline", "inline-multiline", "stdin":
		return true
	}
	return false
}

// compoundPlantsBeforePython reports whether a compound runs a python script alongside a
// command that can plant files or code, which the interpreter may then import.
func compoundPlantsBeforePython(cmds []ParsedCommand) bool {
	hasPython := slices.ContainsFunc(cmds, runsPythonScript)
	if !hasPython {
		return false
	}
	for _, sub := range cmds {
		if sub.Program == "" || runsPythonScript(sub) {
			continue
		}
		if canPlantFiles(sub) {
			return true
		}
	}
	return false
}
