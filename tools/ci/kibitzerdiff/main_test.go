package main

import (
	"reflect"
	"testing"
)

func TestOnChangedLines_KeepsOnlyFindingsOnChangedLines(t *testing.T) {
	t.Parallel()
	ranges := changedRanges("@@ -1 +3 @@\n+x\n@@ -9,2 +10,3 @@ func f() {\n@@ -20,4 +25,0 @@\n")
	if want := []lineRange{{3, 3}, {10, 12}}; !reflect.DeepEqual(ranges, want) {
		t.Fatalf("ranges = %v, want %v", ranges, want)
	}
	got := onChangedLines("c", "a.go", "a.go:3: one\na.go:4: two\na.go:12: three: x\nnoise\n", ranges)
	want := []report{{"c", "a.go", "one", 3}, {"c", "a.go", "three: x", 12}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCheckersFor(t *testing.T) {
	t.Parallel()
	if checkersFor("a.md") != nil {
		t.Fatal("markdown has no checkers")
	}
	if len(checkersFor("a_test.go")) != len(checkersFor("a.go"))+1 {
		t.Fatal("tests get the table-driven checker")
	}
}

func TestGenerated(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]bool{"session/ent/client.go": true, "session/ent/schema/a.go": false, "gen/x.go": true, "a/b.go": false} {
		if generated(file) != want {
			t.Errorf("generated(%q) = %v, want %v", file, !want, want)
		}
	}
}
