package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadSortsProcessesByMemory(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "meminfo", "MemTotal: 16000000 kB\nMemAvailable: 2048000 kB\nSwapFree: 1024 kB\n")
	write(t, root, "loadavg", "15.20 11.00 8.00 3/900 123\n")
	write(t, root, "pressure/memory", "some avg10=12.50 avg60=1.00 avg300=0.10 total=5\n")
	write(t, root, "10/status", "Name:\tsmall\nPPid:\t1\nVmRSS:\t 10240 kB\n")
	write(t, root, "10/cmdline", "small\x00-x\n::error::y\x00")
	write(t, root, "20/status", "Name:\tbig\nPPid:\t10\nVmRSS:\t 204800 kB\n")
	write(t, root, "20/cmdline", "big\x00")
	write(t, root, "30/status", "Name:\tkthread\n")
	write(t, root, "30/cmdline", "")

	s := read(root, root)

	if s.availMB != 2000 || s.load != "15.20" || s.psiMem != "12.50" || s.psiIO != "n/a" || s.diskFreeMB <= 0 {
		t.Fatalf("sample %+v", s)
	}
	if len(s.procs) != 2 || s.procs[0] != (process{pid: 20, ppid: 10, rssMB: 200, cmdline: "big"}) || s.procs[1].cmdline != "small -x ::error::y" {
		t.Fatalf("procs %+v", s.procs)
	}
	var out strings.Builder
	report(&out, s, 1)
	if !strings.Contains(out.String(), "pid=20") || strings.Contains(out.String(), "small -x") {
		t.Fatalf("report %q", out.String())
	}
}

func TestVictimSparesTheRunnerTheBazelServerAndAncestors(t *testing.T) {
	t.Parallel()
	procs := []process{
		{pid: 2, ppid: 1, rssMB: 900, spare: true, cmdline: "Runner.Worker"},
		{pid: 3, ppid: 1, rssMB: 800, spare: true, cmdline: "bazel(_main)"},
		{pid: 4, ppid: 2, rssMB: 700, cmdline: "bash step.sh"},
		{pid: 5, ppid: 3, rssMB: 600, cmdline: "/x/session_test"},
		{pid: 6, ppid: 4, rssMB: 550, cmdline: "runnerwatch"},
		{pid: 7, ppid: 1, uid: 9, rssMB: 999, cmdline: "another user's daemon"},
	}
	got, ok := victim(procs, 6, 0)
	if !ok || got.pid != 5 {
		t.Fatalf("victim %+v %v", got, ok)
	}
	if _, ok := victim(procs[:3], 4, 0); ok {
		t.Fatal("picked a protected process")
	}
}

func TestReadSparesByTheFullCommandLine(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "10/status", "PPid:\t1\nVmRSS:\t 1024000 kB\n")
	write(t, root, "10/cmdline", "java\x00"+strings.Repeat("a", 200)+"A-server.jar"+strings.Repeat("b", 200))

	p := read(root, root).procs[0]

	if !p.spare || strings.Contains(p.cmdline, "A-server.jar") || len(p.cmdline) != 220 {
		t.Fatalf("proc %+v", p)
	}
}

func TestVictimNeedsAProcessWorthKilling(t *testing.T) {
	t.Parallel()
	if p, ok := victim([]process{{pid: 5, rssMB: minVictimMB - 1}}, 99, 0); ok {
		t.Fatalf("victim %+v", p)
	}
}

func TestGuardKillsAfterTwoLowSamplesAndOnlyAFewTimes(t *testing.T) {
	t.Parallel()
	g := guard{minAvailMB: 100}
	for _, avail := range []int{50, 200, 50, 0, 50} {
		if g.observe(avail) {
			t.Fatalf("killed at %d without two low samples in a row", avail)
		}
	}
	kills := 0
	for range 20 {
		if g.observe(50) {
			kills++
		}
	}
	if kills != maxKills {
		t.Fatalf("%d kills", kills)
	}
}
