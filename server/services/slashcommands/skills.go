package slashcommands

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

const skillFile = "SKILL.md"

type skillMeta struct {
	Name          string `yaml:"name"`
	Description   string `yaml:"description"`
	UserInvocable *bool  `yaml:"user-invocable"`
}

// addSkills adds every <root>/<name>/SKILL.md skill, named prefix+name. A non-empty
// confine skips skill files that resolve outside it.
func (c *collector) addSkills(root, prefix, source, confine string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		// Not filtered on e.IsDir(): a skill directory may be a symlink.
		c.addSkill(filepath.Join(root, e.Name()), prefix, e.Name(), source, confine)
	}
}

// addSkill adds the skill in dir, if it has a readable SKILL.md. A skill hidden with
// user-invocable: false is not listed but still claims its name.
func (c *collector) addSkill(dir, prefix, fallbackName, source, confine string) {
	path := filepath.Join(dir, skillFile)
	meta, ok := readSkillMeta(path)
	if !ok || !insideRoot(confine, path) {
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
	data, err := readHead(path, maxHeader)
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
