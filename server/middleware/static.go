package middleware

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// workerScripts are revalidated on every fetch so a deployed service worker never
// runs an older script against newer push payloads.
var workerScripts = map[string]bool{"/push-sw.js": true, "/push-sw-logic.js": true}

// StaticFileServer creates an HTTP handler that serves static files from an embedded filesystem.
// It implements SPA (Single Page Application) routing by serving index.html for non-file routes.
func StaticFileServer(fileSystem fs.FS, indexFile string) http.Handler {
	// Create file server with the embedded filesystem
	fileServer := http.FileServer(http.FS(fileSystem))
	assets := &assetCompressor{}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Clean the path to prevent directory traversal
		cleanPath := path.Clean(r.URL.Path)

		// Remove leading slash for fs.Stat
		fsPath := strings.TrimPrefix(cleanPath, "/")
		if fsPath == "" {
			fsPath = "."
		}

		// Check if the file exists in the filesystem
		fileInfo, err := fs.Stat(fileSystem, fsPath)

		if err != nil {
			// A missing hashed asset must 404: answering with HTML makes a stale tab
			// parse index.html as JavaScript and hides the real failure.
			if strings.HasPrefix(cleanPath, "/_next/") {
				http.NotFound(w, r)
				return
			}
			// File doesn't exist - serve root index.html for SPA routing
			indexContent, err := fs.ReadFile(fileSystem, indexFile)
			if err != nil {
				http.Error(w, "Index file not found", http.StatusNotFound)
				return
			}

			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(indexContent)
			return
		}

		if fileInfo.IsDir() {
			// It's a directory - try to serve index.html from within that directory
			dirIndexPath := path.Join(fsPath, "index.html")
			dirIndexContent, err := fs.ReadFile(fileSystem, dirIndexPath)
			if err == nil {
				// Found index.html in the directory - serve it
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
				w.WriteHeader(http.StatusOK)
				// #nosec G705 -- dirIndexContent is read from the embedded build-time fs.FS via
				// a path derived from path.Clean(r.URL.Path); io/fs rejects ".." segments outright,
				// so this can only ever return bytes that were embedded at build time, never
				// attacker-supplied content. Not a taint sink.
				_, _ = w.Write(dirIndexContent)
				return
			}

			// No index.html in directory - serve root index.html for SPA routing
			rootIndexContent, err := fs.ReadFile(fileSystem, indexFile)
			if err != nil {
				http.Error(w, "Index file not found", http.StatusNotFound)
				return
			}

			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(rootIndexContent)
			return
		}

		// Set cache headers for static assets
		if strings.HasPrefix(cleanPath, "/_next/") {
			// Next.js assets are immutable and can be cached indefinitely
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			if assets.serve(w, r, fileSystem, fsPath) {
				return
			}
		} else if strings.HasSuffix(cleanPath, ".html") {
			// HTML files should not be cached (for SPA routing)
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		} else if workerScripts[cleanPath] {
			w.Header().Set("Cache-Control", "no-cache")
		}

		// Serve the file
		fileServer.ServeHTTP(w, r)
	})
}
