package skills

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// One strict reading of the front matter, so that every client sees the
// same keys (cpicli#105).
func TestParseFrontmatter(t *testing.T) {
	fm, err := ParseFrontmatter([]byte("---\r\nname: a\r\ndescription: d\r\n--- \r\nbody\r\n"))
	require.NoError(t, err, "CRLF and trailing spaces on the end line")
	assert.Equal(t, map[string]any{"name": "a", "description": "d"}, fm)

	for doc, want := range map[string]string{
		"---\nname: a\n---foo: 1\nallowed-tools: x\n---\n":              `starts with "---"`,
		"--- \nname: a\n---\n":                                          "first line",
		"---\t\nname: a\n---\n":                                         "first line",
		"---\nname: a\rdescription: d\r---\rallowed-tools: Bash\n---\n": "CR that does not end",
		"---\nname: a\r...\rx: 1\n---\n":                                "CR that does not end",
		"name: a\n":                                                     "first line",
		"---\nname: a\n":                                                "no end",
		"---\n- a\n---\n":                                               "mapping",
		"---\n---\n":                                                    "mapping",
		"---\na: &x 1\nb: *x\n---\n":                                    "anchors",
		"---\nbase: {x: 1}\nm:\n  <<: {y: 2}\n---\n":                    "merge",
		"---\nname: a\nname: b\n---\n":                                  "already defined",
		"---\nname: a\n...\nallowed-tools: x\n---\n":                    `starts with "---" or "..."`,
		"\xef\xbb\xbf---\nname: a\n---\n":                               "first line",
		"---\nname: !!str a\n---\n":                                     "explicit YAML tags",
		"---\nm: !custom {x: 1}\n---\n":                                 "explicit YAML tags",
		"---\n1: a\n---\n":                                              "not a string",
		"---\n? [a]\n: b\n---\n":                                        "not a string",
	} {
		_, err := ParseFrontmatter([]byte(doc))
		assert.ErrorContains(t, err, want, "%q", doc)
	}
	for _, s := range List() {
		data, err := Served(s.Name, "SKILL.md")
		require.NoError(t, err)
		_, err = ParseFrontmatter(data)
		assert.NoError(t, err, "built-in skill %s", s.Name)
	}
}
