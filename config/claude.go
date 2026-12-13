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
	// resolved is called once a link is resolved and confined, before the identity of what
	// it leads to is taken (tests).
	resolved func()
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
	m.warm()
	m.lock().RLock()
	defer m.lock().RUnlock()

	path, target, err := m.resolveTarget(filename)
	if errors.Is(err, errDangling) || (err == nil && target.info == nil) {
		return nil, fmt.Errorf("%w: %s", ErrConfigNotFound, filename)
	}
	if err != nil {
		return nil, err
	}
	content, info, err := target.read()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrConfigNotFound, filename)
		}
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}
	return &ConfigFile{Name: filename, Path: path, Content: toValidUTF8(content), ModTime: info.ModTime()}, nil
}

// ListConfigs returns all configuration files in the ~/.claude directory
func (m *ClaudeConfigManager) ListConfigs() ([]ConfigFile, error) {
	m.warm()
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
		// Skip directories and whatever GetConfig would refuse or cannot read
		if entry.IsDir() {
			continue
		}
		path, target, err := m.resolveTarget(entry.Name())
		if err != nil || target.info == nil {
			continue
		}
		content, info, err := target.read()
		if err != nil {
			continue
		}
		configs = append(configs, ConfigFile{Name: entry.Name(), Path: path, Content: toValidUTF8(content), ModTime: info.ModTime()})
	}

	return configs, nil
}

// UpdateConfig updates a Claude configuration file atomically with backup
// It creates a .bak file before writing, and uses a temporary file for atomicity.
// JSON files are validated before writing to prevent corrupt settings files.
func (m *ClaudeConfigManager) UpdateConfig(filename string, content string) error {
	m.warm()
	m.lock().Lock()
	defer m.lock().Unlock()

	// Validate JSON content before writing to prevent corrupt settings files.
	if strings.HasSuffix(filename, ".json") {
		var v interface{}
		if err := json.Unmarshal([]byte(content), &v); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidJSON, err)
		}
	}

	_, target, err := m.resolveTarget(filename)
	if errors.Is(err, errDangling) {
		return fmt.Errorf("%w: %q links to a place the editor does not write", ErrInvalidConfig, filename)
	}
	if err != nil {
		return err
	}

	// Create directory if it doesn't exist
	if err := os.MkdirAll(m.claudeDir, 0750); err != nil {
		return fmt.Errorf("failed to create Claude directory: %w", err)
	}

	if target.rootInfo == nil {
		// A directory made just now is the one the file is created in. The identity is taken
		// by path: nothing else decides what a missing claudeDir is, and the file is created
		// below it with an exclusive open and a rename.
		if dir, err := os.Stat(m.claudeDir); err == nil {
			target.rootInfo = dir
		}
	}

	// A plain or new file is replaced in place (0600); a link is kept and its target
	// written, keeping the target's mode.
	mode := os.FileMode(0600)
	if target.viaLink && target.info != nil {
		mode = target.info.Mode().Perm()
	}

	// The backup sits beside the name in claudeDir, also when the file is a link.
	if target.info != nil {
		previous, _, err := target.read()
		if err != nil {
			return fmt.Errorf("failed to read config file: %w", err)
		}
		if err := m.writeBackup(filename+".bak", previous); err != nil {
			return fmt.Errorf("failed to create backup: %w", err)
		}
	}

	if err := target.write([]byte(content), mode); err != nil {
		return fmt.Errorf("failed to atomically update file: %w", err)
	}
	return nil
}

func (m *ClaudeConfigManager) writeBackup(name string, data []byte) error {
	root, err := os.OpenRoot(m.claudeDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return replaceIn(root, name, data, 0600)
}

// dotfilesRoots are where dotfile managers (stow-style trees, chezmoi) keep what
// ~/.claude links to, relative to the home directory. A link is written through only
// into a regular file in one of them, or in claudeDir itself: the editor writes the
// agent's own settings and the files its manager provides, not whatever a link names.
func dotfilesRoots() []string {
	return []string{"dotfiles", ".dotfiles", "dots", ".dots", ".local/share/chezmoi"}
}

// neverWritten are directory names that are not written through a link anywhere
// below a dotfiles root.
func neverWritten() []string {
	return []string{".git", ".ssh", ".gnupg", ".aws", ".kube", ".stapler-squad"}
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
		for _, name := range neverWritten() {
			if strings.EqualFold(comp, name) {
				return true
			}
		}
	}
	return false
}

// isSensitiveFile reports whether info is one of claudeDir's hidden files, or a
// credential file of the home directory (one of the shared credfiles locations), under
// another name (a symlink or hard link).
func (m *ClaudeConfigManager) isSensitiveFile(info os.FileInfo, target string) bool {
	if m.isSensitiveInfo(info) {
		return true
	}
	return m.home != "" && m.credentials().Covers(target)
}

// isSensitiveInfo judges an open file by identity: one of claudeDir's hidden files, or a
// credential file of home (any name it has), whatever its link count is right now.
func (m *ClaudeConfigManager) isSensitiveInfo(info os.FileInfo) bool {
	if entries, err := os.ReadDir(m.claudeDir); err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".") && sameFileAt(info, filepath.Join(m.claudeDir, entry.Name())) {
				return true
			}
		}
	}
	return m.home != "" && m.credentials().Has(info)
}

// credentialsKnown reports whether the credential files are known (or there are none to know).
func (m *ClaudeConfigManager) credentialsKnown() bool {
	return m.home == "" || m.credentials().Known()
}

// credentialWait is how long the first request that finds the credential files unknown waits
// for them, before it takes the lock; other requests do not wait, and files are judged by the
// link-count rule until they are known.
const credentialWait = 2 * time.Second

// warm gives the credential walk a bounded moment to finish. It is called before the lock is
// taken, so a slow walk cannot hold up the writers.
func (m *ClaudeConfigManager) warm() {
	if m.home != "" {
		m.credentials().WaitOnce(credentialWait)
	}
}

// PrewarmClaudeCredentials starts reading the credential directories of the home directory
// so that the first request finds them known.
func PrewarmClaudeCredentials() {
	if home, err := os.UserHomeDir(); err == nil {
		credfiles.Load(home, ".claude")
	}
}

func (m *ClaudeConfigManager) credentials() *credfiles.Set {
	m.credsOnce.Do(func() { m.creds = credfiles.Load(m.home, ".claude") })
	return m.creds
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
