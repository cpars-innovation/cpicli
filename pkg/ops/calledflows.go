package ops

import (
	"net/url"
	"slices"
	"strings"

	"github.com/cpars-innovation/cpicli/pkg/iflow"
)

// CalledFlows tells which flows the receiver channels of a flow's model lead
// to: channel ID -> flow IDs, sorted. Like sends_to it goes by the address;
// params are the values of the flow's {{parameters}}
// (IFlowFacts.AddressParameters). Channels that lead to no flow in the graph
// are left out.
func (g *Graph) CalledFlows(model []byte, params map[string]string) (map[string][]string, error) {
	m, err := iflow.Parse(model)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, a := range m.Adapters {
		if a.Props["direction"] == "Sender" || m.Elements[a.Source] == nil {
			continue
		}
		address := ""
		for _, k := range addressKeys {
			if address = a.Props[k]; address != "" {
				break
			}
		}
		addr, _, ok := resolveAddress(address, params)
		if !ok || addr == "" {
			continue
		}
		var flows []string
		for _, ep := range g.endpointsAt(a.Kind(), addr) {
			for _, i := range g.in[ep] {
				if e := g.Edges[i]; e.Type == EdgeExposes {
					flows = append(flows, strings.TrimPrefix(e.From, NodeIFlow+":"))
				}
			}
		}
		if len(flows) > 0 {
			slices.Sort(flows)
			out[a.ID] = slices.Compact(flows)
		}
	}
	return out, nil
}

// endpointsAt are the senders that a receiver of this adapter with this
// address reaches.
func (g *Graph) endpointsAt(adapter, addr string) []string {
	if slices.Contains(linkedAdapters, adapter) {
		if n, ok := g.Node(NodeEndpoint + ":" + adapter + ":" + addr); ok {
			return []string{n.ID}
		}
		return nil
	}
	u, err := url.Parse(addr)
	if err != nil || u.Host == "" {
		return nil
	}
	var out []string
	for _, n := range g.Nodes {
		prefix := runtimePaths[n.Attrs["adapter"]]
		if n.Type != NodeEndpoint || prefix == "" || n.Attrs["unresolved"] != "" || strings.Trim(n.Name, "/*") == "" {
			continue
		}
		if (served{prefix + strings.Trim(n.Name, "/"), n.ID}).calledBy(u.Path) {
			out = append(out, n.ID)
		}
	}
	return out
}
