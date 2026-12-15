package ops

import (
	"os"
	"reflect"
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
// empty ("description:" with nothing: give text, or "" to clear) or carries
// a YAML anchor or alias, and any key given as an alias. Which variables secrets read is checked on the
// decoded file (checkSharedSources), not here.
func checkDescriptions(data []byte) error {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil // the strict decode reports it
	}
	var found error
	seen := map[*yaml.Node]bool{}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		if n == nil || seen[n] || found != nil {
			return
		}
		seen[n] = true
		if n.Kind == yaml.AliasNode {
			walk(n.Alias)
			return
		}
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				k, v := n.Content[i], n.Content[i+1]
				if k.Kind == yaml.AliasNode {
					// "*k :" would hide which field it sets from this check
					found = output.Usagef("line %d: a key cannot be a YAML alias", k.Line)
					return
				}
				// a key is plain text (or the merge key "<<"): a tagged or
				// typed key (!!binary ZGVzY3JpcHRpb24=) decodes to a field
				// name this check would not see
				if k.Kind != yaml.ScalarNode || !plainKey(k) {
					found = output.Usagef("line %d: a key is plain text, without a YAML tag", k.Line)
					return
				}
				if k.Value == "description" {
					switch {
					case v.Kind == yaml.AliasNode || v.Anchor != "":
						found = output.Usagef("line %d: a description takes no YAML anchor or alias", k.Line)
					case v.Kind == yaml.ScalarNode && v.ShortTag() == "!!null":
						found = output.Usagef("line %d: description has no value: give text, or \"\" to clear it", k.Line)
					case v.Kind == yaml.MappingNode:
						for _, c := range v.Content {
							if c.Kind == yaml.AliasNode || c.Anchor != "" {
								found = output.Usagef("line %d: a description takes no YAML anchor or alias", c.Line)
							}
						}
					}
					continue
				}
				walk(k)
				walk(v)
			}
			return
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(&root)
	return found
}

// plainKey reports whether a mapping key is the text it reads: a string
// with no explicit tag other than !!str, or the merge key.
func plainKey(k *yaml.Node) bool {
	switch k.ShortTag() {
	case "!!str":
		return k.Tag == "" || k.Tag == "!!str" || k.Tag == "tag:yaml.org,2002:str"
	case "!!merge":
		return k.Value == "<<" && k.Style&yaml.TaggedStyle == 0
	}
	return false
}

var (
	secretSourceType = reflect.TypeFor[SecretSource]()
	textType         = reflect.TypeFor[Text]()
)

// checkSharedSources refuses a description variable that a secret of the
// file also reads. It runs on the decoded file, so it sees exactly what
// will be read, however the YAML spells it (aliases, merge keys, aliased
// keys: cpicli#94), and every secret field of every section, also of
// sections added later.
func checkSharedSources(f *CredentialsFile) error {
	secretEnv := map[string]bool{}
	var descs []*Text
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		case reflect.Struct:
			switch v.Type() {
			case secretSourceType:
				if env := v.Interface().(SecretSource).Env; env != "" {
					secretEnv[strings.ToUpper(env)] = true // Windows reads variables in any case
				}
				return
			case textType:
				t := v.Interface().(Text)
				descs = append(descs, &t)
				return
			}
			for i := 0; i < v.NumField(); i++ {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(f))
	for _, d := range descs {
		if d.Env != "" && secretEnv[strings.ToUpper(d.Env)] {
			return output.Usagef("a description reads %s, which a secret of the file reads too", d.Env)
		}
	}
	return nil
}
