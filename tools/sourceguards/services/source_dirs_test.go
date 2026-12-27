package servicesguards

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// walkSourceDirs returns root and every Go-source directory beneath it, so a
// scanner covers a new leaf under server/services/<leaf>/ with no edit. It
// skips fixture, vendored and hidden directories at any depth; no generated-code
// convention exists under server/services, so "gen" is scanned.
func walkSourceDirs(t testing.TB, root string) []string {
	t.Helper()
	var dirs []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if path != root {
			switch name := d.Name(); {
			case name == "testdata", name == "vendor", name == "node_modules", strings.HasPrefix(name, "."):
				return filepath.SkipDir
			}
		}
		dirs = append(dirs, path)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(dirs)
	return dirs
}

// servicesSourceDirs is walkSourceDirs over this package and all its leaves.
func servicesSourceDirs(t testing.TB) []string { return walkSourceDirs(t, ".") }

// nonScannedServicesDirs lists directory names (at any depth) the scanners skip by design.
var nonScannedServicesDirs = map[string]string{
	"testdata": "fixtures, not Go source",
}

func TestServicesScannerDiscovery_WalksNewLeafDirs_WhenOneIsAdded(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, d := range []string{"newleaf", "newleaf/inner", "testdata/x", ".hidden", "vendor/v"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := walkSourceDirs(t, root)
	want := []string{root, filepath.Join(root, "newleaf"), filepath.Join(root, "newleaf", "inner")}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("walkSourceDirs = %v, want %v", got, want)
	}
}

// TestServicesScannerDiscovery_CoversEveryLeafDir fails when any directory
// holding .go files, at any depth under server/services, is neither scanned nor
// under a name documented in nonScannedServicesDirs.
func TestServicesScannerDiscovery_CoversEveryLeafDir(t *testing.T) {
	t.Parallel()
	scanned := map[string]bool{}
	for _, d := range servicesSourceDirs(t) {
		scanned[filepath.ToSlash(d)] = true
	}
	withGo := map[string]bool{}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") {
			withGo[filepath.ToSlash(filepath.Dir(path))] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir := range withGo {
		if scanned[dir] || excludedByName(dir) {
			continue
		}
		t.Errorf("dir %s holds .go files but is not scanned; fix walkSourceDirs or list its name in nonScannedServicesDirs", dir)
	}
	for _, leaf := range []string{"backlogsvc", "wsconn", "sessionretention", "webhooktrigger", "unfinishedwork"} {
		if !scanned[leaf] {
			t.Errorf("known leaf %s not scanned", leaf)
		}
	}
}

func excludedByName(dir string) bool {
	for _, seg := range strings.Split(dir, "/") {
		if _, ok := nonScannedServicesDirs[seg]; ok {
			return true
		}
	}
	return false
}

// TestNoBareEnvMutationInServicesTests fails when a test file in this package
// sets HOME or STAPLER_SQUAD_TEST_DIR directly, or calls
// envtest.NewIsolatedStateDir, instead of going through withFakeHome /
// withIsolatedStateDir. Without this guard the migration decays as new tests
// are added.
func TestNoBareEnvMutationInServicesTests(t *testing.T) {
	// The helper file itself, and the documented exceptions that need raw,
	// uncontended control of both variables (see their doc comments).
	// inttest is its own test binary, so its helper definitions are the
	// leaf's counterpart of the helper file above.
	exempt := map[string]bool{
		"home_env_test_helper_test.go":         true,
		"session_service_search_index_test.go": true,
		"inttest/env_helpers_test.go":          true,
	}
	guarded := map[string]bool{"HOME": true, "STAPLER_SQUAD_TEST_DIR": true}
	setters := map[string]bool{"Setenv": true, "Unsetenv": true}

	var files []string
	for _, dir := range servicesSourceDirs(t) {
		matches, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
		if err != nil {
			t.Fatalf("glob %s: %v", dir, err)
		}
		if dir == "." && len(matches) == 0 {
			t.Fatalf("no *_test.go files found in %s; guard would pass vacuously", dir)
		}
		files = append(files, matches...)
	}
	fset := token.NewFileSet()
	for _, file := range files {
		if exempt[filepath.ToSlash(file)] {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pos := fset.Position(call.Pos())
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "envtest" && sel.Sel.Name == "NewIsolatedStateDir" {
				t.Errorf("%s: use withIsolatedStateDir instead of envtest.NewIsolatedStateDir", pos)
			}
			if !setters[sel.Sel.Name] || len(call.Args) == 0 {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			if name, err := strconv.Unquote(lit.Value); err == nil && guarded[name] {
				t.Errorf("%s: bare %s(%q); use withFakeHome / withIsolatedStateDir", pos, sel.Sel.Name, name)
			}
			return true
		})
	}
}
