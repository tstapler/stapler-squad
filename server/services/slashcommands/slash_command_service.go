// Package slashcommands serves ListSlashCommands from disk and built-ins.
package slashcommands

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/fsops"
)

// builtinClaudeCommands lists hardcoded Claude Code CLI built-ins that are always shown.
var builtinClaudeCommands = []*sessionv1.SlashCommandInfo{
	{Name: "help", Title: "Help", Description: "Show help and available commands", Source: "builtin"},
	{Name: "clear", Title: "Clear", Description: "Clear the conversation history", Source: "builtin"},
	{Name: "compact", Title: "Compact", Description: "Compact conversation to reduce context", Source: "builtin"},
	{Name: "history", Title: "History", Description: "Show conversation history", Source: "builtin"},
	{Name: "review", Title: "Review", Description: "Review current diff", Source: "builtin"},
	{Name: "memory", Title: "Memory", Description: "Show memory file contents", Source: "builtin"},
	{Name: "config", Title: "Config", Description: "Open configuration settings", Source: "builtin"},
	{Name: "model", Title: "Model", Description: "Select the active model", Source: "builtin"},
}

// SlashCommandService resolves slash commands from disk and built-ins.
type SlashCommandService struct{}

// NewSlashCommandService returns an initialized SlashCommandService.
func NewSlashCommandService() *SlashCommandService {
	return &SlashCommandService{}
}

// collector accumulates commands; the first entry to claim a name wins.
type collector struct {
	seen     map[string]bool
	commands []*sessionv1.SlashCommandInfo
}

func (c *collector) add(cmds ...*sessionv1.SlashCommandInfo) {
	for _, cmd := range cmds {
		if !c.seen[cmd.Name] {
			c.commands = append(c.commands, cmd)
			c.seen[cmd.Name] = true
		}
	}
}

// ListSlashCommands lists the skills and commands of ~/.claude/ and
// target_directory/.claude/, those of enabled plugins, and built-ins. As in Claude
// Code, a skill beats a command of the same name and a user skill beats a project
// skill; project commands beat user commands, and built-ins fill remaining gaps.
func (s *SlashCommandService) ListSlashCommands(
	ctx context.Context,
	req *connect.Request[sessionv1.ListSlashCommandsRequest],
) (*connect.Response[sessionv1.ListSlashCommandsResponse], error) {
	projectDir := projectDirectory(req.Msg.GetTargetDirectory())
	claudeDir := ""
	if homeDir, err := os.UserHomeDir(); err == nil {
		claudeDir = filepath.Join(homeDir, ".claude")
	}

	c := &collector{seen: map[string]bool{}}
	if claudeDir != "" {
		c.addSkills(filepath.Join(claudeDir, "skills"), "", "user")
	}
	if projectDir != "" {
		c.addSkills(filepath.Join(projectDir, ".claude", "skills"), "", "project")
		c.add(walkCommandDir(resolveSymlinks(filepath.Join(projectDir, ".claude", "commands")), "project")...)
	}
	if claudeDir != "" {
		c.add(walkCommandDir(resolveSymlinks(filepath.Join(claudeDir, "commands")), "user")...)
		c.addPlugins(claudeDir, projectDir)
	}
	c.add(builtinClaudeCommands...)

	return connect.NewResponse(&sessionv1.ListSlashCommandsResponse{
		Commands: c.commands,
	}), nil
}

// projectDirectory expands and validates the RPC-supplied target_directory, which has
// no other upstream containment, with the same check CreateWorkflow applies to the
// identical field. It returns "" when there is no usable directory.
func projectDirectory(targetDir string) string {
	if targetDir == "" {
		return ""
	}
	expanded, err := fsops.ExpandTilde(targetDir)
	if err != nil {
		return ""
	}
	if err := fsops.ValidateTargetDirectory(expanded); err != nil {
		log.Warn("[ListSlashCommands] rejected target_directory", "target_directory", targetDir, "err", err)
		return ""
	}
	return expanded
}

// resolveSymlinks returns the real path, or path itself if it cannot be resolved.
// filepath.WalkDir does not follow a symlinked root.
func resolveSymlinks(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// walkCommandDir walks dir recursively, returning one SlashCommandInfo per .md file.
// Skips CLAUDE.md and README.md (meta files, not commands).
func walkCommandDir(dir, source string) []*sessionv1.SlashCommandInfo {
	var commands []*sessionv1.SlashCommandInfo
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".md") {
			return nil
		}
		if name == "CLAUDE.md" || name == "README.md" {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		cmdName := relPathToCommandName(rel)
		title, desc := parseCommandFrontmatter(path)
		if title == "" {
			title = cmdName
		}
		commands = append(commands, &sessionv1.SlashCommandInfo{
			Name:        cmdName,
			Title:       title,
			Description: desc,
			Source:      source,
		})
		return nil
	})
	return commands
}

// relPathToCommandName converts "code/fix-loop.md" → "code:fix-loop".
func relPathToCommandName(rel string) string {
	rel = strings.TrimSuffix(rel, ".md")
	return strings.ReplaceAll(rel, string(filepath.Separator), ":")
}

// parseCommandFrontmatter extracts title and description from YAML frontmatter.
// Frontmatter is delimited by "---" lines at the top of the file.
func parseCommandFrontmatter(path string) (title, description string) {
	// #nosec G304 -- path is enumerated by filepath.WalkDir in walkCommandDir over a
	// directory that's either the trusted ~/.claude/commands, or target_directory after
	// ListSlashCommands validated it with fsops.ValidateTargetDirectory (absolute, no
	// traversal components); never opened from a raw, unvalidated RPC string.
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	inFrontmatter := false
	for scanner.Scan() {
		line := scanner.Text()
		if line == "---" {
			if !inFrontmatter {
				inFrontmatter = true
				continue
			}
			break
		}
		if !inFrontmatter {
			break
		}
		if after, ok := strings.CutPrefix(line, "title:"); ok {
			title = strings.TrimSpace(after)
		} else if after, ok := strings.CutPrefix(line, "description:"); ok {
			description = strings.TrimSpace(after)
		}
	}
	return title, description
}
