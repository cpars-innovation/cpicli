package ops

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeDiscoveryGraph discovers a content folder and writes its graph.
func writeDiscoveryGraph(t *testing.T, content, file string) {
	t.Helper()
	d, err := DiscoverDir(context.Background(), content)
	require.NoError(t, err)
	require.NoError(t, WriteGraph(BuildGraph(d), file))
}

// A team's graph joined to a shared catalogue: a path runs from a local
// flow into a flow only the catalogue has; the local graph wins for the
// nodes it has; the loaded graphs stay unchanged (cpicli#99).
func TestLoadGraphsJoinsExtraGraphs(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(root, "team-a", ".cpi", "graph.json")
	writeDiscoveryGraph(t, sourceRepo(t, root, "team-a", map[string]string{"Orders_In": "Orders"}), local)
	catalogue := filepath.Join(root, "catalogue", "graph.json")
	writeDiscoveryGraph(t, sourceRepo(t, root, "all", map[string]string{"Billing_In": "Billing", "Orders_In": "Orders_Old"}), catalogue)

	g, err := LoadGraphs(local, []string{catalogue})
	require.NoError(t, err)
	path, err := g.Path("Orders_In", "Billing_In", nil, 0)
	require.NoError(t, err)
	assert.True(t, path.Found)
	n, _ := g.Node("iflow:Orders_In")
	assert.Equal(t, "local", n.Attrs[GraphOrigin])
	assert.Equal(t, "Orders", n.Attrs["package"], "the local node wins")
	n, _ = g.Node("iflow:Billing_In")
	assert.Equal(t, catalogue, n.Attrs[GraphOrigin])

	again, err := LoadGraphs(local, []string{catalogue})
	require.NoError(t, err)
	assert.Same(t, g, again, "reused while no file changed")
	plain, err := LoadGraph(local)
	require.NoError(t, err)
	n, _ = plain.Node("iflow:Orders_In")
	assert.Empty(t, n.Attrs[GraphOrigin], "the cached local graph is not changed")
	_, ok := plain.Node("iflow:Billing_In")
	assert.False(t, ok)

	// no local graph yet: the extras alone; a missing extra graph fails
	g, err = LoadGraphs(filepath.Join(root, "none", "graph.json"), []string{catalogue})
	require.NoError(t, err)
	_, ok = g.Node("iflow:Billing_In")
	assert.True(t, ok)
	_, err = LoadGraphs(local, []string{filepath.Join(root, "missing.json")})
	assert.ErrorContains(t, err, "extra graph")
}
