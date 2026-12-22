// Command selectionfanin ranks the dependency edges that make a PR's affected-test selection too wide.
//
// For every go_library it counts the test targets that select it (tools/ci/affected-targets seeds rdeps of
// the changed rule), then for the widest libraries it removes each incoming edge in turn and reports how many
// tests stop selecting the library. Run from the repo root:
//
//	go run ./tools/ci/selectionfanin -top 40 -edges 6
//
// It runs two `bazel query` commands through bazelisk, which dispatches to tools/bazel and so respects the host-wide
// slot queue (set BAZEL to override the binary), or reads -graph and -kinds files.
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const modulePath = "github.com/tstapler/stapler-squad/"

type graph struct {
	succ, pred map[string][]string
	kind       map[string]string
}

func main() {
	graphFile := flag.String("graph", "", "file with `bazel query --output=graph` text (default: run bazel)")
	kindsFile := flag.String("kinds", "", "file with `bazel query --output=label_kind` text (default: run bazel)")
	top := flag.Int("top", 40, "libraries to analyse for edge cuts")
	perLib := flag.Int("edges", 6, "edges listed per library")
	rank := flag.Int("rank", 40, "rows in the global edge ranking")
	root := flag.String("root", ".", "repository root (for importer file counts and churn)")
	since := flag.String("since", "180 days ago", "git log window for package churn")
	cand := flag.Int("candidates", 200, "widest libraries whose incoming edges enter the churn-weighted ranking")
	drop := flag.String("drop", "", "comma-separated `from>to` edges to remove first, to preview a cut")
	flag.Parse()
	g, err := load(*graphFile, *kindsFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "selectionfanin:", err)
		os.Exit(1)
	}
	for _, e := range strings.Split(*drop, ",") {
		if from, to, ok := strings.Cut(e, ">"); ok {
			g.dropEdge(from, to)
		}
	}
	report(os.Stdout, g, *top, *perLib, *rank, *root, *since)
	dataFanIn(os.Stdout, g)
	churnRanking(os.Stdout, g, *root, *since, *cand, *rank)
}

func bazelQuery(args ...string) ([]byte, error) {
	bin := os.Getenv("BAZEL")
	if bin == "" {
		bin = "bazelisk"
	}
	full := append([]string{"query", "--lockfile_mode=error", "--noimplicit_deps", "--notool_deps", `kind(".* rule", //...)`}, args...)
	cmd := exec.Command(bin, full...)
	cmd.Stderr = nil
	return cmd.Output()
}

func load(graphFile, kindsFile string) (*graph, error) {
	var gb, kb []byte
	var err error
	if graphFile != "" {
		gb, err = os.ReadFile(graphFile)
	} else {
		gb, err = bazelQuery("--output=graph", "--graph:factored=false")
	}
	if err != nil {
		return nil, err
	}
	if kindsFile != "" {
		kb, err = os.ReadFile(kindsFile)
	} else {
		kb, err = bazelQuery("--output=label_kind")
	}
	if err != nil {
		return nil, err
	}
	return parse(gb, kb), nil
}

// parse builds the rule graph with aliases collapsed into their actual rule.
func parse(graphText, kindsText []byte) *graph {
	kind := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(kindsText))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 3 {
			kind[f[2]] = f[0]
		}
	}
	type edge struct{ a, b string }
	var edges []edge
	sc = bufio.NewScanner(bytes.NewReader(graphText))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), `" -> "`)
		if len(parts) == 2 {
			edges = append(edges, edge{strings.Trim(parts[0], ` "`), strings.Trim(parts[1], ` "`)})
		}
	}
	canon := map[string]string{}
	for _, e := range edges {
		if kind[e.a] == "alias" {
			canon[e.a] = e.b
		}
	}
	resolve := func(n string) string {
		for i := 0; i < 8; i++ {
			c, ok := canon[n]
			if !ok {
				return n
			}
			n = c
		}
		return n
	}
	g := &graph{succ: map[string][]string{}, pred: map[string][]string{}, kind: map[string]string{}}
	for n, k := range kind {
		if k != "alias" {
			g.kind[n] = k
		}
	}
	seen := map[edge]bool{}
	for _, e := range edges {
		a, b := resolve(e.a), resolve(e.b)
		if a == b || kind[e.a] == "alias" {
			continue
		}
		if seen[edge{a, b}] {
			continue
		}
		seen[edge{a, b}] = true
		g.succ[a] = append(g.succ[a], b)
		g.pred[b] = append(g.pred[b], a)
	}
	return g
}

func (g *graph) isTest(n string) bool { return strings.HasSuffix(g.kind[n], "_test") }

// seeds are the rules a change to a library's own .go files selects: the library and the package's go_sources
// filegroup, which the source-scanning guard tests list as data.
func (g *graph) seeds(n string) []string {
	if fg := strings.SplitN(n, ":", 2)[0] + ":go_sources"; g.kind[fg] == "filegroup" && fg != n {
		return []string{n, fg}
	}
	return []string{n}
}

// testsReaching returns the test targets a change to n selects, ignoring the edges skip reports.
func (g *graph) testsReaching(n string, skipFrom, skipTo string) map[string]bool {
	return g.reach(g.seeds(n), func(from, to string) bool { return to == skipTo && from == skipFrom })
}

func (g *graph) reach(seeds []string, skip func(from, to string) bool) map[string]bool {
	out := map[string]bool{}
	seen := map[string]bool{}
	stack := append([]string(nil), seeds...)
	for _, s := range seeds {
		seen[s] = true
	}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if g.isTest(cur) {
			out[cur] = true
		}
		for _, p := range g.pred[cur] {
			if !seen[p] && !skip(p, cur) {
				seen[p] = true
				stack = append(stack, p)
			}
		}
	}
	return out
}

type cut struct {
	from, to string
	freed    int
	files    int
}

func pkgDir(label string) string {
	return strings.TrimPrefix(strings.SplitN(label, ":", 2)[0], "//")
}

// importerFiles counts non-test .go files in from's package that import to's package (the edit size of a cut).
func importerFiles(root, from, to string) int {
	fd, td := pkgDir(from), pkgDir(to)
	if td == "" {
		return 0
	}
	ents, err := os.ReadDir(filepath.Join(root, fd))
	if err != nil {
		return 0
	}
	needle := `"` + modulePath + td + `"`
	n := 0
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, fd, e.Name()))
		if err == nil && bytes.Contains(b, []byte(needle)) {
			n++
		}
	}
	return n
}

func report(w *os.File, g *graph, top, perLib, rank int, root, since string) {
	type lib struct {
		name  string
		tests int
	}
	var libs []lib
	nTests := 0
	for n, k := range g.kind {
		if strings.HasSuffix(k, "_test") {
			nTests++
		}
		if k == "go_library" || k == "filegroup" {
			libs = append(libs, lib{n, len(g.testsReaching(n, "", ""))})
		}
	}
	sort.Slice(libs, func(i, j int) bool {
		if libs[i].tests != libs[j].tests {
			return libs[i].tests > libs[j].tests
		}
		return libs[i].name < libs[j].name
	})
	fmt.Fprintf(w, "# Selection fan-in\n\n%d test targets, %d libraries and filegroups.\n\n", nTests, len(libs))
	under10 := 0
	for _, l := range libs {
		if l.tests < 10 {
			under10++
		}
	}
	pairs := 0
	for _, l := range libs {
		if g.kind[l.name] == "go_library" {
			pairs += l.tests
		}
	}
	fmt.Fprintf(w, "Total (go_library, test) selections: %d.\n\n", pairs)
	if ch := churn(root, since); ch != nil {
		var num, den int
		for _, l := range libs {
			if g.kind[l.name] == "go_library" {
				num += l.tests * ch[pkgDir(l.name)]
				den += ch[pkgDir(l.name)]
			}
		}
		if den > 0 {
			fmt.Fprintf(w, "Churn-weighted mean tests selected per library change (commits since %q): %.1f.\n\n", since, float64(num)/float64(den))
		}
	}
	fmt.Fprintf(w, "Libraries and filegroups selecting under 10 tests: %d of %d.\n\n## Widest libraries\n\n| rule | tests selected |\n|---|---|\n", under10, len(libs))
	for i := 0; i < top && i < len(libs); i++ {
		fmt.Fprintf(w, "| %s | %d |\n", libs[i].name, libs[i].tests)
	}
	var all []cut
	for i := 0; i < top && i < len(libs); i++ {
		l := libs[i]
		var cuts []cut
		for _, p := range g.pred[l.name] {
			if g.isTest(p) {
				continue
			}
			freed := l.tests - len(g.testsReaching(l.name, p, l.name))
			cuts = append(cuts, cut{p, l.name, freed, importerFiles(root, p, l.name)})
		}
		sort.Slice(cuts, func(a, b int) bool { return cuts[a].freed > cuts[b].freed })
		if len(cuts) > perLib {
			all = append(all, cuts[:perLib]...)
		} else {
			all = append(all, cuts...)
		}
	}
	sort.Slice(all, func(a, b int) bool {
		ra, rb := ratio(all[a]), ratio(all[b])
		if ra != rb {
			return ra > rb
		}
		return all[a].from < all[b].from
	})
	fmt.Fprintf(w, "\n## Edge cuts ranked by tests freed per importing file\n\n| importer -> imported | tests freed | importing files | freed/file |\n|---|---|---|---|\n")
	for i := 0; i < rank && i < len(all); i++ {
		c := all[i]
		fmt.Fprintf(w, "| %s -> %s | %d | %d | %.0f |\n", c.from, c.to, c.freed, c.files, ratio(c))
	}
}

func ratio(c cut) float64 {
	f := c.files
	if f < 1 {
		f = 1
	}
	return float64(c.freed) / float64(f)
}

// churn counts, per package dir, the commits since `since` that touched a non-test .go file there.
func churn(root, since string) map[string]int {
	out, err := exec.Command("git", "-C", root, "log", "--since="+since, "--name-only", "--pretty=format:%x00%H", "--", "*.go").Output()
	if err != nil {
		return nil
	}
	res := map[string]int{}
	for _, commit := range strings.Split(string(out), "\x00") {
		dirs := map[string]bool{}
		for _, f := range strings.Split(commit, "\n")[1:] {
			if strings.HasSuffix(f, ".go") && !strings.HasSuffix(f, "_test.go") {
				d := filepath.Dir(f)
				if d == "." {
					d = ""
				}
				dirs[d] = true
			}
		}
		for d := range dirs {
			res[d]++
		}
	}
	return res
}

func (g *graph) closure(n string) []string {
	seen := map[string]bool{n: true}
	stack := []string{n}
	var out []string
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		out = append(out, cur)
		for _, s := range g.succ[cur] {
			if !seen[s] {
				seen[s] = true
				stack = append(stack, s)
			}
		}
	}
	return out
}

// churnRanking scores a cut by the test selections it removes across the imported package and everything under
// it, each weighted by how often that package changes: the expected tests saved per commit-window.
func churnRanking(w *os.File, g *graph, root, since string, cand, rank int) {
	ch := churn(root, since)
	base := map[string]int{}
	var libs []string
	for n, k := range g.kind {
		if k == "go_library" {
			base[n] = len(g.testsReaching(n, "", ""))
			libs = append(libs, n)
		}
	}
	sort.Slice(libs, func(i, j int) bool { return base[libs[i]] > base[libs[j]] })
	type scored struct {
		cut
		weighted int
	}
	var res []scored
	for i := 0; i < cand && i < len(libs); i++ {
		l := libs[i]
		var nodes []string
		for _, n := range g.closure(l) {
			if g.kind[n] == "go_library" && ch[pkgDir(n)] > 0 {
				nodes = append(nodes, n)
			}
		}
		for _, p := range g.pred[l] {
			if g.isTest(p) {
				continue
			}
			tot, freed := 0, 0
			for _, n := range nodes {
				if _, ok := base[n]; !ok {
					base[n] = len(g.testsReaching(n, "", ""))
				}
				d := base[n] - len(g.testsReaching(n, p, l))
				tot += d * ch[pkgDir(n)]
				if n == l {
					freed = d
				}
			}
			if tot > 0 {
				res = append(res, scored{cut{p, l, freed, importerFiles(root, p, l)}, tot})
			}
		}
	}
	sort.Slice(res, func(a, b int) bool {
		ra, rb := float64(res[a].weighted)/float64(max(res[a].files, 1)), float64(res[b].weighted)/float64(max(res[b].files, 1))
		return ra > rb
	})
	fmt.Fprintf(w, "\n## Edge cuts weighted by churn (commits touching the package since %q)\n\n| importer -> imported | tests freed on imported | importing files | churn-weighted freed | per file |\n|---|---|---|---|---|\n", since)
	for i := 0; i < rank && i < len(res); i++ {
		c := res[i]
		fmt.Fprintf(w, "| %s -> %s | %d | %d | %d | %d |\n", c.from, c.to, c.freed, c.files, c.weighted, c.weighted/max(c.files, 1))
	}
}

// dataFanIn lists tests that list another package's filegroup as data, with how many libraries select the test
// only because of those edges.
func dataFanIn(w *os.File, g *graph) {
	var libs []string
	for n, k := range g.kind {
		if k == "go_library" {
			libs = append(libs, n)
		}
	}
	crossData := func(from, to string) bool {
		return g.isTest(from) && g.kind[to] == "filegroup" && pkgDir(from) != pkgDir(to)
	}
	type row struct {
		test          string
		with, without int
	}
	with, without := map[string]int{}, map[string]int{}
	for _, l := range libs {
		for t := range g.reach(g.seeds(l), func(string, string) bool { return false }) {
			with[t]++
		}
		for t := range g.reach(g.seeds(l), crossData) {
			without[t]++
		}
	}
	var rows []row
	for t, n := range with {
		if n-without[t] > 0 {
			rows = append(rows, row{t, n, without[t]})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].with-rows[i].without > rows[j].with-rows[j].without })
	fmt.Fprintf(w, "\n## Tests selected by libraries only through another package's filegroup data\n\n| test | libraries selecting it | without cross-package data |\n|---|---|---|\n")
	for _, r := range rows {
		fmt.Fprintf(w, "| %s | %d | %d |\n", r.test, r.with, r.without)
	}
}

func (g *graph) dropEdge(from, to string) {
	rm := func(m map[string][]string, k, v string) {
		var keep []string
		for _, x := range m[k] {
			if x != v {
				keep = append(keep, x)
			}
		}
		m[k] = keep
	}
	rm(g.succ, from, to)
	rm(g.pred, to, from)
}
