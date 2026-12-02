package ops

import (
	"os"
	"strings"

	"github.com/cpars-innovation/cpicli/internal/output"
	"gopkg.in/yaml.v3"
)

// Text is a value that is not secret, such as a credential's description:
// given inline (`description: ERP technical user`) or, so that the vault
// stays its source, read like a secret from an environment variable or a
// file (`description: {env: CPI_DESC_ERP_USER}`; Azure Key Vault keeps it
// as a tag of the secret, docs/vault.md).
type Text struct {
	Value string `yaml:"-"`
	Env   string `yaml:"env,omitempty"`
	File  string `yaml:"file,omitempty"`
}

// TextOf returns an inline Text.
func TextOf(s string) *Text { return &Text{Value: s} }

// UnmarshalYAML takes a plain string or {env: VAR} / {file: path}.
func (t *Text) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return n.Decode(&t.Value)
	}
	var src struct {
		Env  string `yaml:"env"`
		File string `yaml:"file"`
	}
	if n.Kind != yaml.MappingNode {
		return output.Usagef("line %d: give a text or {env: VAR} / {file: path}", n.Line)
	}
	// unknown keys are refused, as everywhere in the file
	for i := 0; i+1 < len(n.Content); i += 2 {
		if k := n.Content[i].Value; k != "env" && k != "file" {
			return output.Usagef("line %d: unknown key %q (env or file)", n.Content[i].Line, k)
		}
	}
	if err := n.Decode(&src); err != nil {
		return err
	}
	if (src.Env == "") == (src.File == "") {
		return output.Usagef("line %d: give exactly one of env and file", n.Line)
	}
	t.Env, t.File = src.Env, src.File
	return nil
}

// MarshalYAML writes the inline text, or the source.
func (t Text) MarshalYAML() (any, error) {
	switch {
	case t.Env != "":
		return map[string]string{"env": t.Env}, nil
	case t.File != "":
		return map[string]string{"file": t.File}, nil
	}
	return t.Value, nil
}

// Resolve returns the text; a variable or file that is missing is an error
// (the run stops before anything is written, as for secrets). Surrounding
// whitespace is removed.
func (t *Text) Resolve(what string) (string, error) {
	switch {
	case t.Env != "":
		v, ok := os.LookupEnv(t.Env)
		if !ok {
			return "", output.Usagef("%s: environment variable %s is not set", what, t.Env)
		}
		return strings.TrimSpace(v), nil
	case t.File != "":
		b, err := os.ReadFile(t.File)
		if err != nil {
			return "", output.Usagef("%s: %v", what, err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	return t.Value, nil
}
