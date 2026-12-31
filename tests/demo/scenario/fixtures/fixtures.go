// Package fixtures builds the on-disk pieces scenarios need at RPC-seeding
// time: a dedicated fictional git repo and canned-terminal programs.
package fixtures

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// File is one tracked file of the fixture repo.
type File struct {
	Path, Content string
}

// InitRepo creates a git repo at dir with one commit holding files. Author and
// time are fixed and carry no email so the history is deterministic and leaks
// nothing. It uses go-git, never the git CLI.
func InitRepo(dir string, files []File, when time.Time) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		return fmt.Errorf("init fixture repo: %w", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		return err
	}
	for _, f := range files {
		full := filepath.Join(dir, f.Path)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o600); err != nil {
			return err
		}
		if _, err := wt.Add(f.Path); err != nil {
			return fmt.Errorf("stage %s: %w", f.Path, err)
		}
	}
	sig := &object.Signature{Name: "demo-dev", When: when}
	if _, err := wt.Commit("Initial fixture commit", &git.CommitOptions{Author: sig, Committer: sig}); err != nil {
		return fmt.Errorf("commit fixture repo: %w", err)
	}
	return nil
}

// WriteTerminalProgram writes transcript and an executable script that prints
// it then sleeps, returning the script path. The spike (Q5) showed the session
// `program` must be a single path, so inline `sh -c` strings do not work.
func WriteTerminalProgram(dir, name string, transcript []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	txt := filepath.Join(dir, name+".txt")
	if err := os.WriteFile(txt, transcript, 0o600); err != nil {
		return "", err
	}
	script := filepath.Join(dir, name+".sh")
	// Redraw bottom-anchored on every resize: the status detector only reads the last 15 screen lines,
	// so a closing prompt left at the top would sit above a screenful of blank padding.
	body := fmt.Sprintf("#!/bin/sh\ndraw() { printf '\\033[2J\\033[%%d;1H' \"$(stty size | cut -d' ' -f1)\"; cat '%s'; }\ntrap draw WINCH\ndraw\nwhile :; do sleep 1; done\n", txt)
	// #nosec G306 -- the script must be executable to be used as a session program.
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		return "", err
	}
	return script, nil
}

// WriteGateProgram is a terminal program that prints idle, then prompt when it
// reads the line "prompt", and idle again on "reset". An approval hook sent
// before the prompt is what gives the review queue item its Approve button.
func WriteGateProgram(dir, name string, idle, prompt []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	idleTxt, promptTxt := filepath.Join(dir, name+".txt"), filepath.Join(dir, name+"-prompt.txt")
	for path, data := range map[string][]byte{idleTxt: idle, promptTxt: prompt} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return "", err
		}
	}
	script := filepath.Join(dir, name+".sh")
	body := fmt.Sprintf(`#!/bin/sh
shown='%s'
draw() { printf '\033[2J\033[%%d;1H' "$(stty size | cut -d' ' -f1)"; cat "$shown"; }
trap draw WINCH
draw
while :; do
	read -r word || { sleep 1; continue; }
	case $word in
	prompt) shown='%s' ;;
	reset) shown='%s' ;;
	esac
	draw
done
`, idleTxt, promptTxt, idleTxt)
	// #nosec G306 -- the script must be executable to be used as a session program.
	return script, os.WriteFile(script, []byte(body), 0o700)
}

// WriteFiles writes files below dir without committing them.
func WriteFiles(dir string, files []File) error {
	for _, f := range files {
		full := filepath.Join(dir, f.Path)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// nonInteractive makes a stand-in agent fail fast for one-shot and probe invocations.
const nonInteractive = `case " $* " in *" -p "*|*" --print "*|*" --help "*|*" --version "*) exit 1 ;; esac`

// WriteAgentProgram writes dir/name, an interactive stand-in agent that prints idle, then
// result once it reads a line (the prompt the server types). Echo is off so the typed prompt
// does not overwrite the canned screen.
func WriteAgentProgram(dir, name string, idle, result []byte) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	idleTxt, resultTxt := filepath.Join(dir, name+".idle.txt"), filepath.Join(dir, name+".result.txt")
	for path, data := range map[string][]byte{idleTxt: idle, resultTxt: result} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
	}
	body := fmt.Sprintf(`#!/bin/sh
%s
shown='%s'
draw() { printf '\033[2J\033[%%d;1H' "$(stty size | cut -d' ' -f1)"; cat "$shown"; }
trap draw WINCH
stty -echo 2>/dev/null
draw
while :; do
	read -r line || { sleep 1; continue; }
	[ -n "$line" ] || continue
	shown='%s'
	draw
done
`, nonInteractive, idleTxt, resultTxt)
	// #nosec G306 -- the script must be executable to be used as a session program.
	return os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700)
}

// WriteClaudeStandIn writes dir/claude, which runs the named agent in dir.
func WriteClaudeStandIn(dir, agent string) error {
	body := fmt.Sprintf("#!/bin/sh\n%s\nexec '%s'\n", nonInteractive, filepath.Join(dir, agent))
	// #nosec G306 -- the script must be executable to stand in for the CLI.
	return os.WriteFile(filepath.Join(dir, "claude"), []byte(body), 0o700)
}

// WriteFailingGH writes dir/gh, which always fails, so a recording never uses the GitHub CLI.
func WriteFailingGH(dir string) error {
	body := "#!/bin/sh\necho 'gh is disabled in demo recordings' >&2\nexit 1\n"
	// #nosec G306 -- the script must be executable to stand in for the CLI.
	return os.WriteFile(filepath.Join(dir, "gh"), []byte(body), 0o700)
}

// WriteBrowserProgram is WriteTerminalProgram for a session that also shows page
// in a headless browser. The server puts a wrapper for these binary names on the
// session's PATH, which is how its Browser tab finds the page.
func WriteBrowserProgram(dir, name string, transcript []byte, page string) (string, error) {
	script, err := WriteTerminalProgram(dir, name, transcript)
	if err != nil {
		return "", err
	}
	html := filepath.Join(dir, name+".html")
	if err := os.WriteFile(html, []byte(page), 0o600); err != nil {
		return "", err
	}
	base, err := os.ReadFile(script) // #nosec G304 -- the script written just above
	if err != nil {
		return "", err
	}
	browse := fmt.Sprintf(`#!/bin/sh
for b in google-chrome google-chrome-stable chromium chromium-browser; do
	command -v "$b" >/dev/null 2>&1 || continue
	# tmux replaces PATH with its client's, so the wrapper that adds the debug port is not found.
	"$b" --remote-debugging-port="$CDP_PORT" --headless=new --no-sandbox --no-first-run --disable-gpu --window-size=1000,600 --user-data-dir='%s' 'file://%s' >/dev/null 2>&1 &
	browser=$!
	trap 'kill "$browser" 2>/dev/null' EXIT
	trap 'exit 0' HUP INT TERM
	break
done
`, filepath.Join(dir, name+"-profile"), html)
	body := strings.Replace(string(base), "#!/bin/sh\n", browse, 1)
	// #nosec G306 -- the script must be executable to be used as a session program.
	return script, os.WriteFile(script, []byte(body), 0o700)
}

// FilesViewerRepo is the content of the files-viewer fixture repo.
func FilesViewerRepo() []File {
	return []File{
		{Path: "README.md", Content: "# Docs Site\n\nA fictional documentation site used in the tours.\n"},
		{Path: "docs/getting-started.md", Content: "# Getting started\n\nInstall the toolkit and run the dev server.\n"},
		{Path: "src/index.ts", Content: "export const greeting = \"hello from the demo repo\";\n"},
	}
}
