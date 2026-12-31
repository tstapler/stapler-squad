// Command fresh-clone implements P3's second half (Task 7.5a): `bazel build //...` must succeed in an empty
// clone of HEAD with no preconditions. The clone goes under a short directory so Unix-socket path limits in
// the build never matter. Arguments after `--` are passed to bazel build.
//
//	fresh-clone [--dry-run] [--keep] [--dir DIR] [-- bazel-build-flags...]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	flags := flag.NewFlagSet("fresh-clone", flag.ContinueOnError)
	dry := flags.Bool("dry-run", false, "print the commands without running them")
	keep := flags.Bool("keep", false, "keep the clone afterwards")
	dir := flags.String("dir", "", "clone directory (default: a new short dir under $TMPDIR, else the user cache dir)")
	repo := flags.String("repo", ".", "repository to clone")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	bazel := os.Getenv("BAZEL")
	if bazel == "" {
		bazel = "bazel"
	}
	// owned is the one path removed afterwards: the temp dir made here, or a --dir this run created.
	target, owned := *dir, ""
	if target == "" {
		root := tempRoot()
		if root != "" {
			_ = os.MkdirAll(root, 0o755) // a fresh HOME has no cache dir yet; MkdirTemp reports a real failure
		}
		base, err := os.MkdirTemp(root, "fc")
		if err != nil {
			fmt.Fprintln(os.Stderr, "fresh-clone:", err)
			return 2
		}
		target, owned = filepath.Join(base, "c"), base
	} else if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
		owned = target
	}
	target, err := filepath.Abs(target) // bazel runs inside the clone, so --output_base must be absolute
	if err != nil {
		fmt.Fprintln(os.Stderr, "fresh-clone:", err)
		return 2
	}
	// Its own output base, or every run leaves a full build behind in the user's Bazel root.
	outputBase := "--output_base=" + target + ".output-base"
	if _, err := os.Lstat(target + ".output-base"); !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(os.Stderr, "fresh-clone: %s.output-base already exists; remove it or pick another --dir\n", target)
		return 2
	}
	clone := []string{"git", "clone", "--quiet", "--no-hardlinks", *repo, target}
	build := append([]string{bazel, outputBase, "build", "//..."}, flags.Args()...)
	if *dry {
		if owned != "" && *dir == "" {
			_ = os.RemoveAll(owned)
		}
		fmt.Println("+", clone)
		fmt.Printf("+ (cd %s && %v)\n", target, build)
		return 0
	}
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // Notify would undo nohup
		signals = append(signals, syscall.SIGHUP)
	}
	ctx, stop := signal.NotifyContext(context.Background(), signals...)
	defer stop()
	if err := runIn(ctx, "", clone); err != nil {
		// git cleans up a failed clone; anything else at target belongs to someone else.
		if *dir == "" && !*keep {
			_ = os.RemoveAll(owned)
		}
		fmt.Fprintln(os.Stderr, "fresh-clone: FAIL:", clone, err)
		return 1
	}
	if !*keep {
		defer remove(bazel, outputBase, target, owned)
	}
	if err := runIn(ctx, target, build); err != nil {
		fmt.Fprintln(os.Stderr, "fresh-clone: FAIL:", build, err)
		return 1
	}
	fmt.Println("fresh-clone: OK")
	return 0
}

// runIn runs argv in its own process group and interrupts the whole group on cancel: bazelisk does not forward
// signals, so signalling only the child would leave the build running.
func runIn(ctx context.Context, dir string, argv []string) error {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:norawexec // dev-time check, waited on
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = time.Minute // then kill, if the interrupt is not honoured
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	err := cmd.Run()
	if ctx.Err() != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // stragglers
	}
	return err
}

// tempRoot avoids /tmp by default: it is often RAM-backed and a full build's output base is large.
func tempRoot() string {
	if d := os.Getenv("TMPDIR"); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil {
		return d
	}
	return ""
}

// remove stops the clone's Bazel server, then deletes its output base and whatever this run created.
func remove(bazel, outputBase, target, owned string) {
	ob := target + ".output-base"
	if _, err := os.Stat(ob); err == nil {
		cmd := exec.Command(bazel, outputBase, "shutdown") //nolint:norawexec // dev-time check, waited on
		cmd.Dir = target
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "fresh-clone: bazel shutdown:", err)
		}
		// Bazel leaves read-only directories behind, which stop RemoveAll part way.
		_ = filepath.WalkDir(ob, func(p string, d fs.DirEntry, _ error) error {
			if d != nil && d.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
		if err := os.RemoveAll(ob); err != nil {
			fmt.Fprintln(os.Stderr, "fresh-clone:", err)
		}
	}
	if owned != "" {
		_ = os.RemoveAll(owned)
	}
}
