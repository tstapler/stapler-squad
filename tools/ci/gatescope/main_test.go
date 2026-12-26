package main

import (
	"reflect"
	"testing"
)

func TestFamilies(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		files    []string
		go_, web bool
	}{
		{"go only", []string{"session/a.go", "go.mod"}, true, false},
		{"web only", []string{"web-app/src/a.tsx"}, false, true},
		{"go file under web-app", []string{"web-app/x.go"}, true, true},
		{"both", []string{"a.go", "web-app/b.ts"}, true, true},
		{"auth exemption is walked by the web gates", []string{"server/middleware/auth.go"}, true, true},
		{"auth exemption dependencies reach the web gates", []string{"log/a.go", "config/workspacepath/a.go"}, true, true},
		{"unknown runs everything", []string{"web-app/b.ts", "proto/x.proto"}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g, w := families(tc.files)
			if g != tc.go_ || w != tc.web {
				t.Fatalf("families(%v) = %v, %v; want %v, %v", tc.files, g, w, tc.go_, tc.web)
			}
		})
	}
}

func TestSelectPackages(t *testing.T) {
	t.Parallel()
	pkgs := []pkg{
		{ImportPath: "m"},
		{ImportPath: "m/leaf"},
		{ImportPath: "m/mid", Imports: []string{"m/leaf"}},
		{ImportPath: "m/top", Imports: []string{"m/mid"}},
		{ImportPath: "m/testuser", XTestImports: []string{"m/leaf"}},
		{ImportPath: "m/other", Imports: []string{"m/gone"}},
	}
	all := []string{everything}
	for _, tc := range []struct {
		name          string
		files         []string
		full, changed []string
	}{
		{"transitive importers, tests included", []string{"leaf/a.go"}, []string{"./leaf", "./mid", "./testuser", "./top"}, []string{"./leaf"}},
		{"leaf nobody imports", []string{"top/a.go"}, []string{"./top"}, []string{"./top"}},
		{"root package", []string{"main.go"}, []string{"."}, []string{"."}},
		{"deleted package still lints its importers", []string{"gone/a.go"}, []string{"./other"}, nil},
		{"embedded file in a package", []string{"mid/data.json"}, []string{"./mid", "./top"}, []string{"./mid"}},
		{"docs and web files select nothing", []string{"docs/a.md", "web-app/a.ts", "leaf/BUILD.bazel"}, nil, nil},
		{"module file is global for the full pass only", []string{"leaf/a.go", "go.mod"}, all, []string{"./leaf"}},
		{"lint config is global", []string{".golangci.yml"}, all, nil},
		{"a global Go file is still gated on its own lines", []string{"leaf/a.go", "proto/x.proto", "mid/x.go", ".github/x.go"}, all, []string{"./leaf", "./mid"}},
		{"ent schema is global", []string{"session/ent/schema/a.go"}, all, nil},
		{"ent codegen flags are global", []string{"tools/bzl/ent/ent_flags.txt"}, all, nil},
		{"unknown file is global", []string{"tools/x.unknownext"}, all, nil},
		{"build tooling text files select nothing", []string{"tools/bzl/scoping/budget.txt", "tools/bzl/x.bzl"}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			full, changed := selectPackages(tc.files, "m", pkgs)
			if !reflect.DeepEqual(full, tc.full) || !reflect.DeepEqual(changed, tc.changed) {
				t.Fatalf("selectPackages(%v) = %v, %v; want %v, %v", tc.files, full, changed, tc.full, tc.changed)
			}
		})
	}
}

func TestShards(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode          string
		seconds, want int
	}{
		{"targeted", 60, 1},
		{"targeted", 240, 1},
		{"targeted", 241, 2},
		{"targeted", 5000, 4},
		{"all", 60, 4},
		{"targeted", 0, 4},
	} {
		if got := shards(tc.mode, tc.seconds); len(got) != tc.want || got[0] != 1 {
			t.Errorf("shards(%q, %d) = %v, want %d shards", tc.mode, tc.seconds, got, tc.want)
		}
	}
}
