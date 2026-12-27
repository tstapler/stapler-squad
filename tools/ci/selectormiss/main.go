package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run: `selectormiss -bep bep.json -selected push-selection.txt -range before..sha`. Always exits 0 on
// a readable input (the step is fail-soft); exit 2 is a usage or input error.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("selectormiss", flag.ContinueOnError)
	fs.SetOutput(stderr)
	bep := fs.String("bep", "", "BEP JSON file of the failed test run")
	selected := fs.String("selected", "", "affected-targets stdout for the push range")
	rng := fs.String("range", "", "push range, for the report only")
	summaryOut := fs.String("summary", "", "append the job-summary section to this file (GITHUB_STEP_SUMMARY)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *bep == "" || *selected == "" {
		fmt.Fprintln(stderr, "selectormiss: -bep and -selected are required")
		return 2
	}
	bf, err := os.Open(*bep)
	if err != nil {
		fmt.Fprintln(stderr, "selectormiss:", err)
		return 2
	}
	defer bf.Close()
	failed, err := FailedTests(bf)
	if err != nil {
		fmt.Fprintln(stderr, "selectormiss:", err)
		return 2
	}
	sf, err := os.Open(*selected)
	if err != nil {
		fmt.Fprintln(stderr, "selectormiss:", err)
		return 2
	}
	defer sf.Close()
	if len(failed) == 0 {
		fmt.Fprintln(stdout, "no failing test labels in the BEP; nothing to check")
		return 0
	}
	summary, annotations := Report(Compare(failed, ParseSelected(sf)), *rng)
	fmt.Fprint(stdout, annotations)
	fmt.Fprint(stdout, summary)
	if *summaryOut != "" {
		f, err := os.OpenFile(*summaryOut, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Fprintln(stderr, "selectormiss:", err)
			return 2
		}
		defer f.Close()
		fmt.Fprint(f, summary)
	}
	return 0
}
