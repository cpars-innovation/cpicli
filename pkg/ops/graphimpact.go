package ops

import (
	"cmp"
	"path"
	"slices"
)

// Why a flow is touched by a change of another one.
const (
	ImpactCaller = "caller"      // it sends messages to the changed flow
	ImpactCalled = "called"      // the changed flow sends messages to it
	ImpactCopy   = "same_script" // it has its own copy of a changed script, XSLT or message mapping
	ImpactUser   = "uses"        // it calls a script of the changed script collection
)

// ImpactedFlow is a flow that is not part of a change but connected to it.
type ImpactedFlow struct {
	ID      string `json:"id"`
	Package string `json:"package"`
	Why     string `json:"why"`
	// Of is the changed flow or script collection it is connected to, Script
	// the changed file.
	Of     string `json:"of"`
	Script string `json:"script,omitempty"`
}

// Impact is what a change of flows can touch besides them.
type Impact struct {
	Flows []ImpactedFlow `json:"flows"`
	// Unknown are changed flows the graph does not have: nothing can be said
	// about them.
	Unknown []string `json:"unknown,omitempty"`
}

// ChangeImpact says which other flows a change can touch: who calls a changed
// flow, whom it calls, who has a copy of a changed script or mapping, and who
// uses a changed script of a collection. changes maps the IDs of flows and
// script collections to the names of the changed files. g is the graph of d.
func ChangeImpact(d *Discovery, g *Graph, changes map[string][]string) *Impact {
	out := &Impact{Flows: []ImpactedFlow{}}
	facts := map[string]IFlowFacts{}
	for _, f := range d.IFlows {
		facts[f.ID] = f
	}
	seen := map[ImpactedFlow]bool{}
	add := func(id, why, of, script string) {
		f, ok := facts[id]
		if _, changed := changes[id]; !ok || changed {
			return
		}
		if i := (ImpactedFlow{id, f.PackageID, why, of, script}); !seen[i] {
			seen[i] = true
			out.Flows = append(out.Flows, i)
		}
	}
	for id, files := range changes {
		f, ok := facts[id]
		if !ok && slices.ContainsFunc(d.ScriptCollections, func(c ScriptCollectionFacts) bool { return c.ID == id }) {
			for _, other := range d.IFlows {
				for _, s := range other.CollectionScripts {
					if s.Collection == id && slices.ContainsFunc(files, func(name string) bool { return path.Base(name) == s.Script }) {
						add(other.ID, ImpactUser, id, s.Script)
					}
				}
			}
			continue
		}
		if !ok {
			out.Unknown = append(out.Unknown, id)
			continue
		}
		node := NodeIFlow + ":" + id
		for _, e := range g.Edges {
			if e.Type != EdgeSendsTo {
				continue
			}
			from, _ := g.Node(e.From)
			to, _ := g.Node(e.To)
			if e.To == node {
				add(cutType(from), ImpactCaller, id, "")
			}
			if e.From == node {
				add(cutType(to), ImpactCalled, id, "")
			}
		}
		for _, name := range files {
			name = path.Base(name)
			for _, m := range f.Mappings {
				for _, other := range d.IFlows {
					if m.Name == name && m.Hash != "" && slices.ContainsFunc(other.Mappings, func(o MappingRef) bool { return o.Hash == m.Hash }) {
						add(other.ID, ImpactCopy, id, name)
					}
				}
			}
			i := slices.IndexFunc(f.Scripts, func(s ScriptFacts) bool { return s.Name == name })
			if i < 0 {
				continue
			}
			for _, other := range d.IFlows {
				if slices.ContainsFunc(other.Scripts, func(s ScriptFacts) bool { return s.Hash == f.Scripts[i].Hash }) {
					add(other.ID, ImpactCopy, id, name)
				}
			}
		}
	}
	slices.Sort(out.Unknown)
	slices.SortFunc(out.Flows, func(a, b ImpactedFlow) int {
		return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Why, b.Why), cmp.Compare(a.Of, b.Of), cmp.Compare(a.Script, b.Script))
	})
	return out
}

func cutType(n GraphNode) string {
	if len(n.ID) > len(n.Type) {
		return n.ID[len(n.Type)+1:]
	}
	return ""
}
