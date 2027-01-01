package ops

import (
	"cmp"
	"slices"
	"strings"

	"github.com/cpars-innovation/cpicli/pkg/catalog"
	"github.com/cpars-innovation/cpicli/pkg/iflow"
)

// FlowSettingProblem is a setting of a step or adapter the tenant's editor
// would not accept.
type FlowSettingProblem struct {
	Element string `json:"element"`
	// Name is the step's name; an adapter has the name of the system it
	// connects, or its own.
	Name      string `json:"name"`
	Component string `json:"component"`
	catalog.SettingProblem
}

// component is a step, adapter or route of a model.
type component struct {
	id, name string
	props    map[string]string
	// condition: a way of a router, or a step that is repeated
	condition bool
}

func components(m *iflow.Model) []component {
	var out []component
	for _, id := range m.Order {
		out = append(out, component{id, m.Elements[id].Name, m.Elements[id].Props, m.Elements[id].Loop})
	}
	for _, a := range m.Adapters {
		out = append(out, component{a.ID, a.Name, a.Props, false})
	}
	for _, f := range m.Flows {
		out = append(out, component{f.ID, f.Name, f.Props, true})
	}
	return out
}

// FlowComponents are the steps and adapters (cmdVariantUri) a model uses.
func FlowComponents(model []byte) ([]string, error) {
	m, err := iflow.Parse(model)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, c := range components(m) {
		if uri := c.props["cmdVariantUri"]; uri != "" && !slices.Contains(out, uri) {
			out = append(out, uri)
		}
	}
	slices.Sort(out)
	return out, nil
}

// CheckFlowSettings checks the settings in a model against the schemas of its
// components, by cmdVariantUri; one without a schema is not judged. {{names}}
// get their value from parameters, and stay open without one.
func CheckFlowSettings(model []byte, parameters map[string]string, schemas map[string]*catalog.ComponentSchema) ([]FlowSettingProblem, error) {
	m, err := iflow.Parse(model)
	if err != nil {
		return nil, err
	}
	out := []FlowSettingProblem{}
	for _, c := range components(m) {
		s := schemas[c.props["cmdVariantUri"]]
		if s == nil {
			continue
		}
		values := make(map[string]string, len(c.props))
		for k, v := range c.props {
			values[k] = reParameterRef.ReplaceAllStringFunc(v, func(ref string) string {
				if known := parameters[strings.Trim(ref, "{}")]; known != "" {
					return known
				}
				return ref
			})
		}
		_, kind := iflow.Variant(c.props["cmdVariantUri"])
		for _, p := range s.Check(values) {
			// its condition is not among the properties
			if _, there := c.props[p.Key]; c.condition && !there {
				continue
			}
			out = append(out, FlowSettingProblem{Element: c.id, Name: cmp.Or(c.name, c.id), Component: kind, SettingProblem: p})
		}
	}
	return out, nil
}
