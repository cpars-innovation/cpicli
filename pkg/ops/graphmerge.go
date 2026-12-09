package ops

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// GraphOrigin is the node attribute naming the graph a node comes from when
// extra graphs are joined to the local one: "local" or the extra graph's
// file.
const GraphOrigin = "graph"

var mergedGraphs struct {
	sync.Mutex
	key string
	g   *Graph
}

// LoadGraphs reads the local graph and extra graphs (read-only, e.g. a shared
// catalogue that a pipeline builds from every team's repository, cpicli#99)
// and joins them into one: the local graph wins for the nodes it has, the
// extra graphs add the others and their edges, in the order given. Every
// node then says where it came from (attribute "graph"), and a path can run
// from a local flow into the catalogue. Without extras it is LoadGraph. A
// missing local graph is left out when there are extras; a missing extra
// graph is an error.
func LoadGraphs(local string, extras []string) (*Graph, error) {
	named := make([]ExtraGraph, len(extras))
	for i, f := range extras {
		named[i] = ExtraGraph{Name: f, Path: f}
	}
	return LoadNamedGraphs(local, named)
}

// ExtraGraph is an extra graph's file and the name its nodes carry (the
// file, or the URL of a graph fetched from the gateway, cpicli#104).
type ExtraGraph struct {
	Name, Path string
}

// LoadNamedGraphs is LoadGraphs with a name per extra graph.
func LoadNamedGraphs(local string, extras []ExtraGraph) (*Graph, error) {
	if len(extras) == 0 {
		return LoadGraph(local)
	}
	var parts []*Graph
	var names []string
	if g, err := LoadGraph(local); err == nil {
		parts, names = append(parts, g), append(names, "local")
	} else if _, statErr := os.Stat(local); !os.IsNotExist(statErr) {
		return nil, err
	}
	for _, x := range extras {
		if _, err := os.Stat(x.Path); err != nil {
			return nil, fmt.Errorf("extra graph %s: %w", x.Name, err)
		}
		g, err := LoadGraph(x.Path)
		if err != nil {
			return nil, fmt.Errorf("extra graph %s: %w", x.Name, err)
		}
		parts, names = append(parts, g), append(names, x.Name)
	}
	// the loaded graphs are cached and shared: merge into a new one, and
	// reuse it while none of them changed
	var b strings.Builder
	b.WriteString(strings.Join(names, "\x00"))
	for _, g := range parts {
		fmt.Fprintf(&b, "|%p", g) // LoadGraph returns a new graph when its file changed
	}
	key := b.String()
	mergedGraphs.Lock()
	defer mergedGraphs.Unlock()
	if mergedGraphs.key == key {
		return mergedGraphs.g, nil
	}
	g := MergeGraphs(parts, names)
	mergedGraphs.key, mergedGraphs.g = key, g
	return g, nil
}

// MergeGraphs joins graphs: the first graph that has a node wins, and every
// node gets the attribute "graph" with the name of the graph it came from.
// Edges of every graph are kept once. The inputs are not changed.
func MergeGraphs(graphs []*Graph, names []string) *Graph {
	out := &Graph{}
	var sources []string
	seenNode := map[string]bool{}
	seenEdge := map[string]bool{}
	for i, g := range graphs {
		name := names[i]
		sources = append(sources, name+": "+g.Source)
		if g.GeneratedAt.After(out.GeneratedAt) {
			out.GeneratedAt = g.GeneratedAt
		}
		for _, n := range g.Nodes {
			if seenNode[n.ID] {
				continue
			}
			seenNode[n.ID] = true
			n.Attrs = maps.Clone(n.Attrs)
			if n.Attrs == nil {
				n.Attrs = map[string]string{}
			}
			n.Attrs[GraphOrigin] = name
			out.Nodes = append(out.Nodes, n)
		}
		for _, e := range g.Edges {
			k := e.From + "\x00" + e.Type + "\x00" + e.To + "\x00" + e.Version + "\x00" + e.Via
			if seenEdge[k] {
				continue
			}
			seenEdge[k] = true
			out.Edges = append(out.Edges, e)
		}
	}
	out.Source = strings.Join(sources, "; ")
	sort.Slice(out.Nodes, func(i, j int) bool { return out.Nodes[i].ID < out.Nodes[j].ID })
	out.buildIndex()
	return out
}

// AbsPaths makes the paths absolute (relative to the working directory),
// so that extra graphs given at start do not depend on a later directory.
func AbsPaths(paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		out = append(out, abs)
	}
	return out, nil
}
