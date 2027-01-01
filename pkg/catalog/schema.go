package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ComponentSchema is what the integration flow editor knows of one version of
// a step or adapter: its settings with type, allowed values, default and the
// condition that shows them. A tenant serves it to a signed-in browser at
// /api/1.0/metadata/<base64 of the cmdVariantUri>?profile=iflmap&bundleType=IntegrationFlow;
// the caller brings the answer, cpictl has no schemas of its own.
type ComponentSchema struct {
	// URI is the cmdVariantUri with its version, a version never changes.
	URI     string         `json:"uri"`
	HelpURL string         `json:"helpUrl,omitempty"`
	Fields  []SettingField `json:"fields"`
}

// SettingField is one setting; Key is the ifl:property key in the model.
type SettingField struct {
	Key     string `json:"key"`
	Label   string `json:"label,omitempty"`
	Tooltip string `json:"tooltip,omitempty"`
	Tab     string `json:"tab,omitempty"`
	Section string `json:"section,omitempty"`
	// Type is string, boolean, integer, reference, table or schedule, else
	// what SAP writes.
	Type           string            `json:"type"`
	Mandatory      bool              `json:"mandatory,omitempty"`
	Externalizable bool              `json:"externalizable,omitempty"`
	Secret         bool              `json:"secret,omitempty"`
	ReadOnly       bool              `json:"readOnly,omitempty"`
	Default        string            `json:"default,omitempty"`
	Options        []SettingOption   `json:"options,omitempty"`
	Pattern        string            `json:"pattern,omitempty"`
	PatternMessage string            `json:"patternMessage,omitempty"`
	When           *SettingCondition `json:"when,omitempty"`
	// Columns are the columns of a table.
	Columns []SettingField `json:"columns,omitempty"`
}

// SettingOption is one allowed value.
type SettingOption struct {
	Value string            `json:"value"`
	Label string            `json:"label,omitempty"`
	When  *SettingCondition `json:"when,omitempty"`
}

// SettingCondition holds when Key's value is one of In, or All / Any / Not.
type SettingCondition struct {
	Key string              `json:"key,omitempty"`
	In  []string            `json:"in,omitempty"`
	All []*SettingCondition `json:"all,omitempty"`
	Any []*SettingCondition `json:"any,omitempty"`
	Not *SettingCondition   `json:"not,omitempty"`
}

// as SAP sends it
type (
	rawCondition struct {
		Type   string          `json:"conditionType"`
		Key    string          `json:"key"`
		Values []string        `json:"valueList"`
		Subs   []*rawCondition `json:"complexSubConditions"`
	}
	rawOption struct {
		Key       string        `json:"key"`
		Label     string        `json:"label"`
		Condition *rawCondition `json:"condition"`
	}
	rawField struct {
		Key            string        `json:"key"`
		Label          string        `json:"label"`
		Tooltip        string        `json:"tooltip"`
		DataType       string        `json:"dataType"`
		Mandatory      bool          `json:"isMandatory"`
		Externalizable bool          `json:"isExternalizable"`
		Password       bool          `json:"isPassword"`
		ReadOnly       bool          `json:"isReadOnly"`
		Default        any           `json:"defaultValue"`
		Options        []rawOption   `json:"comboMetadata"`
		Regex          string        `json:"regexConstraint"`
		Message        string        `json:"message"`
		Condition      *rawCondition `json:"condition"`
		Columns        []rawField    `json:"columnsMetadata"`
		Children       []rawSection  `json:"childSectionTO"`
	}
	rawSection struct {
		Key  string     `json:"key"`
		Rows []rawField `json:"rows"`
	}
)

var settingTypes = map[string]string{"": "string", "xsd:string": "string", "xsd:boolean": "boolean", "xsd:integer": "integer", "xsd:idref": "reference", "isTable": "table", "custom:schedule": "schedule"}

// ParseSchema reads the answer of the editor's endpoint for the component uri.
func ParseSchema(uri string, data []byte) (*ComponentSchema, error) {
	var raw struct {
		HelpURL string `json:"helpUrl"`
		Tabs    *[]struct {
			Key      string       `json:"key"`
			Sections []rawSection `json:"sections"`
		} `json:"navigationTabs"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("not a component's settings as the Web UI gets them: %w", err)
	}
	if raw.Tabs == nil {
		return nil, errors.New("not a component's settings as the Web UI gets them (no navigationTabs)")
	}
	s := &ComponentSchema{URI: uri, HelpURL: raw.HelpURL, Fields: []SettingField{}}
	var walk func(tab string, sections []rawSection) error
	walk = func(tab string, sections []rawSection) error {
		for _, sec := range sections {
			for _, r := range sec.Rows {
				f, err := r.field()
				if err != nil {
					return err
				}
				f.Tab, f.Section = tab, sec.Key
				s.Fields = append(s.Fields, f)
				if err := walk(tab, r.Children); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, t := range *raw.Tabs {
		if err := walk(t.Key, t.Sections); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (r rawField) field() (SettingField, error) {
	f := SettingField{Key: r.Key, Label: r.Label, Tooltip: r.Tooltip, Type: r.DataType, Mandatory: r.Mandatory, Externalizable: r.Externalizable, Secret: r.Password, ReadOnly: r.ReadOnly, Pattern: r.Regex}
	if t, ok := settingTypes[r.DataType]; ok {
		f.Type = t
	}
	if r.Default != nil {
		f.Default = fmt.Sprint(r.Default)
	}
	if r.Regex != "" {
		f.PatternMessage = r.Message
	}
	var err error
	if f.When, err = r.Condition.condition(); err != nil {
		return f, err
	}
	for _, o := range r.Options {
		when, err := o.Condition.condition()
		if err != nil {
			return f, err
		}
		f.Options = append(f.Options, SettingOption{Value: o.Key, Label: o.Label, When: when})
	}
	for _, c := range r.Columns {
		col, err := c.field()
		if err != nil {
			return f, err
		}
		f.Columns = append(f.Columns, col)
	}
	return f, nil
}

func (c *rawCondition) condition() (*SettingCondition, error) {
	if c == nil || c.Type == "" && c.Key == "" && len(c.Subs) == 0 {
		return nil, nil // the editor writes {} for no condition
	}
	subs := make([]*SettingCondition, 0, len(c.Subs))
	for _, s := range c.Subs {
		sub, err := s.condition()
		if err != nil {
			return nil, err
		}
		if sub != nil {
			subs = append(subs, sub)
		}
	}
	switch c.Type {
	case "BasicCondition":
		return &SettingCondition{Key: c.Key, In: c.Values}, nil
	case "AndCondition":
		return &SettingCondition{All: subs}, nil
	case "OrCondition":
		return &SettingCondition{Any: subs}, nil
	case "NotCondition":
		if len(subs) == 1 {
			return &SettingCondition{Not: subs[0]}, nil
		}
		return &SettingCondition{Not: &SettingCondition{All: subs}}, nil
	}
	return nil, fmt.Errorf("unknown kind of condition %q", c.Type)
}

// flags are the two ways SAP writes yes and no, which it mixes.
var flags = map[string]string{"0": "false", "false": "0", "1": "true", "true": "1"}

// Holds reports whether the condition is true for the values of a component
// (a missing one is "").
func (c *SettingCondition) Holds(values map[string]string) bool {
	switch {
	case c == nil:
		return true
	case c.Not != nil:
		return !c.Not.Holds(values)
	case len(c.Any) > 0:
		return slices.ContainsFunc(c.Any, func(s *SettingCondition) bool { return s.Holds(values) })
	case c.Key != "":
		v := values[c.Key]
		return slices.Contains(c.In, v) || flags[v] != "" && slices.Contains(c.In, flags[v])
	}
	return !slices.ContainsFunc(c.All, func(s *SettingCondition) bool { return !s.Holds(values) })
}

// open reports whether the condition depends on a value that is only known at
// runtime or with a parameter.
func (c *SettingCondition) open(values map[string]string) bool {
	if c == nil {
		return false
	}
	return c.Key != "" && dynamic(values[c.Key]) || c.Not.open(values) || slices.ContainsFunc(append(slices.Clone(c.All), c.Any...), func(s *SettingCondition) bool { return s.open(values) })
}

// Field is the field of a setting, nil when the component has none of that
// name. A key can stand in the schema more than once, under conditions that
// exclude each other: then it is the one that applies to values.
func (s *ComponentSchema) Field(key string, values map[string]string) *SettingField {
	var first *SettingField
	all := s.withDefaults(values)
	for i := range s.Fields {
		if f := &s.Fields[i]; f.Key == key {
			if f.When.Holds(all) {
				return f
			}
			if first == nil {
				first = f
			}
		}
	}
	return first
}

// withDefaults adds the defaults of settings that are not given.
func (s *ComponentSchema) withDefaults(values map[string]string) map[string]string {
	all := make(map[string]string, len(values))
	for k, v := range values {
		all[k] = v
	}
	for _, f := range s.Fields {
		if _, ok := all[f.Key]; !ok && f.Default != "" {
			all[f.Key] = f.Default
		}
	}
	return all
}

// SettingProblem says what is wrong with one setting.
type SettingProblem struct {
	Key     string `json:"key"`
	Label   string `json:"label,omitempty"`
	Message string `json:"message"`
}

// dynamic reports a value that is only known at runtime or with its parameter.
func dynamic(v string) bool { return strings.Contains(v, "{{") || strings.Contains(v, "${") }

var reConstraint = regexp.MustCompile(`^Constraint\.isValidRegex\((.*)\)$`)

// Check returns what the editor would not accept in the values of a component:
// a mandatory setting without a value, a value that is not offered, not a
// number, or against its pattern. Settings the editor hides for these values,
// tables and values with a parameter or expression are not judged; a pattern
// Go cannot read is skipped.
func (s *ComponentSchema) Check(values map[string]string) []SettingProblem {
	var out []SettingProblem
	all := s.withDefaults(values)
	for _, f := range s.Fields {
		if f.When.open(all) || !f.When.Holds(all) || f.Type == "table" || f.ReadOnly {
			continue
		}
		say := func(format string, args ...any) {
			out = append(out, SettingProblem{Key: f.Key, Label: f.Label, Message: fmt.Sprintf(format, args...)})
		}
		v := all[f.Key]
		if v == "" {
			if f.Mandatory {
				say("needs a value")
			}
			continue
		}
		if dynamic(v) {
			continue
		}
		if len(f.Options) > 0 {
			if msg := f.offered(v, all); msg != "" {
				say("%s", msg)
			}
			continue
		}
		if f.Type == "integer" {
			if _, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err != nil {
				say("%s is not a whole number", shown(f, v))
				continue
			}
		}
		if f.Type == "boolean" && flags[v] == "" {
			say("%s is neither true nor false", shown(f, v))
			continue
		}
		if p := f.Pattern; p != "" {
			if m := reConstraint.FindStringSubmatch(p); m != nil {
				p = strings.Trim(m[1], `'"`)
			} else if strings.HasPrefix(p, "Constraint.") {
				continue
			}
			if re, err := regexp.Compile(`^(?:` + p + `)$`); err == nil && !re.MatchString(v) {
				say("%s is not accepted%s", shown(f, v), map[bool]string{true: ": " + f.PatternMessage}[f.PatternMessage != ""])
			}
		}
	}
	return out
}

// offered says why v is none of the options that apply, "" when it is one.
func (f *SettingField) offered(v string, values map[string]string) string {
	var now []string
	elsewhere := false
	for _, o := range f.Options {
		switch {
		case o.When.open(values):
			return "" // cannot be said
		case o.When.Holds(values):
			if o.Value == v {
				return ""
			}
			if !slices.Contains(now, o.Value) {
				now = append(now, o.Value)
			}
		case o.Value == v:
			elsewhere = true
		}
	}
	if len(now) == 0 {
		return ""
	}
	more := ""
	if len(now) > 12 {
		now, more = now[:12], ", …"
	}
	if elsewhere {
		return fmt.Sprintf("%s does not go with the other settings; possible: %s%s", shown(*f, v), strings.Join(now, ", "), more)
	}
	return fmt.Sprintf("%s is not offered; possible: %s%s", shown(*f, v), strings.Join(now, ", "), more)
}

// shown is a value for a message: never one of a secret setting.
func shown(f SettingField, v string) string {
	if f.Secret {
		return "the value"
	}
	if r := []rune(v); len(r) > 60 {
		v = string(r[:60]) + "…"
	}
	return strconv.Quote(v)
}
