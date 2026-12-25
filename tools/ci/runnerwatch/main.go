// Command runnerwatch samples a CI runner's memory, load and disk into the step log, so a run that loses its runner
// leaves evidence, and kills the largest job process when memory is nearly gone, so the run fails instead.
// Linux only; run it in the background next to a heavy step.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type process struct {
	pid, ppid, uid, rssMB int
	cmdline               string
	spare                 bool // the runner agent or the Bazel server
}

// A kill that frees little would not help, and repeated kills destroy the output the run is meant to keep.
const (
	minVictimMB = 500
	maxKills    = 3
)

type guard struct{ minAvailMB, low, kills int }

// observe reports whether to act now: two low samples in a row, so a short spike kills nothing.
func (g *guard) observe(availMB int) bool {
	// availMB is 0 when meminfo is unreadable.
	if availMB <= 0 || availMB >= g.minAvailMB {
		g.low = 0
		return false
	}
	g.low++
	if g.low < 2 {
		return false
	}
	g.low = 0
	return true
}

type sample struct {
	availMB, swapFreeMB int
	load, psiMem, psiIO string
	diskFreeMB          int
	procs               []process // largest first
}

func main() {
	proc := flag.String("proc", "/proc", "procfs root")
	dir := flag.String("disk", ".", "directory whose filesystem is reported")
	interval := flag.Duration("interval", 5*time.Second, "sampling interval")
	every := flag.Int("print-every", 6, "print every Nth sample")
	minAvail := flag.Int("min-avail-mb", 1024, "kill the largest job process below this MemAvailable (0 disables)")
	flag.Parse()

	g := guard{minAvailMB: *minAvail}
	for i := 0; ; i++ {
		s := read(*proc, *dir)
		if i%max(*every, 1) == 0 {
			report(os.Stdout, s, 3)
		}
		if g.observe(s.availMB) {
			fmt.Println("::warning title=runnerwatch::memory nearly exhausted")
			report(os.Stdout, s, 20)
			if p, ok := victim(s.procs, os.Getpid(), os.Getuid()); ok && g.kills < maxKills {
				err := syscall.Kill(p.pid, syscall.SIGKILL)
				if err == nil {
					g.kills++
				}
				fmt.Printf("::error title=runnerwatch::killed pid %d (%d MB, error %v): %s\n", p.pid, p.rssMB, err, p.cmdline)
			}
		}
		time.Sleep(*interval)
	}
}

func report(w io.Writer, s sample, top int) {
	fmt.Fprintf(w, "runnerwatch %s avail=%dMB swapfree=%dMB disk=%dMB load=%s psi_mem=%s psi_io=%s procs=%d",
		time.Now().UTC().Format("15:04:05"), s.availMB, s.swapFreeMB, s.diskFreeMB, s.load, s.psiMem, s.psiIO, len(s.procs))
	for _, p := range s.procs[:min(top, len(s.procs))] {
		fmt.Fprintf(w, "\n  %6dMB pid=%d ppid=%d %s", p.rssMB, p.pid, p.ppid, p.cmdline)
	}
	fmt.Fprintln(w)
}

// victim picks the largest process that may be killed: not the runner agent, the Bazel server or this process's
// ancestors, since losing any of those loses the run's output, and nothing it has no right to kill.
func victim(procs []process, self, uid int) (process, bool) {
	parent := map[int]int{}
	for _, p := range procs {
		parent[p.pid] = p.ppid
	}
	keep := map[int]bool{}
	for pid := self; pid > 1 && !keep[pid]; pid = parent[pid] {
		keep[pid] = true
	}
	for _, p := range procs {
		if !keep[p.pid] && p.pid > 1 && p.uid == uid && !p.spare && p.rssMB >= minVictimMB {
			return p, true
		}
	}
	return process{}, false
}

func read(proc, dir string) sample {
	mem := fields(filepath.Join(proc, "meminfo"))
	s := sample{
		availMB:    atoi(mem["MemAvailable:"]) / 1024,
		swapFreeMB: atoi(mem["SwapFree:"]) / 1024,
		psiMem:     pressure(filepath.Join(proc, "pressure", "memory")),
		psiIO:      pressure(filepath.Join(proc, "pressure", "io")),
	}
	if b, err := os.ReadFile(filepath.Join(proc, "loadavg")); err == nil {
		s.load, _, _ = strings.Cut(string(b), " ")
	}
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) == nil {
		s.diskFreeMB = int(st.Bavail * uint64(st.Bsize) >> 20) //nolint:gosec // block size is positive
	}
	entries, _ := os.ReadDir(proc)
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		base := filepath.Join(proc, e.Name())
		status := fields(filepath.Join(base, "status"))
		raw, _ := os.ReadFile(filepath.Join(base, "cmdline")) // a process may exit mid-scan
		// One line per process: a newline in an argument could start a "::" workflow command in the log.
		cmd := strings.TrimSpace(strings.NewReplacer("\x00", " ", "\n", " ", "\r", " ").Replace(string(raw)))
		if cmd == "" {
			continue
		}
		s.procs = append(s.procs, process{pid: pid, ppid: atoi(status["PPid:"]), uid: atoi(status["Uid:"]), rssMB: atoi(status["VmRSS:"]) / 1024, cmdline: shorten(cmd),
			spare: strings.Contains(cmd, "Runner.") || strings.Contains(cmd, "A-server.jar") || strings.HasPrefix(cmd, "bazel(")})
	}
	slices.SortFunc(s.procs, func(a, b process) int { return b.rssMB - a.rssMB })
	return s
}

// shorten keeps the head (the binary) and the tail (the test or target name) of a long command line.
func shorten(s string) string {
	if len(s) <= 220 {
		return s
	}
	return s[:120] + " ... " + s[len(s)-95:]
}

// fields reads "Key: value ..." files into key (with colon) to first value.
func fields(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path) //nolint:gosec // procfs path
	if err != nil {
		return out
	}
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) > 1 {
			out[f[0]] = f[1]
		}
	}
	return out
}

// pressure returns the 10-second "some" stall percentage.
func pressure(path string) string {
	b, err := os.ReadFile(path) //nolint:gosec // procfs path
	if err != nil {
		return "n/a"
	}
	_, rest, _ := strings.Cut(string(b), "avg10=")
	v, _, _ := strings.Cut(rest, " ")
	return v
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
