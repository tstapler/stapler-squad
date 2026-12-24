package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run: `profilesummary -profile profile.gz [-bep bep.json] [-top 8]`, markdown on stdout. Exit 2 on an
// unreadable profile; the workflow step is fail-soft, so a bad profile never fails a build.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("profilesummary", flag.ContinueOnError)
	fs.SetOutput(stderr)
	profile := fs.String("profile", "profile.gz", "Bazel --profile output (gzip or plain JSON)")
	bep := fs.String("bep", "", "BEP JSON file for the cache hit ratio (optional)")
	top := fs.Int("top", 8, "rows in the critical-path and slowest-action tables")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	pf, err := os.Open(*profile)
	if err != nil {
		fmt.Fprintln(stderr, "profilesummary:", err)
		return 2
	}
	defer pf.Close()
	p, err := ParseProfile(pf)
	if err != nil {
		fmt.Fprintln(stderr, "profilesummary:", err)
		return 2
	}
	var cache *CacheStats
	if *bep != "" {
		if bf, err := os.Open(*bep); err == nil {
			defer bf.Close()
			if s, err := ParseCacheStats(bf); err == nil {
				cache = &s
			} else {
				fmt.Fprintln(stderr, "profilesummary: BEP:", err)
			}
		} else {
			fmt.Fprintln(stderr, "profilesummary:", err)
		}
	}
	fmt.Fprint(stdout, Render(p, cache, *top))
	return 0
}
