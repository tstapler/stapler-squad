package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/tymux"
)

func TestCompareTymuxSnapshot_FailsOnlyWhenTheDaemonIsLost(t *testing.T) {
	t.Parallel()
	before := tymux.SessionSnapshot{Running: true, DaemonPID: 10, Sessions: []tymux.SessionRef{{ID: "1"}}}
	data, err := json.Marshal(before)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "before.json")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	cmd := &cobra.Command{}
	cmd.SetOut(io.Discard)
	cmd.SetContext(context.Background())
	compare := func(after tymux.SessionSnapshot) error {
		return compareTymuxSnapshot(cmd, path, func(context.Context) (tymux.SessionSnapshot, error) { return after, nil })
	}

	assert.NoError(t, compare(tymux.SessionSnapshot{Running: true, DaemonPID: 10}), "a finished session is not a failed restart")
	assert.Error(t, compare(tymux.SessionSnapshot{Running: true, DaemonPID: 11}))
	assert.Error(t, compare(tymux.SessionSnapshot{}))
}
