package claudeconfig

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

func TestClaudeConfigRPCs_ShouldAnswerInvalidArgument_When_NameIsNotAnEditableFile(t *testing.T) {
	claudeConfigTestDir(t)
	svc := NewConfigService()
	for _, name := range []string{".credentials.json", "nested/file.md", "../outside.md"} {
		_, err := svc.GetClaudeConfig(context.Background(),
			connect.NewRequest(&sessionv1.GetClaudeConfigRequest{Filename: name}))
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "get %s: %v", name, err)

		for _, validate := range []bool{false, true} {
			_, err = svc.UpdateClaudeConfig(context.Background(),
				connect.NewRequest(&sessionv1.UpdateClaudeConfigRequest{Filename: name, Content: "{}", Validate: validate}))
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "update %s validate=%v: %v", name, validate, err)
		}
	}
}
