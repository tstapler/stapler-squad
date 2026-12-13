package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
)

const usage = "usage: testshards [-pr] [-filter] <shard>"

func main() { os.Exit(run(os.Args[1:], goList, os.Stdin, os.Stdout, os.Stderr)) }

func goList(roots []string) ([]string, error) {
	cmd := exec.Command("go", append([]string{"list"}, roots...)...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	return strings.Fields(string(out)), nil
}

func run(args []string, list func(roots []string) ([]string, error), in io.Reader, out, errw io.Writer) int {
	flags := flag.NewFlagSet("testshards", flag.ContinueOnError)
	flags.SetOutput(errw)
	pr := flags.Bool("pr", false, "use build.yml's PR plan (the whole module)")
	filter := flags.Bool("filter", false, "print the shard's share of the packages read from stdin")
	if flags.Parse(args) != nil || flags.NArg() != 1 {
		fmt.Fprintln(errw, usage)
		return 2
	}
	p, name := mainPlan, flags.Arg(0)
	if *pr {
		p = prPlan
	}
	if !slices.ContainsFunc(p.shards, func(s shard) bool { return s.name == name }) {
		fmt.Fprintf(errw, "testshards: unknown shard %q\n", name)
		return 2
	}
	var selected []string
	var err error
	if *filter {
		selected, err = filterShard(p.shards, name, in)
	} else {
		selected, err = listShard(p, name, list)
	}
	if err != nil {
		fmt.Fprintln(errw, "testshards:", err)
		return 1
	}
	for _, pkg := range selected {
		fmt.Fprintln(out, pkg)
	}
	return 0
}

func listShard(p plan, name string, list func(roots []string) ([]string, error)) ([]string, error) {
	pkgs, err := list(p.roots)
	if err != nil {
		return nil, err
	}
	byShard, err := partition(p.shards, pkgs)
	return byShard[name], err
}

// filterShard narrows an already selected package list, so the result may be empty.
func filterShard(shards []shard, name string, in io.Reader) ([]string, error) {
	raw, err := io.ReadAll(in)
	if err != nil {
		return nil, fmt.Errorf("read packages: %w", err)
	}
	var out []string
	for _, pkg := range strings.Fields(string(raw)) {
		if owner, _ := assign(shards, pkg); owner == name {
			out = append(out, pkg)
		}
	}
	return out, nil
}
