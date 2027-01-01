package iflow

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// outlineNoise are properties that repeat what the outline says already, or
// name versions of SAP's components.
var outlineNoise = map[string]bool{
	"componentVersion": true, "cmdVariantUri": true, "activityType": true, "subActivityType": true, "ifl:type": true,
	"ComponentNS": true, "ComponentType": true, "ComponentSWCVId": true, "ComponentSWCVName": true, "Vendor": true, "Name": true,
	"TransportProtocolVersion": true, "MessageProtocolVersion": true, "direction": true,
}

// Outline writes a model as short text for an AI model: every adapter,
// process and step with its settings, and how they are connected. The
// drawing, empty settings and component versions are left out, and values of
// settings with a sensitive name are hidden.
func Outline(data []byte) (string, error) {
	m, err := Parse(data)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("Outline of the flow model, without its drawing, empty settings and component versions.\n")
	settings := func(indent string, props map[string]string) {
		for _, k := range slices.Sorted(maps.Keys(props)) {
			v := strings.TrimSpace(props[k])
			if v == "" || outlineNoise[k] {
				continue
			}
			if SensitiveName(k) && !ReferenceName(k) && !strings.HasPrefix(v, "{{") {
				v = "••••"
			}
			fmt.Fprintf(&b, "%s%s: %s\n", indent, k, strings.ReplaceAll(v, "\n", "\n"+indent+"  "))
		}
	}
	title := func(id, name string) string {
		if name = strings.Join(strings.Fields(name), " "); name == "" {
			return id
		}
		return fmt.Sprintf("%q [%s]", name, id)
	}
	if m.Collaboration != nil {
		b.WriteString("\nFlow settings\n")
		settings("  ", m.Collaboration.Props)
		// empty has a meaning: headers of the caller do not reach the flow
		if strings.TrimSpace(m.Collaboration.Props["allowedHeaderList"]) == "" {
			b.WriteString("  allowedHeaderList: none\n")
		}
	}
	pools := map[string]*Element{}
	b.WriteString("\nSystems and adapters\n")
	for _, p := range m.Participants {
		pools[p.ID] = p
		if p.ProcessRef == "" {
			fmt.Fprintf(&b, "- system %s\n", title(p.ID, p.Name))
			settings("    ", p.Props)
		}
	}
	end := func(id string) string {
		if p := pools[id]; p != nil {
			return title(id, p.Name)
		}
		if e := m.Elements[id]; e != nil {
			return title(id, e.Name)
		}
		return id
	}
	for _, a := range m.Adapters {
		fmt.Fprintf(&b, "- %s adapter %s: %s -> %s\n", cmp.Or(a.Props["ComponentType"], a.Kind()), title(a.ID, a.Name), end(a.Source), end(a.Target))
		settings("    ", a.Props)
	}
	next := map[string][]*SequenceFlow{}
	for _, f := range m.Flows {
		next[f.Source] = append(next[f.Source], f)
	}
	children := map[string][]*Element{}
	for _, id := range m.Order {
		if e := m.Elements[id]; e != nil {
			c := e.Container
			if m.Elements[c] == nil || c == id {
				c = ""
			}
			children[c] = append(children[c], e)
		}
	}
	var write func(container, indent string)
	write = func(container, indent string) {
		for _, e := range children[container] {
			conditions := slices.ContainsFunc(next[e.ID], func(f *SequenceFlow) bool { return strings.TrimSpace(f.Condition) != "" })
			kind := e.Kind()
			if e.TriggeredByEvent {
				kind = "exception subprocess"
			}
			fmt.Fprintf(&b, "%s- %s %s", indent, kind, title(e.ID, e.Name))
			for i, f := range next[e.ID] {
				if i > 0 {
					b.WriteString(",")
				}
				fmt.Fprintf(&b, " -> %s", f.Target)
				if c := strings.Join(strings.Fields(f.Condition), " "); c != "" {
					fmt.Fprintf(&b, " [%s] if %s", f.ID, c)
				} else if conditions {
					b.WriteString(" without condition")
				}
			}
			b.WriteString("\n")
			settings(indent+"    ", e.Props)
			write(e.ID, indent+"  ")
		}
	}
	b.WriteString("\nSteps\n")
	write("", "")
	return b.String(), nil
}
