// Command protobreaking runs `buf breaking` against the commit the current change started from,
// not the live tip of main: a branch that is merely behind a proto addition would otherwise be
// reported as deleting it.
//
// The base is -before when set (the previous tip on a push), else the merge base of HEAD and
// origin/main. Its proto tree is exported with `git archive`, which lazy-fetches missing blobs in a
// blobless checkout; buf's own clone of such a checkout cannot.
package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

func main() {
	before := flag.String("before", "", "commit to compare against; empty or all zeros means the merge base with -main")
	mainRef := flag.String("main", "origin/main", "ref the change will merge into")
	flag.Parse()
	c := comparison{repo: ".", before: *before, mainRef: *mainRef}
	if err := check(c, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "protobreaking:", err)
		os.Exit(1)
	}
}

// comparison says which checkout to test and how to pick its base commit.
type comparison struct {
	repo    string
	before  string // previous tip on a push; empty or all zeros means use mainRef
	mainRef string
}

// check compares the checkout's proto directory with the one at the base commit.
func check(c comparison, stdout, stderr io.Writer) error {
	base, err := baseCommit(c)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "protobreaking-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := exportProto(c.repo, base, dir); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "buf breaking against %s\n", base)
	cmd := exec.Command("buf", "breaking", "proto", "--against", filepath.Join(dir, "proto"))
	cmd.Dir, cmd.Stdout, cmd.Stderr = c.repo, stdout, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("buf breaking against %s: %w", base, err)
	}
	return nil
}

func baseCommit(c comparison) (string, error) {
	if strings.Trim(c.before, "0") != "" {
		return git(c.repo, "rev-parse", "--verify", c.before+"^{commit}")
	}
	base, err := git(c.repo, "merge-base", "HEAD", c.mainRef)
	if err != nil {
		return "", err
	}
	head, err := git(c.repo, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if base != head {
		return base, nil
	}
	// HEAD is already on main. Uncommitted proto edits are compared with HEAD; otherwise the last
	// commit is the change under test.
	dirty, err := git(c.repo, "status", "--porcelain", "--untracked-files=no", "--", "proto")
	if err != nil {
		return "", err
	}
	if dirty != "" {
		return head, nil
	}
	return git(c.repo, "rev-parse", "--verify", "HEAD^1")
}

// exportProto writes buf.yaml and proto/ as of commit into dir.
func exportProto(repo, commit, dir string) error {
	archive, err := gitBytes(repo, "archive", "--format=tar", commit, "--", "buf.yaml", "proto")
	if err != nil {
		return err
	}
	for r := tar.NewReader(bytes.NewReader(archive)); ; {
		header, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		if !filepath.IsLocal(header.Name) {
			return fmt.Errorf("archive entry %q escapes the export directory", header.Name)
		}
		path := filepath.Join(dir, header.Name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return err
		}
		content, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			return err
		}
	}
}

// withoutRepoOverrides drops the variables (set by git hooks) that would override `git -C`.
func withoutRepoOverrides(env []string) []string {
	return slices.DeleteFunc(env, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains([]string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR"}, name)
	})
}

func git(repo string, args ...string) (string, error) {
	out, err := gitBytes(repo, args...)
	return strings.TrimSpace(string(out)), err
}

func gitBytes(repo string, args ...string) ([]byte, error) {
	var stderr bytes.Buffer
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	cmd.Stderr = &stderr
	cmd.Env = withoutRepoOverrides(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
