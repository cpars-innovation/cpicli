package ops

import (
	"os"
	"regexp"
	"strings"

	"github.com/cpars-innovation/cpicli/internal/output"
	"gopkg.in/yaml.v3"
)

// Text is a value that is not secret, such as a credential's description:
// given inline (`description: ERP technical user`) or, so that the vault
// stays its source, from an environment variable named CPI_DESC_*
// (`description: {env: CPI_DESC_USER_ERP_USER}`; Azure Key Vault keeps it
// as a tag of the secret, docs/vault.md). The CPI tenant shows the
// description to everyone who sees the credential, and cpictl returns it
// unmasked, so a description source can never name a secret: only
// CPI_DESC_* variables that no secret of the file reads, and no files
// (cpicli#94).
type Text struct {
	Value string `yaml:"-"`
	Env   string `yaml:"env,omitempty"`
}

// reDescriptionEnv is the only kind of variable a description is read from.
var reDescriptionEnv = regexp.MustCompile(`^CPI_DESC_[A-Z0-9_]+$`)

// TextOf returns an inline Text.
func TextOf(s string) *Text { return &Text{Value: s} }

// UnmarshalYAML takes a string or {env: CPI_DESC_...}.
func (t *Text) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.ShortTag() != "!!str" {
			return output.Usagef("line %d: a description is text; quote %q", n.Line, n.Value)
		}
		t.Value = n.Value
		return nil
	case yaml.MappingNode:
		if len(n.Content) != 2 || n.Content[0].Value != "env" || n.Content[1].Kind != yaml.ScalarNode {
			return output.Usagef("line %d: a description is text or {env: CPI_DESC_...}", n.Line)
		}
		if env := n.Content[1].Value; !reDescriptionEnv.MatchString(env) {
			return output.Usagef("line %d: a description is read only from a CPI_DESC_* variable, not %s: "+
				"the tenant shows it to everyone, so it must never be a secret", n.Line, env)
		}
		t.Env = n.Content[1].Value
		return nil
	}
	return output.Usagef("line %d: a description is text or {env: CPI_DESC_...}", n.Line)
}

// MarshalYAML writes the inline text, or the source.
func (t Text) MarshalYAML() (any, error) {
	if t.Env != "" {
		return map[string]string{"env": t.Env}, nil
	}
	return t.Value, nil
}

// Resolve returns the text without surrounding whitespace; a variable that
// is not set is an error (the run stops before anything is written, as for
// secrets). Set but empty clears the description.
func (t *Text) Resolve(what string) (string, error) {
	if t.Env == "" {
		return strings.TrimSpace(t.Value), nil
	}
	if !reDescriptionEnv.MatchString(t.Env) {
		return "", output.Usagef("%s: a description is read only from a CPI_DESC_* variable, not %s", what, t.Env)
	}
	v, ok := os.LookupEnv(t.Env)
	if !ok {
		return "", output.Usagef("%s: environment variable %s is not set", what, t.Env)
	}
	return strings.TrimSpace(v), nil
}

// checkDescriptions refuses, in a credentials file, a description that is
// empty ("description:" with nothing: give text, or "" to clear) and a
// description variable that a secret of the file also reads.
func checkDescriptions(data []byte) error {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil // the strict decode reports it
	}
	secretEnv := map[string]bool{}
	type desc struct {
		env   string
		line  int
		alias bool
	}
	var descs []desc
	var walk func(n *yaml.Node)
	seen := map[*yaml.Node]bool{}
	walk = func(n *yaml.Node) {
		if n == nil || seen[n] {
			return
		}
		seen[n] = true
		if n.Kind == yaml.AliasNode {
			walk(n.Alias) // a secret given by an alias still counts
			return
		}
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				k, v := n.Content[i], n.Content[i+1]
				switch {
				case k.Value == "description" && (v.Kind == yaml.AliasNode || v.Anchor != ""):
					// an alias could reuse a secret's source
					descs = append(descs, desc{line: k.Line, alias: true})
					continue
				case k.Value == "description" && v.Kind == yaml.ScalarNode && v.ShortTag() == "!!null":
					descs = append(descs, desc{line: k.Line})
				case k.Value == "description" && v.Kind == yaml.MappingNode:
					for j := 0; j+1 < len(v.Content); j += 2 {
						e := v.Content[j+1]
						descs = append(descs, desc{env: e.Value, line: e.Line, alias: e.Kind == yaml.AliasNode || e.Anchor != ""})
					}
					continue
				case k.Value == "env":
					// a scalar alias names the variable too (cpicli#94)
					e := v
					if e.Kind == yaml.AliasNode && e.Alias != nil {
						e = e.Alias
					}
					if e.Kind == yaml.ScalarNode {
						secretEnv[e.Value] = true
					}
				}
				walk(v)
			}
			return
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(&root)
	for _, d := range descs {
		if d.alias {
			return output.Usagef("line %d: a description takes no YAML anchor or alias", d.line)
		}
		if d.env == "" {
			return output.Usagef("line %d: description has no value: give text, or \"\" to clear it", d.line)
		}
		if secretEnv[d.env] {
			return output.Usagef("line %d: description reads %s, which a secret of the file reads too", d.line, d.env)
		}
	}
	return nil
}
