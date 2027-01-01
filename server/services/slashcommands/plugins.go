package slashcommands

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
)

const pluginSource = "plugin"

type pluginInstall struct {
	Scope       string `json:"scope"`
	InstallPath string `json:"installPath"`
	ProjectPath string `json:"projectPath"`
}

type pluginManifest struct {
	Name           string          `json:"name"`
	DefaultEnabled *bool           `json:"defaultEnabled"`
	Skills         json.RawMessage `json:"skills"`
	Commands       json.RawMessage `json:"commands"`
}

// addPlugins adds the commands and skills of installed, enabled plugins, named
// "<plugin>:<name>". projectDir may be empty.
func (c *collector) addPlugins(claudeDir, projectDir string) {
	var installed struct {
		Plugins map[string][]pluginInstall `json:"plugins"`
	}
	if !readJSON(filepath.Join(claudeDir, "plugins", "installed_plugins.json"), &installed) {
		return
	}
	enabled := enabledPlugins(claudeDir, projectDir)
	for _, key := range slices.Sorted(maps.Keys(installed.Plugins)) {
		install, ok := pickInstall(installed.Plugins[key], projectDir)
		if !ok {
			continue
		}
		var manifest pluginManifest
		manifestPath := filepath.Join(install.InstallPath, ".claude-plugin", "plugin.json")
		if insideRoot(install.InstallPath, manifestPath) {
			readJSON(manifestPath, &manifest)
		}
		on, set := enabled[key]
		if !set {
			on = manifest.DefaultEnabled == nil || *manifest.DefaultEnabled
		}
		if !on {
			continue
		}
		name := manifest.Name
		if !isCommandSegment(name) {
			name, _, _ = strings.Cut(key, "@")
		}
		c.addPluginCommands(install.InstallPath, name, manifest.Commands)
		c.addPluginSkills(install.InstallPath, name, manifest.Skills)
	}
}

// pickInstall returns the install that applies to projectDir, preferring the most
// specific scope. Project and local installs apply only to their own directory.
func pickInstall(installs []pluginInstall, projectDir string) (pluginInstall, bool) {
	for _, scope := range []string{"local", "project", "user", "managed"} {
		for _, in := range installs {
			if in.Scope != scope || in.InstallPath == "" {
				continue
			}
			if (scope == "local" || scope == "project") && !sameDir(in.ProjectPath, projectDir) {
				continue
			}
			return in, true
		}
	}
	return pluginInstall{}, false
}

func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return resolveSymlinks(filepath.Clean(a)) == resolveSymlinks(filepath.Clean(b))
}

// enabledPlugins merges the enabledPlugins setting: local over project over user.
func enabledPlugins(claudeDir, projectDir string) map[string]bool {
	files := []string{filepath.Join(claudeDir, "settings.json")}
	if projectDir != "" {
		files = append(files,
			filepath.Join(projectDir, ".claude", "settings.json"),
			filepath.Join(projectDir, ".claude", "settings.local.json"))
	}
	enabled := map[string]bool{}
	for _, file := range files {
		var settings struct {
			EnabledPlugins map[string]any `json:"enabledPlugins"`
		}
		readJSON(file, &settings)
		for key, value := range settings.EnabledPlugins {
			enabled[key] = value != false
		}
	}
	return enabled
}

// readJSON decodes path into v, reporting whether it succeeded. A file over
// maxJSON is rejected; a missing file is not logged.
func readJSON(path string, v any) bool {
	data, err := readHead(path, maxJSON+1)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false
	case err == nil && len(data) > maxJSON:
		err = errors.New("file is too large")
	case err == nil:
		err = json.Unmarshal(data, v)
	}
	if err != nil {
		log.Warn("[ListSlashCommands] unreadable JSON file", "path", path, "err", err)
	}
	return err == nil
}

// pluginPath resolves rel inside the plugin root, rejecting paths that leave it.
func pluginPath(root, rel string) (string, bool) {
	root = resolveSymlinks(root)
	path := resolveSymlinks(filepath.Join(root, rel))
	inside, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(inside) {
		return "", false
	}
	return path, true
}

// manifestPaths reads a manifest field holding one path or a list of paths.
func manifestPaths(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) != nil {
		return nil
	}
	return many
}

// addPluginSkills scans skills/ plus the manifest's skills paths. A plugin with
// neither, but a root SKILL.md, is a single skill named after the plugin.
func (c *collector) addPluginSkills(root, plugin string, raw json.RawMessage) {
	prefix := plugin + ":"
	defaultDir, ok := pluginPath(root, "skills")
	if info, err := os.Stat(defaultDir); ok && err == nil && info.IsDir() {
		c.addSkills(defaultDir, prefix, pluginSource, root)
	} else if len(raw) == 0 {
		c.addSkill(root, prefix, plugin, pluginSource, root)
	}
	for _, rel := range manifestPaths(raw) {
		dir, ok := pluginPath(root, rel)
		if !ok {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, skillFile)); err != nil {
			c.addSkills(dir, prefix, pluginSource, root)
			continue
		}
		fallback := filepath.Base(dir)
		if dir == resolveSymlinks(root) {
			fallback = plugin
		}
		c.addSkill(dir, prefix, fallback, pluginSource, root)
	}
}

// addPluginCommands scans commands/, or the manifest's commands field, which
// replaces it: paths, or a map of command name to its source or inline content.
func (c *collector) addPluginCommands(root, plugin string, raw json.RawMessage) {
	var named map[string]struct {
		Source      string `json:"source"`
		Description string `json:"description"`
	}
	if json.Unmarshal(raw, &named) == nil && named != nil {
		for _, name := range slices.Sorted(maps.Keys(named)) {
			entry := named[name]
			if path, ok := pluginPath(root, entry.Source); ok && entry.Source != "" && entry.Description == "" {
				_, entry.Description = parseCommandFrontmatter(path)
			}
			c.addPluginCommand(plugin, &sessionv1.SlashCommandInfo{Name: name, Title: name, Description: entry.Description})
		}
		return
	}
	paths := []string{"commands"}
	if len(raw) > 0 {
		paths = manifestPaths(raw)
	}
	for _, rel := range paths {
		c.addPluginCommandPath(root, plugin, rel)
	}
}

func (c *collector) addPluginCommandPath(root, plugin, rel string) {
	path, ok := pluginPath(root, rel)
	if !ok {
		return
	}
	info, err := os.Stat(path)
	switch {
	case err != nil:
	case info.IsDir():
		for _, cmd := range walkCommandDir(path, pluginSource, root) {
			c.addPluginCommand(plugin, cmd)
		}
	case info.Mode().IsRegular() && strings.HasSuffix(path, ".md"):
		name := strings.TrimSuffix(filepath.Base(path), ".md")
		title, desc := parseCommandFrontmatter(path)
		if title == "" {
			title = name
		}
		c.addPluginCommand(plugin, &sessionv1.SlashCommandInfo{Name: name, Title: title, Description: desc})
	}
}

// addPluginCommand namespaces cmd under plugin and adds it.
func (c *collector) addPluginCommand(plugin string, cmd *sessionv1.SlashCommandInfo) {
	if cmd.Title == cmd.Name {
		cmd.Title = plugin + ":" + cmd.Name
	}
	cmd.Name = plugin + ":" + cmd.Name
	cmd.Source = pluginSource
	c.add(cmd)
}
