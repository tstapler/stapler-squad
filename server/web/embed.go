package web

import (
	"embed"
	"io/fs"
)

// Only main imports this package, so a web-only change does not rebuild or retest server
// (tools/bzl/scoping/boundaries.txt: `server !server/web`).
//
//go:embed all:dist
var distFS embed.FS

// GetDistFS returns the embedded web UI filesystem.
// The files are copied into dist/ from web-app/out (the Bun build, see docs/how-to/build-web-app.md).
func GetDistFS() (fs.FS, error) {
	// Return the dist subdirectory from the embedded filesystem
	return fs.Sub(distFS, "dist")
}
