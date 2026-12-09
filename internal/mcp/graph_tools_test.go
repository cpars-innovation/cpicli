package mcp

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/cpars-innovation/cpicli/pkg/ops"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Extra graphs given at start are read from outside --root and joined to
// the local graph; the file argument of a tool stays confined (cpicli#99).
func TestGraphToolsExtraGraphs(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "team-a")
	require.NoError(t, ops.WriteGraph(ops.BuildGraph(&ops.Discovery{IFlows: []ops.IFlowFacts{
		{ID: "Orders_In", Receivers: []ops.Trigger{{Adapter: "ProcessDirect", Address: "/billing/in"}}},
	}}), filepath.Join(root, ".cpi", "graph.json")))
	catalogue := filepath.Join(dir, "catalogue", "graph.json")
	require.NoError(t, ops.WriteGraph(ops.BuildGraph(&ops.Discovery{IFlows: []ops.IFlowFacts{
		{ID: "Billing_In", Triggers: []ops.Trigger{{Adapter: "ProcessDirect", Address: "/billing/in"}}},
	}}), catalogue))
	cfg := Config{Root: root, ExtraGraphs: []string{catalogue}}

	res, err := callTool(t, toolByName(t, cfg, "graph_path"), map[string]any{"from": "Orders_In", "to": "Billing_In"})
	require.NoError(t, err)
	assert.True(t, res.(*ops.GraphPathResult).Found)
	res, err = callTool(t, toolByName(t, cfg, "graph_search"), map[string]any{"query": "Billing_In"})
	require.NoError(t, err)
	m := res.(*ops.GraphSearchResult).Matches
	require.NotEmpty(t, m)
	assert.Equal(t, catalogue, m[0].Attrs[ops.GraphOrigin], "the result says where the node came from")

	// without the extra graph the catalogue flow is unknown
	_, err = callTool(t, toolByName(t, Config{Root: root}, "graph_path"), map[string]any{"from": "Orders_In", "to": "Billing_In"})
	assert.Error(t, err)
	// a tool argument cannot name a file outside the root, also not the extra graph
	_, err = callTool(t, toolByName(t, cfg, "graph_search"), map[string]any{"file": catalogue})
	assert.ErrorContains(t, err, "outside")
}

// With ResolveGraphs (graph URLs on the gateway, cpicli#104) the extra
// graphs are resolved on every graph tool call, so a refreshed graph is
// used without restarting the server, named as the resolver says.
func TestGraphToolsResolveGraphs(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "team-a")
	require.NoError(t, ops.WriteGraph(ops.BuildGraph(&ops.Discovery{IFlows: []ops.IFlowFacts{{ID: "Orders_In"}}}),
		filepath.Join(root, ".cpi", "graph.json")))
	v1, v2 := filepath.Join(dir, "v1.json"), filepath.Join(dir, "v2.json")
	require.NoError(t, ops.WriteGraph(ops.BuildGraph(&ops.Discovery{IFlows: []ops.IFlowFacts{{ID: "Billing_In"}}}), v1))
	require.NoError(t, ops.WriteGraph(ops.BuildGraph(&ops.Discovery{IFlows: []ops.IFlowFacts{{ID: "Billing_V2"}}}), v2))
	calls := 0
	current := v1
	const url = "https://gw.example.com/catalog/graph.json"
	cfg := Config{Root: root, ResolveGraphs: func(context.Context) []ops.ExtraGraph {
		calls++
		return []ops.ExtraGraph{{Name: url, Path: current}}
	}}
	search := toolByName(t, cfg, "graph_search")

	res, err := callTool(t, search, map[string]any{"query": "Billing"})
	require.NoError(t, err)
	m := res.(*ops.GraphSearchResult).Matches
	require.NotEmpty(t, m)
	assert.Equal(t, "iflow:Billing_In", m[0].ID)
	assert.Equal(t, url, m[0].Attrs[ops.GraphOrigin])

	current = v2
	res, err = callTool(t, search, map[string]any{"query": "Billing"})
	require.NoError(t, err)
	m = res.(*ops.GraphSearchResult).Matches
	require.NotEmpty(t, m)
	assert.Equal(t, "iflow:Billing_V2", m[0].ID)
	assert.Equal(t, 2, calls)
}
