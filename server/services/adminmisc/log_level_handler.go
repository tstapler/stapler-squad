package adminmisc

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/access"
)

// maxPackageLevelBodyBytes bounds the request body for the log-level
// endpoints — the payload is a single small object, so 4KB is generous.
const maxPackageLevelBodyBytes = 4 << 10

// auditSensitivePackages lists packages whose Info/Warn output forms a
// security-relevant audit trail (login, passkey registration, session
// invalidation) that must not be silenced via the per-package debug API —
// only via the pre-existing, less-surgical global level toggle.
var auditSensitivePackages = []string{"server/auth"} //nolint:gochecknoglobals

// isAuditSensitive reports whether an override on pkg would apply to an audit
// package: overrides are inherited by subpackages, so ancestors count too.
func isAuditSensitive(pkg string) bool {
	pkg = log.NormalizePackagePath(pkg)
	for _, p := range auditSensitivePackages {
		if pkg == p || strings.HasPrefix(pkg, p+"/") || strings.HasPrefix(p, pkg+"/") {
			return true
		}
	}
	return false
}

// validLogLevelNames are the strings log.ParseLogLevel accepts. Listed here
// so HandleSetPackage can reject an unrecognized level with 400 instead of
// silently coercing it to INFO (log.ParseLogLevel's default).
var validLogLevelNames = map[string]bool{ //nolint:gochecknoglobals
	"DEBUG": true, "INFO": true, "WARNING": true, "WARN": true, "ERROR": true, "FATAL": true,
}

// decodeBounded reads the whole body before decoding, so the size limit covers all of it.
func decodeBounded(w http.ResponseWriter, r *http.Request, v any) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPackageLevelBodyBytes))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

// LogLevelHandler exposes a simple REST endpoint for adjusting the server log level
// at runtime without restart. Intended for the debug menu in the web UI.
type LogLevelHandler struct{}

func NewLogLevelHandler() *LogLevelHandler { return &LogLevelHandler{} }

// RegisterRoutes wires the handler into mux.
func (h *LogLevelHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/debug/log-level", h.HandleGet)
	mux.HandleFunc("POST /api/debug/log-level", requireLocalCaller(h.HandleSet))
	mux.HandleFunc("GET /api/debug/log-level/packages", h.HandleGetPackages)
	mux.HandleFunc("POST /api/debug/log-level/packages", requireLocalCaller(h.HandleSetPackage))
	mux.HandleFunc("DELETE /api/debug/log-level/packages", requireLocalCaller(h.HandleClearPackage))
}

// requireLocalCaller applies the shared local-caller rule used by the other host-affecting
// writes: a verified local address unless the listener already requires auth. Reads stay open.
func requireLocalCaller(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := access.EvaluateLocalWrite(r.Context(), r.RemoteAddr, access.LocalWriteLocalCaller); err != nil {
			http.Error(w, "log levels can only be changed from a verified local address", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

type logLevelResponse struct {
	Level string `json:"level"`
}

// HandleGet returns the current global runtime log level.
func (h *LogLevelHandler) HandleGet(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(logLevelResponse{Level: log.GetRuntimeLevel().String()})
}

// HandleSet sets the global runtime log level. Body: {"level":"DEBUG"|"INFO"|"WARNING"|"ERROR"}
func (h *LogLevelHandler) HandleSet(w http.ResponseWriter, r *http.Request) {
	var req logLevelResponse
	if err := decodeBounded(w, r, &req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	level := log.ParseLogLevel(req.Level)
	log.SetRuntimeLevel(level)
	log.Info("runtime log level changed via debug API", "level", level)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(logLevelResponse{Level: level.String()})
}

type packageLevelEntry struct {
	Package string `json:"package"`
	Level   string `json:"level"`
}

// HandleGetPackages returns every configured per-package level override —
// the Java/logback-style hierarchical overrides layered on top of the
// global level (see log/package_level.go). Package paths are module-relative,
// e.g. "session/tmux".
func (h *LogLevelHandler) HandleGetPackages(w http.ResponseWriter, _ *http.Request) {
	overrides := log.GetPackageLevels()
	entries := make([]packageLevelEntry, 0, len(overrides))
	for pkg, level := range overrides {
		entries = append(entries, packageLevelEntry{Package: pkg, Level: level.String()})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Package < entries[j].Package })
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(entries)
}

// HandleSetPackage sets (or replaces) one package's level override.
// Body: {"package":"session/tmux","level":"DEBUG"}
func (h *LogLevelHandler) HandleSetPackage(w http.ResponseWriter, r *http.Request) {
	var req packageLevelEntry
	if err := decodeBounded(w, r, &req); err != nil || req.Package == "" {
		http.Error(w, "invalid JSON body — want {\"package\":\"...\",\"level\":\"...\"}", http.StatusBadRequest)
		return
	}
	if !validLogLevelNames[strings.ToUpper(req.Level)] {
		http.Error(w, "invalid level — want one of DEBUG, INFO, WARNING, ERROR, FATAL", http.StatusBadRequest)
		return
	}
	level := log.ParseLogLevel(req.Level)
	if isAuditSensitive(req.Package) && level > log.WARNING {
		http.Error(w, "cannot raise "+req.Package+" above WARNING via the per-package API — it carries a security-relevant audit trail; use the global log level instead", http.StatusForbidden)
		return
	}
	log.SetPackageLevel(req.Package, level)
	log.Info("per-package log level changed via debug API", "package", req.Package, "level", level, "remote_addr", r.RemoteAddr)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(packageLevelEntry{Package: req.Package, Level: level.String()})
}

// HandleClearPackage removes one package's override, falling back to the
// global level (or a less-specific ancestor override). Body: {"package":"session/tmux"}
func (h *LogLevelHandler) HandleClearPackage(w http.ResponseWriter, r *http.Request) {
	var req packageLevelEntry
	if err := decodeBounded(w, r, &req); err != nil || req.Package == "" {
		http.Error(w, "invalid JSON body — want {\"package\":\"...\"}", http.StatusBadRequest)
		return
	}
	log.ClearPackageLevel(req.Package)
	log.Info("per-package log level override cleared via debug API", "package", req.Package, "remote_addr", r.RemoteAddr)
	w.WriteHeader(http.StatusNoContent)
}
