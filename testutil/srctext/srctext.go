// Package srctext prepares embedded Go source for the textual wiring guards.
package srctext

import (
	"go/format"
	"go/parser"
	"go/token"
	"strings"
)

// Uncommented returns src without comments, so a disabled line does not satisfy a guard.
// Source that does not parse yields "", which fails every "contains" guard.
func Uncommented(src string) string {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil {
		return ""
	}
	var out strings.Builder
	if err := format.Node(&out, fset, file); err != nil {
		return ""
	}
	return out.String()
}
