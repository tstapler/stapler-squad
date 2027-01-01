package slashcommands

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

const (
	skillFile = "SKILL.md"
	// maxSkillHeader bounds how much of a SKILL.md is read to find its frontmatter.
	maxSkillHeader = 64 << 10
)

type skillMeta struct {
	Name          string `yaml:"name"`
	Description   string `yaml:"description"`
	UserInvocable *bool  `yaml:"user-invocable"`
}

// addSkills adds every <root>/<name>/SKILL.md skill, named prefix+name.
func (c *collector) addSkills(root, prefix, source string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		// Not filtered on e.IsDir(): a skill directory may be a symlink.
		c.addSkill(filepath.Join(root, e.Name()), prefix, e.Name(), source)
	}
}

// addSkill adds the skill in dir, if it has a readable SKILL.md. A skill hidden with
// user-invocable: false is not listed but still claims its name.
func (c *collector) addSkill(dir, prefix, fallbackName, source string) {
	meta, ok := readSkillMeta(filepath.Join(dir, skillFile))
	if !ok {
		return
	}
	name := prefix + fallbackName
	if isCommandSegment(meta.Name) {
		name = prefix + meta.Name
	}
	if meta.UserInvocable != nil && !*meta.UserInvocable {
		c.seen[name] = true
		return
	}
	c.add(&sessionv1.SlashCommandInfo{
		Name:        name,
		Title:       name,
		Description: strings.Join(strings.Fields(meta.Description), " "),
		Source:      source,
	})
}

// isCommandSegment reports whether s can be typed as one segment of a slash command.
func isCommandSegment(s string) bool {
	return s != "" && !strings.ContainsAny(s, " \t\r\n/\\:")
}

// readSkillMeta reads a SKILL.md's frontmatter. ok is false when the file is not a
// readable regular file.
func readSkillMeta(path string) (meta skillMeta, ok bool) {
	// Stat first: opening a FIFO would block.
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return meta, false
	}
	// #nosec G304 -- path is built from directory listings under the Claude config dir,
	// an installed plugin, or a validated target_directory.
	f, err := os.Open(path)
	if err != nil {
		return meta, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSkillHeader))
	if err != nil {
		return meta, false
	}
	return parseSkillMeta(string(data)), true
}

func parseSkillMeta(content string) skillMeta {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	rest, found := strings.CutPrefix(content, "---\n")
	if !found {
		return skillMeta{}
	}
	block, _, found := strings.Cut(rest, "\n---")
	if !found {
		return skillMeta{}
	}
	var meta skillMeta
	if err := yaml.Unmarshal([]byte(block), &meta); err == nil {
		return meta
	}
	return parseSkillLines(block)
}

// parseSkillLines reads frontmatter that is not valid YAML, typically an unquoted
// description containing ": ".
func parseSkillLines(block string) skillMeta {
	var meta skillMeta
	for _, line := range strings.Split(block, "\n") {
		key, value, _ := strings.Cut(line, ":")
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch key {
		case "name":
			meta.Name = value
		case "description":
			meta.Description = value
		case "user-invocable":
			if b, err := strconv.ParseBool(value); err == nil {
				meta.UserInvocable = &b
			}
		}
	}
	return meta
}
