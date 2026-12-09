package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sourceRepo writes a repository <root>/<name> with .git and the flows of
// packages/<pkg>/<id>; the Billing flows are started through ProcessDirect
// /billing/in, which the Orders flows call.
func sourceRepo(t *testing.T, root, name string, flows map[string]string) string {
	t.Helper()
	repo := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0o755))
	for id, pkg := range flows {
		files := testIFlowFiles(id)
		if strings.HasPrefix(id, "Billing") {
			model := files["src/main/resources/scenarioflows/integrationflow/"+id+".iflw"]
			model = strings.ReplaceAll(model, "<value>HTTPS</value>", "<value>ProcessDirect</value>")
			model = strings.ReplaceAll(model, "cname::sap:HTTPS/direction::Sender", "cname::sap:ProcessDirect/direction::Sender")
			model = strings.ReplaceAll(model, "/orders/in", "/billing/in")
			files["src/main/resources/scenarioflows/integrationflow/"+id+".iflw"] = model
		}
		writeFlow(t, filepath.Join(repo, "packages", pkg, id), files)
	}
	return filepath.Join(repo, "packages")
}

func TestDiscoverDirs(t *testing.T) {
	root := t.TempDir()
	a := sourceRepo(t, root, "team-a", map[string]string{"Orders_In": "Orders"})
	b := sourceRepo(t, root, "team-b", map[string]string{"Billing_In": "Billing"})

	// labels from the arguments, else the repository's folder name
	srcs := ParseDirSources([]string{"sales=" + a, b})
	assert.Equal(t, []DirSource{{Label: "sales", Dir: a}, {Label: "team-b", Dir: b}}, srcs)
	assert.Equal(t, []DirSource{{Dir: a}}, ParseDirSources([]string{a}), "one folder: no source")

	d, err := DiscoverDirs(context.Background(), srcs, false)
	require.NoError(t, err)
	assert.Equal(t, 2, d.Summary.IFlows)
	for _, p := range d.Packages {
		assert.Equal(t, map[string]string{"Orders": "sales", "Billing": "team-b"}[p.ID], p.Source, p.ID)
	}
	g := BuildGraph(d)
	n, _ := g.Node("iflow:Orders_In")
	assert.Equal(t, "sales", n.Attrs["source"])
	path, err := g.Path("Orders_In", "Billing_In", nil, 0)
	require.NoError(t, err)
	assert.True(t, path.Found, "a sends_to edge across sources")
	res, err := g.SearchIn("", []string{NodeIFlow}, []string{"team-b"}, 10)
	require.NoError(t, err)
	require.Len(t, res.Matches, 1)
	assert.Equal(t, "iflow:Billing_In", res.Matches[0].ID)

	// an ID in two sources
	c := sourceRepo(t, root, "team-c", map[string]string{"Orders_In": "Orders"})
	srcs = ParseDirSources([]string{a, c})
	_, err = DiscoverDirs(context.Background(), srcs, false)
	assert.ErrorContains(t, err, "iflow Orders_In (team-a, team-c), package Orders (team-a, team-c)")
	d, err = DiscoverDirs(context.Background(), srcs, true)
	require.NoError(t, err)
	g = BuildGraph(d)
	for _, id := range []string{"iflow:team-a/Orders_In", "iflow:team-c/Orders_In", "package:team-a/Orders", "package:team-c/Orders"} {
		_, ok := g.Node(id)
		assert.True(t, ok, id)
	}
	_, ok := g.Node("iflow:Orders_In")
	assert.False(t, ok)
	sub, err := g.Neighbors("package:team-c/Orders", NeighborOptions{Direction: "out"})
	require.NoError(t, err)
	require.Len(t, sub.Edges, 1)
	assert.Equal(t, "iflow:team-c/Orders_In", sub.Edges[0].To)

	// labels
	_, err = DiscoverDirs(context.Background(), []DirSource{{Label: "x", Dir: a}, {Label: "x", Dir: b}}, false)
	assert.ErrorContains(t, err, "given twice")
	_, err = DiscoverDirs(context.Background(), []DirSource{{Label: "../x", Dir: a}}, false)
	assert.ErrorContains(t, err, "source label")
	assert.Equal(t, "my_repo", labelOf("my repo"))
}
