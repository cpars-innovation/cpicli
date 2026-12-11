package skills

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

// ParseFrontmatter reads the YAML front matter of a SKILL.md, strictly, so
// that every client reads the same keys from it: the first line is
// exactly "---", the front matter ends at the next line that is exactly
// "---" (trailing spaces, tabs or a CR allowed), and no line in between
// starts with "---" or "..." (a line such as "---foo: 1" ends it for some
// parsers and not for others; "..." ends a YAML document). It must be a
// mapping with string keys, without anchors, aliases, merge keys or
// explicit tags (each parser expands those its own way). A BOM is refused
// (the first line is then not "---"), as is a CR that does not end a line
// (it ends a line for YAML, so a second document could hide behind it).
// LF and CRLF are both fine. These are the cpictl gateway's rules too.
//
// The non-specific tag "!" ("version: ! 1") reads exactly like no tag in
// yaml.v3, so it cannot be told apart and is accepted (on both sides).
func ParseFrontmatter(doc []byte) (map[string]any, error) {
	lines := strings.Split(string(doc), "\n")
	if strings.TrimSuffix(lines[0], "\r") != "---" {
		return nil, errors.New(`no front matter: the first line must be "---"`)
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if fence(lines[i]) == "---" {
			end = i
			break
		}
		if strings.HasPrefix(lines[i], "---") || strings.HasPrefix(lines[i], "...") {
			return nil, fmt.Errorf(`front matter line %d starts with "---" or "..." but is not the end line`, i+1)
		}
	}
	if end < 0 {
		return nil, errors.New(`no end of the front matter (a line "---")`)
	}
	body := make([]string, 0, end-1)
	for i, l := range lines[1:end] {
		l = strings.TrimSuffix(l, "\r")
		if strings.Contains(l, "\r") {
			return nil, fmt.Errorf("front matter line %d has a CR that does not end the line", i+2)
		}
		body = append(body, l)
	}
	var node yaml.Node
	dec := yaml.NewDecoder(strings.NewReader(strings.Join(body, "\n")))
	if err := dec.Decode(&node); errors.Is(err, io.EOF) {
		return nil, errors.New("front matter must be a YAML mapping")
	} else if err != nil {
		return nil, fmt.Errorf("front matter is not YAML: %w", err)
	}
	var more yaml.Node
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		return nil, errors.New("front matter must be one YAML document only")
	}
	if len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("front matter must be a YAML mapping")
	}
	if err := plain(node.Content[0]); err != nil {
		return nil, err
	}
	fm := map[string]any{}
	if err := node.Content[0].Decode(&fm); err != nil {
		return nil, fmt.Errorf("front matter: %w", err)
	}
	return fm, nil
}

// fence is a line without trailing spaces, tabs and CR.
func fence(line string) string { return strings.TrimRight(line, " \t\r") }

// plain refuses anchors, aliases, explicit tags, merge keys and keys
// that are not strings anywhere in the tree.
func plain(n *yaml.Node) error {
	if n.Anchor != "" || n.Kind == yaml.AliasNode {
		return errors.New("front matter may not use YAML anchors or aliases")
	}
	if n.Style&yaml.TaggedStyle != 0 {
		return errors.New("front matter may not use explicit YAML tags")
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Value == "<<" || k.Tag == "!!merge" {
				return errors.New("front matter may not use YAML merge keys")
			}
			if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
				return fmt.Errorf("front matter key %q is not a string", k.Value)
			}
		}
	}
	for _, c := range n.Content {
		if err := plain(c); err != nil {
			return err
		}
	}
	return nil
}
