package ops

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cpars-innovation/cpicli/pkg/catalog"
	"github.com/cpars-innovation/cpicli/pkg/iflow"
)

// StepChange is a setting before and after ChangeStepSettings.
type StepChange struct {
	// Step is the ID of the step, adapter or, for a condition, the way.
	Step string `json:"step"`
	// Owner is the ID of the router of a way.
	Owner string `json:"owner,omitempty"`
	Name  string `json:"name"`
	Key   string `json:"key"`
	Label string `json:"label"`
	// Before and After are as the model has them, a table as its XML.
	Before string `json:"before"`
	After  string `json:"after"`
	// Rows are those of a table afterwards, else nil.
	Rows  [][]iflow.Cell `json:"rows"`
	Table bool           `json:"table,omitempty"`
}

// ChangeStepSettings changes settings of steps and adapters in a flow model. A
// step is named by its ID, or by its name when only one has it. The value of a
// table, such as the headers of a content modifier, is all its rows as a JSON
// array of objects. The key condition of a router's way is its condition.
// Secrets and what a parameter sets are refused, and with the schemas of the
// components also a value the editor would not accept.
func ChangeStepSettings(model []byte, changes []iflow.Setting, schemas map[string]*catalog.ComponentSchema) ([]byte, []StepChange, error) {
	if len(changes) == 0 {
		return nil, nil, errors.New("no settings given")
	}
	out := []StepChange{}
	for _, c := range changes {
		m, err := iflow.Parse(model)
		if err != nil {
			return nil, nil, err
		}
		if c.Key == iflow.ConditionKey {
			s, err := wayOf(m, c)
			if err != nil {
				return nil, nil, err
			}
			c.Step = s.Step
			if model, err = iflow.SetSettings(model, []iflow.Setting{c}); err != nil {
				return nil, nil, err
			}
			out = append(out, *s)
			continue
		}
		el, err := stepOf(m, c.Step)
		if err != nil {
			return nil, nil, err
		}
		before, there := el.props[c.Key]
		s := StepChange{Step: el.id, Name: el.name, Key: c.Key, Label: c.Key, Before: before}
		schema := schemas[el.props["cmdVariantUri"]]
		var field *catalog.SettingField
		if schema != nil {
			if field = schema.Field(c.Key, el.props); field != nil && field.Label != "" {
				s.Label = field.Label
			}
		}
		_, table := iflow.TableRows(before)
		table = table || field != nil && field.Type == "table"
		switch {
		case iflow.SensitiveName(c.Key) && !iflow.ReferenceName(c.Key) || field != nil && field.Secret:
			return nil, nil, fmt.Errorf("%s of %s is a secret: set it in SAP", s.Label, el.name)
		case field != nil && field.ReadOnly:
			return nil, nil, fmt.Errorf("%s of %s cannot be changed", s.Label, el.name)
		case there && !table && reParameterRef.MatchString(before):
			return nil, nil, fmt.Errorf("%s of %s comes from the parameter %s: change the parameter's value", s.Label, el.name, reParameterRef.FindString(before))
		case !allIn(reParameterRef.FindAllString(c.Value, -1), before):
			return nil, nil, fmt.Errorf("%s of %s: a new parameter has to be made in SAP (Externalize)", s.Label, el.name)
		}
		if table {
			var columns []string
			if field != nil {
				for _, f := range field.Columns {
					columns = append(columns, f.Key)
				}
			}
			if _, done := iflow.TableRows(c.Value); !done {
				if c.Value, err = iflow.TableValue(before, c.Value, columns); err != nil {
					return nil, nil, fmt.Errorf("%s of %s: %w", s.Label, el.name, err)
				}
			}
			s.Table = true
			s.Rows, _ = iflow.TableRows(c.Value)
		}
		// SAP writes yes and no in two ways; the one that is there stays
		if field != nil && field.Type == "boolean" && (before == "0" || before == "1") {
			switch c.Value {
			case "true":
				c.Value = "1"
			case "false":
				c.Value = "0"
			}
		}
		c.Step, s.After = el.id, c.Value
		if model, err = iflow.SetSettings(model, []iflow.Setting{c}); err != nil {
			return nil, nil, err
		}
		if schema != nil {
			values := map[string]string{}
			for k, v := range el.props {
				values[k] = v
			}
			values[c.Key] = c.Value
			for _, p := range schema.Check(values) {
				if p.Key == c.Key {
					return nil, nil, fmt.Errorf("%s of %s: %s", s.Label, el.name, p.Message)
				}
			}
		}
		out = append(out, s)
	}
	return model, out, nil
}

// allIn reports whether a table still uses only parameters it had.
func allIn(refs []string, before string) bool {
	return !slices.ContainsFunc(refs, func(r string) bool { return !strings.Contains(before, r) })
}

func stepOf(m *iflow.Model, step string) (*component, error) {
	var found []component
	for _, c := range components(m) {
		if c.id == step {
			if c.name == "" {
				c.name = c.id
			}
			return &c, nil
		}
		if c.name == step && c.props["cmdVariantUri"] != "" {
			found = append(found, c)
		}
	}
	if len(found) != 1 {
		return nil, fmt.Errorf("the flow has %d steps or adapters %q: use the ID of one", len(found), step)
	}
	return &found[0], nil
}

func wayOf(m *iflow.Model, c iflow.Setting) (*StepChange, error) {
	for _, f := range m.Flows {
		if f.ID != c.Step {
			continue
		}
		if reParameterRef.MatchString(f.Condition) || reParameterRef.MatchString(c.Value) {
			return nil, errors.New("a condition with a parameter has to be changed in SAP")
		}
		name := f.Name
		if r := m.Elements[f.Source]; r != nil {
			name = strings.Trim(r.Name+" → "+f.Name, " →")
		}
		if name == "" {
			name = f.ID
		}
		return &StepChange{Step: f.ID, Owner: f.Source, Name: name, Key: c.Key, Label: "Condition", Before: f.Condition, After: c.Value}, nil
	}
	return nil, fmt.Errorf("the flow has no way %q: use the ID of a router's way", c.Step)
}
