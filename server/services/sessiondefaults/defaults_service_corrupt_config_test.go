package sessiondefaults

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	connect "connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
)

func TestDefaultsService_should_RefuseWrite_When_ConfigFileDoesNotParse(t *testing.T) {
	svc := newIsolatedDefaultsService(t)
	dir, err := config.GetConfigDir()
	require.NoError(t, err)
	path := filepath.Join(dir, config.ConfigFileName)
	corrupt := []byte(`{"session_defaults": {"program": "keep-me"`)
	require.NoError(t, os.WriteFile(path, corrupt, 0o644))

	_, err = svc.UpsertAlias(context.Background(), connect.NewRequest(&sessionv1.UpsertAliasRequest{
		Alias: &sessionv1.AliasProto{Name: "a"},
	}))
	require.Error(t, err)

	got, rerr := os.ReadFile(path)
	require.NoError(t, rerr)
	assert.Equal(t, corrupt, got, "an unparsable config must never be overwritten with defaults")
}

func TestDefaultsService_should_NotLoseAliases_When_UpsertsRunConcurrently(t *testing.T) {
	svc := newIsolatedDefaultsService(t)
	const n = 20
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := svc.UpsertAlias(context.Background(), connect.NewRequest(&sessionv1.UpsertAliasRequest{
				Alias: &sessionv1.AliasProto{Name: fmt.Sprintf("alias-%d", i)},
			}))
			assert.NoError(t, err)
		}(i)
	}
	wg.Wait()
	assert.Len(t, config.LoadConfig().SessionDefaults.Aliases, n)
}
