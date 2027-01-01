package iflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTables(t *testing.T) {
	a := `<row><cell id='Name'>A</cell><cell id='Default'></cell><cell id='Value'>1 &lt; 2</cell></row>`
	assert.Empty(t, propertyChanges(map[string]string{"headerTable": a}, map[string]string{"headerTable": `<row><cell id="Value">1 &lt; 2</cell><cell id="Name">A</cell></row>`}))
	assert.Len(t, propertyChanges(map[string]string{"headerTable": a}, map[string]string{"headerTable": `<row><cell id="Value">1</cell><cell id="Name">A</cell></row>`}), 1)

	v, err := TableValue(a, `[{"Name":"B","Value":"x & y"}]`, nil)
	require.NoError(t, err)
	assert.Equal(t, `<row><cell id='Name'>B</cell><cell id='Default'></cell><cell id='Value'>x &amp; y</cell></row>`, v)
	v, err = TableValue("", `[{"Name":"B"}]`, []string{"Name", "Value"})
	require.NoError(t, err)
	assert.Equal(t, `<row><cell id='Name'>B</cell><cell id='Value'></cell></row>`, v)
	_, ok := TableRows("plain")
	assert.False(t, ok)
}
