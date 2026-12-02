package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xeipuuv/gojsonschema"

	"github.com/tstapler/stapler-squad/pkg/credfiles"
)

// Common errors for Claude config operations
var (
	ErrConfigNotFound = fmt.Errorf("config file not found")
	ErrInvalidConfig  = fmt.Errorf("invalid config file")
	ErrInvalidJSON    = fmt.Errorf("invalid JSON")
)

// settingsJSONSchema defines the expected structure for settings.json
// This is a basic schema that can be extended as needed
const settingsJSONSchema = `{
	"$schema": "http://json-schema.org/draft-07/schema#",
	"type": "object",
	"properties": {
		"model": {"type": "string"},
		"api_key": {"type": "string"},
		"organization": {"type": "string"},
		"custom_instructions": {"type": "string"},
		"tools": {
			"type": "array",
			"items": {"type": "string"}
		}
	}
}`

// ConfigFile represents a single Claude configuration file
type ConfigFile struct {
	// Name is the filename (e.g., "CLAUDE.md", "settings.json", "agents.md")
	Name string
	// Path is the absolute path to the file
	Path string
	// Content is the file contents
	Content string
	// ModTime is the last modification timestamp
	ModTime time.Time
}

// ClaudeConfigManager manages access to Claude configuration files
// located in the ~/.claude directory
type ClaudeConfigManager struct {
	// claudeDir is the path to the ~/.claude directory
	claudeDir string
	// home is the user's home directory, where the other sensitive files live and the
	// dotfiles roots are.
	home string
	// creds is the credential set of home, loaded on first use.
	creds     *credfiles.Set
	credsOnce sync.Once
	// locker replaces the package lock in tests.
	locker readWriteLocker
}

// claudeConfigMu is package-wide because a manager is built per request.
var claudeConfigMu sync.RWMutex //nolint:gochecknoglobals

type readWriteLocker interface {
	sync.Locker
	RLock()
	RUnlock()
}

func (m *ClaudeConfigManager) lock() readWriteLocker {
	if m.locker != nil {
		return m.locker
	}
	return &claudeConfigMu
}

// editablePath resolves filename to one of the files ListConfigs offers: a non-hidden
// regular file directly in claudeDir. A link may lead elsewhere (dotfile managers),
// but not to a file with a hidden name nor to any sensitive file (claudeDir's hidden
// files, ~/.claude.json, ~/.ssh and the like), whatever it is called. writeTarget
// further limits where a save through a link may go.
func (m *ClaudeConfigManager) editablePath(filename string) (string, error) {
	if filename != filepath.Base(filename) || strings.HasPrefix(filename, ".") {
		return "", fmt.Errorf("%w: %q is not an editable config file", ErrInvalidConfig, filename)
	}
	path, err := resolveConfigPath(m.claudeDir, filename)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidConfig, err)
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path, nil // missing or unreadable: the caller's own access reports it
	}
	if strings.HasPrefix(filepath.Base(target), ".") || credfiles.Secret(filepath.Base(target), true) {
		return "", fmt.Errorf("%w: %q links to a hidden or credential-named file", ErrInvalidConfig, filename)
	}
	info, err := os.Stat(target)
	if err != nil {
		return path, nil
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %q is not a regular file", ErrInvalidConfig, filename)
	}
	if !m.confined(target) {
		return "", fmt.Errorf("%w: %q leads to a place the editor does not use", ErrInvalidConfig, filename)
	}
	if m.isSensitiveFile(info, target) {
		return "", fmt.Errorf("%w: %q is another name for a sensitive file", ErrInvalidConfig, filename)
	}
	return path, nil
}

// NewClaudeConfigManager creates a new ClaudeConfigManager instance
// with the ~/.claude directory resolved
func NewClaudeConfigManager() (*ClaudeConfigManager, error) {
	claudeDir, err := GetClaudeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get Claude directory: %w", err)
	}

	return &ClaudeConfigManager{
		claudeDir: claudeDir,
		home:      filepath.Dir(claudeDir), // GetClaudeDir is <home>/.claude
	}, nil
}

// GetClaudeDir returns the path to the ~/.claude directory
func GetClaudeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get user home directory: %w", err)
	}

	return filepath.Join(home, ".claude"), nil
}

// ResolveClaudeHistoryDir returns the directory holding Claude Code's JSONL
// session-history files, which two independent consumers walk and watch:
// server's TokenStore/ArtifactExtractor (BuildRuntimeDeps) and session's
// HistoryLinker fsnotify watcher.
//
// In production (isIsolated=false) that is the real ~/.claude/projects. An
// isolated test/demo instance must not touch it: on a dev machine with a long
// Claude Code history that tree is thousands of real JSONL files, some large,
// which overflows the consumers' bounded parse/scan queues and made the
// walk+parse take 100s-1500s+ in CI, well past any reasonable test timeout.
// Under isolation this returns (and creates) a per-instance directory inside
// the isolated config dir instead — it starts empty, so both consumers stay
// fully functional against test fixtures without ever reading real session
// data. Same hazard class as IsIsolatedInstance's other documented case (the
// shared tmux socket); here the isolated resource is the config dir.
//
// isIsolated is a parameter rather than an internal IsIsolatedInstance() call
// so both branches are directly unit-testable — every test exercising this is
// itself a go test binary, where IsIsolatedInstance() is unconditionally true.
func ResolveClaudeHistoryDir(homeDir string, isIsolated bool) (string, error) {
	if !isIsolated {
		return filepath.Join(homeDir, ".claude", "projects"), nil
	}
	configDir, err := GetConfigDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve isolated config dir for Claude history: %w", err)
	}
	historyDir := filepath.Join(configDir, "claude-projects")
	if err := os.MkdirAll(historyDir, 0750); err != nil {
		return "", fmt.Errorf("failed to create isolated Claude history dir %s: %w", historyDir, err)
	}
	return historyDir, nil
}

// toValidUTF8 ensures the content is valid UTF-8 for protobuf marshaling.
// Invalid UTF-8 sequences are replaced with the Unicode replacement character.
func toValidUTF8(content []byte) string {
	if utf8.Valid(content) {
		return string(content)
	}
	// Replace invalid UTF-8 sequences with replacement character (U+FFFD)
	return strings.ToValidUTF8(string(content), "�")
}

// resolveConfigPath joins filename onto claudeDir and rejects any result that
// escapes claudeDir (e.g. filename containing "../"). filename ultimately
// comes from RPC requests (see server/services/claudeconfig/config_service.go), so it must
// not be trusted to stay within the Claude config directory.
func resolveConfigPath(claudeDir, filename string) (string, error) {
	base := filepath.Clean(claudeDir)
	joined := filepath.Clean(filepath.Join(base, filename))
	if !strings.HasPrefix(joined+string(filepath.Separator), base+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid filename: %q escapes the Claude config directory", filename)
	}
	return joined, nil
}

// GetConfig reads a specific Claude configuration file by name
// Common file names include "CLAUDE.md", "settings.json", "agents.md"
func (m *ClaudeConfigManager) GetConfig(filename string) (*ConfigFile, error) {
	m.lock().RLock()
	defer m.lock().RUnlock()

	filePath, err := m.editablePath(filename)
	if err != nil {
		return nil, err
	}

	// Check if file exists
	info, err := os.Stat(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrConfigNotFound, filename)
		}
		return nil, fmt.Errorf("failed to stat config file: %w", err)
	}

	// Read file contents
	// #nosec G304 -- filePath was already validated above via editablePath.
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	return &ConfigFile{
		Name:    filename,
		Path:    filePath,
		Content: toValidUTF8(content),
		ModTime: info.ModTime(),
	}, nil
}

// ListConfigs returns all configuration files in the ~/.claude directory
func (m *ClaudeConfigManager) ListConfigs() ([]ConfigFile, error) {
	m.lock().RLock()
	defer m.lock().RUnlock()

	// Check if directory exists
	if _, err := os.Stat(m.claudeDir); err != nil {
		if os.IsNotExist(err) {
			// Directory doesn't exist yet - return empty list
			return []ConfigFile{}, nil
		}
		return nil, fmt.Errorf("failed to access Claude directory: %w", err)
	}

	// Read directory entries
	entries, err := os.ReadDir(m.claudeDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read Claude directory: %w", err)
	}

	configs := make([]ConfigFile, 0, len(entries))
	for _, entry := range entries {
		// Skip directories and whatever GetConfig would refuse
		if entry.IsDir() {
			continue
		}
		filePath, err := m.editablePath(entry.Name())
		if err != nil {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue // Skip files we can't stat
		}

		// #nosec G304 -- filePath passed editablePath, and its name was enumerated
		// from m.claudeDir itself, not caller-supplied input.
		content, err := os.ReadFile(filePath)
		if err != nil {
			continue // Skip files we can't read
		}

		configs = append(configs, ConfigFile{
			Name:    entry.Name(),
			Path:    filePath,
			Content: toValidUTF8(content),
			ModTime: info.ModTime(),
		})
	}

	return configs, nil
}

// UpdateConfig updates a Claude configuration file atomically with backup
// It creates a .bak file before writing, and uses a temporary file for atomicity.
// JSON files are validated before writing to prevent corrupt settings files.
func (m *ClaudeConfigManager) UpdateConfig(filename string, content string) error {
	m.lock().Lock()
	defer m.lock().Unlock()

	// Validate JSON content before writing to prevent corrupt settings files.
	if strings.HasSuffix(filename, ".json") {
		var v interface{}
		if err := json.Unmarshal([]byte(content), &v); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidJSON, err)
		}
	}

	filePath, err := m.editablePath(filename)
	if err != nil {
		return err
	}

	// Create directory if it doesn't exist
	if err := os.MkdirAll(m.claudeDir, 0750); err != nil {
		return fmt.Errorf("failed to create Claude directory: %w", err)
	}

	target, mode, err := m.writeTarget(filePath)
	if err != nil {
		return err
	}

	// The backup sits beside the name in claudeDir, also when the file is a link.
	// #nosec G304 -- target passed editablePath and writeTarget.
	previous, err := os.ReadFile(target)
	switch {
	case err == nil:
		if err := replaceFile(filePath+".bak", previous, 0600); err != nil {
			return fmt.Errorf("failed to create backup: %w", err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("failed to read config file: %w", err)
	}

	if err := replaceFile(target, []byte(content), mode); err != nil {
		return fmt.Errorf("failed to atomically update file: %w", err)
	}
	return nil
}

// dotfilesRoots are where dotfile managers (stow-style trees, chezmoi) keep what
// ~/.claude links to, relative to the home directory. A link is written through only
// into a regular file in one of them, or in claudeDir itself: the editor writes the
// agent's own settings and the files its manager provides, not whatever a link names.
var dotfilesRoots = []string{"dotfiles", ".dotfiles", "dots", ".dots", ".local/share/chezmoi"} //nolint:gochecknoglobals

// neverWritten are directory names that are not written through a link anywhere
// below a dotfiles root.
var neverWritten = []string{".git", ".ssh", ".gnupg", ".aws", ".kube", ".stapler-squad"} //nolint:gochecknoglobals

// writeTarget says where saving path writes and with which mode. A plain or new file
// is replaced in place (0600). A link is kept and its target written, keeping the
// target's mode, when the target is a regular file below claudeDir or a dotfiles root
// of the configured home (never inside neverWritten directories).
func (m *ClaudeConfigManager) writeTarget(path string) (string, os.FileMode, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || (err == nil && info.Mode()&os.ModeSymlink == 0) {
		return path, 0600, nil
	}
	if err != nil {
		return "", 0, fmt.Errorf("failed to stat config file: %w", err)
	}
	refused := fmt.Errorf("%w: %q links to a place the editor does not write", ErrInvalidConfig, filepath.Base(path))
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", 0, refused
	}
	targetInfo, err := os.Stat(target)
	if err != nil {
		return "", 0, refused
	}
	if !targetInfo.Mode().IsRegular() {
		return "", 0, refused
	}
	if m.confined(target) {
		return target, targetInfo.Mode().Perm(), nil
	}
	return "", 0, refused
}

// confined reports whether target (resolved) is a place the editor reads and writes:
// claudeDir, or a dotfiles root that really lies inside the home directory, and never
// under a neverWritten directory. This is one rule for both directions, so what a link
// may lead to when saved is also what it may lead to when read (not /proc, /dev or
// an arbitrary readable file).
func (m *ClaudeConfigManager) confined(target string) bool {
	if hasNeverWritten(target) {
		return false
	}
	roots := []string{m.claudeDir}
	if m.home != "" {
		realHome, err := filepath.EvalSymlinks(m.home)
		if err != nil {
			return false
		}
		for _, r := range dotfilesRoots {
			root, err := filepath.EvalSymlinks(filepath.Join(m.home, filepath.FromSlash(r)))
			if err != nil {
				continue
			}
			if _, inside := relWithin(realHome, root); inside { // a root that leads out of home is no root
				roots = append(roots, root)
			}
		}
	}
	for _, root := range roots {
		if rel, ok := relWithin(root, target); ok && !hasNeverWritten(rel) {
			return true
		}
	}
	return false
}

// relWithin returns path relative to dir (resolved) when the already resolved path is below it.
func relWithin(dir, path string) (string, bool) {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(realDir, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func hasNeverWritten(rel string) bool {
	for _, comp := range strings.Split(rel, string(filepath.Separator)) {
		for _, name := range neverWritten {
			if strings.EqualFold(comp, name) {
				return true
			}
		}
	}
	return false
}

// replaceFile writes data to a fresh temporary file and renames it onto path, so
// whatever was at path (a link included) is replaced, never written into.
func replaceFile(path string, data []byte, mode os.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create temporary file: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Chmod(mode), tmp.Close()); err != nil {
		return fmt.Errorf("failed to write temporary file: %w", err)
	}
	return os.Rename(tmp.Name(), path)
}

// isSensitiveFile reports whether info is one of claudeDir's hidden files, or a
// credential file of the home directory (one of the shared credfiles locations), under
// another name (a symlink or hard link).
func (m *ClaudeConfigManager) isSensitiveFile(info os.FileInfo, target string) bool {
	if entries, err := os.ReadDir(m.claudeDir); err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".") && sameFileAt(info, filepath.Join(m.claudeDir, entry.Name())) {
				return true
			}
		}
	}
	if m.home == "" {
		return false
	}
	m.credsOnce.Do(func() { m.creds = credfiles.Load(m.home, ".claude") })
	return m.creds.Has(info) || m.creds.Covers(target)
}

func sameFileAt(info os.FileInfo, path string) bool {
	other, err := os.Stat(path)
	return err == nil && os.SameFile(info, other)
}

// ValidateJSON validates a JSON configuration file against a schema
// Returns nil if valid, error with details if invalid
func (m *ClaudeConfigManager) ValidateJSON(filename string, content string) error {
	// Only validate JSON files
	if !strings.HasSuffix(filename, ".json") {
		return nil // Not a JSON file, skip validation
	}

	// Check if content is valid JSON first
	var jsonData interface{}
	if err := json.Unmarshal([]byte(content), &jsonData); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}

	// For settings.json, validate against schema
	if filename == "settings.json" {
		schemaLoader := gojsonschema.NewStringLoader(settingsJSONSchema)
		documentLoader := gojsonschema.NewStringLoader(content)

		result, err := gojsonschema.Validate(schemaLoader, documentLoader)
		if err != nil {
			return fmt.Errorf("schema validation error: %w", err)
		}

		if !result.Valid() {
			// Collect validation errors
			var errMsgs []string
			for _, desc := range result.Errors() {
				errMsgs = append(errMsgs, desc.String())
			}
			return fmt.Errorf("%w: %s", ErrInvalidJSON, strings.Join(errMsgs, "; "))
		}
	}

	return nil
}

// UpdateConfigWithValidation updates a config file with JSON validation
// This is a convenience method that combines validation and update
func (m *ClaudeConfigManager) UpdateConfigWithValidation(filename string, content string) error {
	// Validate JSON content before writing
	if err := m.ValidateJSON(filename, content); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}

	// Proceed with atomic update
	return m.UpdateConfig(filename, content)
}
