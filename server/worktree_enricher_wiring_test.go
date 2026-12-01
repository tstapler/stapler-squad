package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/repopath"
)

// BuildRuntimeDeps calls installWorktreeEnricher before LoadInstances; it must
// register the enricher that instance loading consults and the shutdown hook must stop it.
func TestInstallWorktreeEnricher_RegistersAndStops(t *testing.T) {
	t.Cleanup(func() { repopath.SetWorktreeEnricher(nil) })
	e := installWorktreeEnricher(context.Background(), repopath.WorktreeEnricherConfig{})
	require.Same(t, e, repopath.ActiveWorktreeEnricher())
	repopath.StopWorktreeEnricher()
	require.Nil(t, repopath.ActiveWorktreeEnricher())
}
