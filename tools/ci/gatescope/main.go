// Command gatescope maps a diff to the CI gates that can change their result. Anything it does not
// recognize runs everything.
//
//	gatescope families -base <sha> -head <sha>   # go=, web=
//	gatescope packages -base <sha> -head <sha>   # lint_pkgs=, complexity_pkgs= (needs generated code)
//	gatescope tagged -base <sha> -head <sha> -tags <a,b>  # vet_pkgs= (or none), ssqstock= (needs generated code)
//	gatescope shards -mode <m> -seconds <n>      # shards=[1,..]
//
// An empty -base (a push) selects everything. Output is key=value lines for $GITHUB_OUTPUT.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const everything = "./..."

const (
	maxShards = 4
	// shardSeconds is the planned spec time (on 3 workers) one e2e runner is given.
	shardSeconds = 240
)

// shards is the e2e shard count for a selection; mode all, or no estimate, takes every shard.
func shards(mode string, estimatedSeconds int) []int {
	n := maxShards
	if mode != "all" && estimatedSeconds > 0 {
		n = min(maxShards, (estimatedSeconds+shardSeconds-1)/shardSeconds)
	}
	out := make([]int, n)
	for i := range out {
		out[i] = i + 1
	}
	return out
}

// families reports which gate families a diff touches.
func families(files []string) (goGates, webGates bool) {
	for _, f := range files {
		switch {
		// The web gates walk the built UI against the server's auth exemption and static handler,
		// which compile against log and config/workspacepath.
		case strings.HasSuffix(f, ".go") && (strings.HasPrefix(f, "web-app/") ||
			strings.HasPrefix(f, "server/middleware/") || strings.HasPrefix(f, "server/web/") ||
			strings.HasPrefix(f, "log/") || strings.HasPrefix(f, "config/workspacepath/")):
			return true, true
		case strings.HasPrefix(f, "web-app/"):
			webGates = true
		case goIgnores(f):
			webGates = true // some web Jest suites read docs, project_plans and tests/e2e
		case strings.HasSuffix(f, ".go") || f == "go.mod" || f == "go.sum":
			goGates = true
		default:
			return true, true
		}
	}
	return goGates, webGates
}

// goIgnores reports files no Go lint, vet or test gate reads.
func goIgnores(f string) bool {
	// CHANGELOG.md is go:embed'ed by the root package; testdata is read by tests.
	if strings.HasSuffix(f, ".go") || f == "CHANGELOG.md" || strings.Contains(f, "/testdata/") {
		return false
	}
	for _, p := range []string{"docs/", "project_plans/", "website/", "tests/e2e/"} {
		if strings.HasPrefix(f, p) {
			return true
		}
	}
	return path.Ext(f) == ".md"
}

// lintActions are the composite actions lint.yml uses, directly or through another one.
var lintActions = []string{
	"cache-main-writes", "prepare-stub", "runner-utilization", "save-go-cache", "setup-bun", "setup-go-cached",
}

// lintWorkflowInput reports files that define how the lint workflow runs.
func lintWorkflowInput(f string) bool {
	for _, a := range lintActions {
		if strings.HasPrefix(f, ".github/actions/"+a+"/") {
			return true
		}
	}
	return f == ".github/workflows/lint.yml"
}

// globalForLint reports files whose effect on lint findings is not limited to their own package.
func globalForLint(f string) bool {
	switch f {
	case "go.mod", "go.sum", ".golangci.yml", ".golangci.yaml", "Makefile", "buf.yaml", "buf.gen.yaml",
		"tools/bzl/ent/ent_flags.txt": // changes the generated ent code
		return true
	}
	return strings.HasPrefix(f, "proto/") || lintWorkflowInput(f) || strings.HasPrefix(f, "session/ent/schema/")
}

// noLintEffect reports files golangci-lint never reads.
func noLintEffect(f string) bool {
	for _, p := range []string{".github/", "docs/", "project_plans/", "web-app/", "website/", "tests/e2e/"} {
		if strings.HasPrefix(f, p) && !strings.HasSuffix(f, ".go") {
			return true
		}
	}
	switch path.Ext(f) {
	case ".md", ".txt", ".bzl", ".bazel", ".sh", ".py", ".ts", ".tsx":
		return true
	}
	return false
}

type pkg struct {
	ImportPath   string
	Dir          string
	Imports      []string
	TestImports  []string
	XTestImports []string

	GoFiles        []string
	CgoFiles       []string
	TestGoFiles    []string
	XTestGoFiles   []string
	InvalidGoFiles []string
}

func (p pkg) files() []string {
	var out []string
	for _, group := range [][]string{p.GoFiles, p.CgoFiles, p.TestGoFiles, p.XTestGoFiles, p.InvalidGoFiles} {
		out = append(out, group...)
	}
	sort.Strings(out)
	return out
}

// affected returns the packages a diff can change the analysis of (reach), those with changed files
// (changed), and whether an input whose reach is unknown or repo-wide changed (global). A _test.go file
// is invisible to importers, so it does not pull them into reach.
func affected(files []string, module string, pkgs []pkg) (reach, changed map[string]bool, global bool) {
	known := map[string]bool{}
	importers := map[string][]string{}
	for _, p := range pkgs {
		known[p.ImportPath] = true
		for _, group := range [][]string{p.Imports, p.TestImports, p.XTestImports} {
			for _, dep := range group {
				importers[dep] = append(importers[dep], p.ImportPath)
			}
		}
	}
	seeds, testSeeds := map[string]bool{}, map[string]bool{}
	for _, f := range files {
		global = global || globalForLint(f)
		dir := path.Join(module, path.Dir(f))
		switch {
		case strings.HasSuffix(f, "_test.go"):
			testSeeds[dir] = true
		case strings.HasSuffix(f, ".go"):
			// A deleted package has no entry of its own but still has importers.
			seeds[dir] = true
		case globalForLint(f), noLintEffect(f):
		case known[dir]:
			seeds[dir] = true // possibly embedded
		case strings.Contains(f, "/testdata/"):
		default:
			global = true
		}
	}
	reach = map[string]bool{}
	queue := make([]string, 0, len(seeds))
	for s := range seeds {
		queue = append(queue, s)
	}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if reach[p] {
			continue
		}
		reach[p] = true
		queue = append(queue, importers[p]...)
	}
	for s := range testSeeds {
		reach[s], seeds[s] = true, true
	}
	return reach, seeds, global
}

// selectPackages returns the lint package arguments: full is every changed package plus its transitive
// importers (a finding depends only on a package and its dependencies), changed is the packages with
// changed files (the new-code gate only reports changed lines, whatever else the diff touches). Either is
// empty when no Go package is affected.
func selectPackages(files []string, module string, pkgs []pkg) (full, changed []string) {
	known := map[string]bool{}
	for _, p := range pkgs {
		known[p.ImportPath] = true
	}
	reach, seeds, global := affected(files, module, pkgs)
	full = dirArgs(reach, known, module)
	if global {
		full = []string{everything}
	}
	return full, dirArgs(seeds, known, module)
}

// importedFiles are the files of a package that its importers see.
func (p pkg) importedFiles() []string {
	p.TestGoFiles, p.XTestGoFiles = nil, nil
	return p.files()
}

// decls is what a set of files declares: each name ("Recv.Method" for methods) with the part of its
// declaration that type-checking an importer can depend on, and the names that are types.
type decls struct {
	sigs  map[string]string
	types map[string]bool
	// bools holds constants declared alone as true or false, whose value may not matter.
	bools map[string]string
	// unresolved is set when a signature has a qualifier that names no known import.
	unresolved bool
}

func (d decls) visible(key string, other decls) bool {
	recv, _, isMethod := strings.Cut(key, ".")
	if !isMethod {
		return ast.IsExported(key)
	}
	// A type that only this side declares cannot be named by the files both builds share. Any other
	// method counts, exported or not: it can satisfy an interface importers use.
	return !d.types[recv] || other.types[recv]
}

func parseDecls(dir string, files []string) (decls, error) {
	d := decls{sigs: map[string]string{}, types: map[string]bool{}, bools: map[string]string{}}
	fset := token.NewFileSet()
	for _, name := range files {
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return d, err
		}
		if err := qualifyImports(file); err != nil {
			return d, err
		}
		for _, decl := range file.Decls {
			d.add(fset, decl)
		}
	}
	return d, nil
}

var (
	identifier   = regexp.MustCompile(`^[\pL_][\pL\pN_]*$`)
	majorVersion = regexp.MustCompile(`^v[0-9]+$`)
)

// qualifyImports rewrites "alias.Name" to the import path, so equal signatures name equal types. It
// fails for cgo, dot imports, and an import whose package name the path does not give away.
func qualifyImports(file *ast.File) error {
	imports := map[string]string{}
	for _, spec := range file.Imports {
		p := strings.Trim(spec.Path.Value, `"`)
		name := path.Base(p)
		if spec.Name != nil {
			name = spec.Name.Name
		} else if !identifier.MatchString(name) || majorVersion.MatchString(name) {
			return fmt.Errorf("cannot tell the package name of %s", p)
		}
		if p == "C" || name == "." {
			return fmt.Errorf("cannot compare a file importing %s as %s", p, name)
		}
		imports[name] = p
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && imports[x.Name] != "" {
				x.Name = strconv.Quote(imports[x.Name])
			}
		}
		return true
	})
	return nil
}

func render(fset *token.FileSet, node any) string {
	var b strings.Builder
	if err := printer.Fprint(&b, fset, node); err != nil {
		return fmt.Sprintf("unprintable %p", node) // never equal to the other side
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// fieldTypes renders a parameter list without its names, which callers cannot depend on.
func fieldTypes(fset *token.FileSet, list *ast.FieldList) string {
	if list == nil {
		return ""
	}
	var out []string
	for _, f := range list.List {
		for range max(1, len(f.Names)) {
			out = append(out, render(fset, f.Type))
		}
	}
	return strings.Join(out, ",")
}

// resolve notes a qualifier that qualifyImports did not rewrite.
func (d *decls) resolve(nodes ...ast.Node) {
	for _, node := range nodes {
		ast.Inspect(node, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if x, ok := sel.X.(*ast.Ident); ok && !strings.HasPrefix(x.Name, `"`) {
					d.unresolved = true
				}
			}
			return true
		})
	}
}

func (d *decls) add(fset *token.FileSet, decl ast.Decl) {
	switch decl := decl.(type) {
	case *ast.FuncDecl:
		d.resolve(decl.Type)
		if decl.Recv != nil {
			d.resolve(decl.Recv)
		}
		key, recv := decl.Name.Name, fieldTypes(fset, decl.Recv)
		if recv != "" {
			base, _, _ := strings.Cut(strings.TrimPrefix(recv, "*"), "[")
			key = base + "." + key
		}
		var typeParams []string
		if list := decl.Type.TypeParams; list != nil {
			// Names too: the parameter and result types refer to them.
			for _, f := range list.List {
				for _, name := range f.Names {
					typeParams = append(typeParams, name.Name+" "+render(fset, f.Type))
				}
			}
		}
		d.sigs[key] = fmt.Sprintf("func %s [%s](%s)(%s)", recv, strings.Join(typeParams, ","),
			fieldTypes(fset, decl.Type.Params), fieldTypes(fset, decl.Type.Results))
	case *ast.GenDecl:
		if decl.Tok == token.IMPORT {
			return
		}
		d.resolve(decl)
		for _, spec := range decl.Specs {
			switch spec := spec.(type) {
			case *ast.TypeSpec:
				// A method on an alias belongs to the aliased type, which the other build may share.
				d.types[spec.Name.Name] = !spec.Assign.IsValid()
				d.sigs[spec.Name.Name] = "type " + render(fset, spec)
			case *ast.ValueSpec:
				for i, name := range spec.Names {
					d.sigs[name.Name] = valueSig(fset, decl, spec, i)
					if decl.Tok == token.CONST && len(decl.Specs) == 1 && i < len(spec.Values) {
						if v := render(fset, spec.Values[i]); v == "true" || v == "false" {
							d.bools[name.Name] = v
						}
					}
				}
			}
		}
	}
}

func valueSig(fset *token.FileSet, decl *ast.GenDecl, spec *ast.ValueSpec, i int) string {
	// In a group, iota and omitted values make a constant depend on its neighbours.
	if decl.Tok == token.CONST && len(decl.Specs) > 1 {
		return fmt.Sprintf("%d of %s", i, render(fset, decl))
	}
	sig := decl.Tok.String() + " "
	if spec.Type != nil {
		sig += render(fset, spec.Type)
	}
	if i < len(spec.Values) {
		sig += " = " + render(fset, spec.Values[i])
	} else {
		sig += " = " + render(fset, spec) // no value, or one call assigning several names
	}
	return sig
}

// mentions counts the identifier in a package's non-test files; 2 stands for "cannot tell".
func mentions(p pkg, name string) int {
	count := 0
	for _, f := range p.importedFiles() {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(p.Dir, f), nil, parser.SkipObjectResolution)
		if err != nil {
			return 2
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == name {
				count++
			}
			return true
		})
	}
	return count
}

// apiNeutral reports whether an importer type-checks the same against either build of a package:
// every declaration the two builds swap in either matches by signature or cannot be seen. It assumes
// both builds of the package itself compile (golangci-lint and the tagged vet of it check that).
func apiNeutral(plain, tagged pkg) bool {
	if len(plain.InvalidGoFiles)+len(tagged.InvalidGoFiles) > 0 {
		return false
	}
	before, after := plain.importedFiles(), tagged.importedFiles()
	only := func(files, other []string) []string {
		return slices.DeleteFunc(slices.Clone(files), func(f string) bool { return slices.Contains(other, f) })
	}
	a, aerr := parseDecls(plain.Dir, only(before, after))
	b, berr := parseDecls(tagged.Dir, only(after, before))
	if err := errors.Join(aerr, berr); err != nil {
		fmt.Fprintln(os.Stderr, "gatescope: cannot compare the builds of", tagged.ImportPath+":", err)
		return false
	}
	if a.unresolved || b.unresolved {
		return false
	}
	// An unexported bool constant that nothing else mentions cannot change what type-checks.
	for name, value := range a.bools {
		if other, ok := b.bools[name]; ok && other != value && !ast.IsExported(name) &&
			mentions(plain, name) == 1 && mentions(tagged, name) == 1 {
			a.sigs[name], b.sigs[name] = "unused bool", "unused bool"
		}
	}
	matches := func(x, y decls) bool {
		for key, sig := range x.sigs {
			if other, both := y.sigs[key]; both && other != sig || !both && x.visible(key, y) {
				return false
			}
		}
		return true
	}
	return matches(a, b) && matches(b, a)
}

// selectVet returns the packages `go vet -tags` must cover, among those the diff can affect: the ones
// whose compiled files differ between the plain listing and the tagged one, and the ones that compile
// against a package whose API differs under them. golangci's govet already vets the rest.
func selectVet(files []string, module string, plain, tagged []pkg) []string {
	untagged := map[string]pkg{}
	for _, p := range plain {
		untagged[p.ImportPath] = p
	}
	reach, _, global := affected(files, module, tagged)

	importers := map[string][]string{}
	var queue []string
	differs, built := map[string]bool{}, map[string]bool{}
	for _, p := range tagged {
		for _, dep := range p.Imports {
			importers[dep] = append(importers[dep], p.ImportPath)
		}
		was := untagged[p.ImportPath]
		differs[p.ImportPath] = strings.Join(p.files(), " ") != strings.Join(was.files(), " ")
		built[p.ImportPath] = len(p.importedFiles()) > 0
		if built[p.ImportPath] && !slices.Equal(p.importedFiles(), was.importedFiles()) && !apiNeutral(was, p) {
			queue = append(queue, p.ImportPath)
		}
	}
	// A package the tags leave empty breaks whatever imports it, and the tagged listing may omit it.
	for _, p := range plain {
		if len(p.importedFiles()) > 0 && !built[p.ImportPath] {
			queue = append(queue, p.ImportPath)
		}
	}
	// seesTags holds the packages whose API the tags change, and everything importing one.
	seesTags := map[string]bool{}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if seesTags[p] {
			continue
		}
		seesTags[p] = true
		queue = append(queue, importers[p]...)
	}

	vet := map[string]bool{}
	for _, p := range tagged {
		uses := func(dep string) bool { return seesTags[dep] }
		selected := differs[p.ImportPath] || seesTags[p.ImportPath] ||
			slices.ContainsFunc(p.TestImports, uses) || slices.ContainsFunc(p.XTestImports, uses)
		if selected && len(p.files()) > 0 && (global || reach[p.ImportPath]) {
			vet[p.ImportPath] = true
		}
	}
	return dirArgs(vet, vet, module)
}

// stockTargets are the packages `make test-ssqstock` builds, vets and tests.
var stockTargets = []string{"session/git", "session/movegit"}

// stockAffected reports whether a diff can change `make test-ssqstock`. deps is the stockTargets'
// dependency listing; a listing that lacks a target cannot decide, so it runs.
func stockAffected(files []string, module string, deps []pkg) bool {
	dirs := map[string]bool{}
	for _, p := range deps {
		// `go list -test` names test variants "path [path.test]".
		name, _, _ := strings.Cut(p.ImportPath, " ")
		rel, ok := strings.CutPrefix(name, module+"/")
		if !ok || strings.HasSuffix(rel, ".test") {
			continue
		}
		// Generated code is gitignored, so its inputs never show up under its directory.
		if strings.HasPrefix(rel, "gen/") || rel == "session/ent" || strings.HasPrefix(rel, "session/ent/") {
			return true
		}
		dirs[rel] = true
	}
	targets := map[string]bool{}
	for _, t := range stockTargets {
		if !dirs[t] {
			return true
		}
		targets[t] = true
	}
	for _, f := range files {
		if f == "go.mod" || f == "go.sum" || f == "Makefile" || lintWorkflowInput(f) {
			return true
		}
		for _, t := range stockTargets {
			if strings.HasPrefix(f, t+"/testdata/") {
				return true
			}
		}
		// A dependency's own tests are not compiled here.
		if dir := path.Dir(f); dirs[dir] && (targets[dir] || !strings.HasSuffix(f, "_test.go")) {
			return true
		}
	}
	return false
}

func dirArgs(set, known map[string]bool, module string) []string {
	var out []string
	for p := range set {
		if !known[p] {
			continue
		}
		if p == module {
			out = append(out, ".")
			continue
		}
		out = append(out, "./"+strings.TrimPrefix(p, module+"/"))
	}
	sort.Strings(out)
	return out
}

func output(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return out, nil
}

// changedFiles returns nil for "unknown", which callers treat as everything.
func changedFiles(base, head string) []string {
	if base == "" {
		return nil
	}
	out, err := output("git", "diff", "--no-renames", "--name-only", base+"..."+head)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gatescope: cannot diff, selecting everything:", err)
		return nil
	}
	return strings.Fields(string(out))
}

func modulePath() (string, error) {
	mod, err := output("go", "list", "-m")
	return strings.TrimSpace(string(mod)), err
}

func listPackages(args ...string) (pkgs []pkg, err error) {
	fields := "-json=ImportPath,Dir,Imports,TestImports,XTestImports,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles,InvalidGoFiles"
	out, err := output("go", append([]string{"list", "-e", fields}, args...)...)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p pkg
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("decoding go list output: %w", err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

func lintArgs(files []string) (full, changed []string, err error) {
	module, err := modulePath()
	if err != nil {
		return nil, nil, err
	}
	pkgs, err := listPackages("./...")
	if err != nil {
		return nil, nil, err
	}
	full, changed = selectPackages(files, module, pkgs)
	return full, changed, nil
}

// taggedGates scopes the two gates that compile under build tags; on any error both run in full.
func taggedGates(files []string, tags string) (vet []string, stock bool) {
	vet, stock = []string{everything}, true
	if len(files) == 0 {
		return vet, stock
	}
	module, err := modulePath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gatescope: cannot read the module path, selecting everything:", err)
		return vet, stock
	}
	plain, perr := listPackages("./...")
	tagged, terr := listPackages("-tags="+tags, "./...")
	if err := errors.Join(perr, terr); err != nil || tags == "" {
		fmt.Fprintln(os.Stderr, "gatescope: cannot list tagged packages, vetting everything:", err)
	} else {
		vet = selectVet(files, module, plain, tagged)
	}
	args := []string{"-deps", "-test", "-tags=ssqstock"}
	for _, t := range stockTargets {
		args = append(args, "./"+t)
	}
	if deps, err := listPackages(args...); err != nil {
		fmt.Fprintln(os.Stderr, "gatescope: cannot list stock go-git dependencies, running them:", err)
	} else {
		stock = stockAffected(files, module, deps)
	}
	return vet, stock
}

func run(mode, base, head, tags string) error {
	files := changedFiles(base, head)
	switch mode {
	case "families":
		goGates, webGates := true, true
		if len(files) > 0 {
			goGates, webGates = families(files)
		}
		fmt.Printf("go=%t\nweb=%t\n", goGates, webGates)
	case "packages":
		full, changed := []string{everything}, []string{everything}
		if len(files) > 0 {
			if f, c, err := lintArgs(files); err != nil {
				fmt.Fprintln(os.Stderr, "gatescope: cannot list packages, selecting everything:", err)
			} else {
				full, changed = f, c
			}
		}
		fmt.Printf("lint_pkgs=%s\ncomplexity_pkgs=%s\n", strings.Join(full, " "), strings.Join(changed, " "))
	case "tagged":
		vet, stock := taggedGates(files, tags)
		pkgs := strings.Join(vet, " ")
		if pkgs == "" {
			pkgs = "none" // an empty output means "unknown" to the workflow, which then runs everything
		}
		fmt.Printf("vet_pkgs=%s\nssqstock=%t\n", pkgs, stock)
	default:
		return fmt.Errorf("unknown mode %q (want families, packages or tagged)", mode)
	}
	return nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: gatescope families|packages|tagged -base <sha> -head <sha>")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("gatescope", flag.ExitOnError)
	mode := fs.String("mode", "all", "e2e selection mode (shards)")
	seconds := fs.Int("seconds", 0, "planned e2e seconds (shards)")
	base := fs.String("base", "", "base commit; empty selects everything")
	head := fs.String("head", "HEAD", "head commit")
	tags := fs.String("tags", "", "comma-separated opt-in build tags (tagged)")
	_ = fs.Parse(os.Args[2:]) // ExitOnError
	if os.Args[1] == "shards" {
		out, err := json.Marshal(shards(*mode, *seconds))
		if err != nil {
			fmt.Fprintln(os.Stderr, "gatescope:", err)
			os.Exit(1)
		}
		fmt.Printf("shards=%s\n", out)
		return
	}
	if err := run(os.Args[1], *base, *head, *tags); err != nil {
		fmt.Fprintln(os.Stderr, "gatescope:", err)
		os.Exit(1)
	}
}
