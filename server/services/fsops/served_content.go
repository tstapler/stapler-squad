package fsops

import (
	"mime"
	"net/http"
	"strings"
)

// htmlSandbox matches the Files viewer's preview iframe: scripts run, in an opaque origin.
const htmlSandbox = "sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads"

// SetUserContentHeaders marks a response carrying a file from disk, so that one a
// browser would render as a document does not share the app's origin.
func SetUserContentHeaders(h http.Header, contentType string) {
	h.Set("Content-Type", contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = strings.ToLower(strings.TrimSpace(contentType))
	}
	switch {
	case mediaType == "text/html":
		h.Set("Content-Security-Policy", htmlSandbox)
	case mediaType == "text/xml", mediaType == "application/xml", mediaType == "text/xsl",
		strings.HasSuffix(mediaType, "+xml"):
		h.Set("Content-Security-Policy", "sandbox")
	}
}
