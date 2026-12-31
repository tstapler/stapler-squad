package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	testGraph = `digraph mygraph {
  "//a:go_default_library" -> "//a:a"
  "//t:t_test" -> "//a:go_default_library"
  "//t:t_test" -> "//b:b"
  "//b:b" -> "//a:a"
  "//u:u_test" -> "//b:b"
  "//c:c_test" -> "//a:go_sources"
}
`
	testKinds = `alias rule //a:go_default_library
go_library rule //a:a
go_library rule //b:b
filegroup rule //a:go_sources
go_test rule //t:t_test
go_test rule //u:u_test
go_test rule //c:c_test
`
)

func TestTestsReaching_should_CountAliasesAndSourceFilegroups_When_ChangeSeedsALibrary(t *testing.T) {
	t.Parallel()
	g := parse([]byte(testGraph), []byte(testKinds))

	got := g.testsReaching("//a:a", "", "")
	require.Equal(t, map[string]bool{"//t:t_test": true, "//u:u_test": true, "//c:c_test": true}, got)
}

func TestTestsReaching_should_DropOnlyTheTestsWithNoOtherPath_When_AnEdgeIsRemoved(t *testing.T) {
	t.Parallel()
	g := parse([]byte(testGraph), []byte(testKinds))

	got := g.testsReaching("//a:a", "//b:b", "//a:a")
	require.Equal(t, map[string]bool{"//t:t_test": true, "//c:c_test": true}, got)
}
