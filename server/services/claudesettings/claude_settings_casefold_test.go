package claudesettings

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/pkg/classifier"
)

func TestPathPattern_should_IgnoreCase_When_TheFileSystemDoes(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	p := newPathPattern("./Secrets/**", "project")
	target := classifier.PathTarget{ToolName: "Read", Cwd: e.cwd, ToolInput: filePath(filepath.Join(e.cwd, "secrets", "K"))}
	p.foldCase = false
	assert.False(t, p.matches(target))
	p.foldCase = true
	assert.True(t, p.matches(target))
}
