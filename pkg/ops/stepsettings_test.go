package ops

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cpars-innovation/cpicli/pkg/catalog"
	"github.com/cpars-innovation/cpicli/pkg/iflow"
)

func TestChangeStepSettings(t *testing.T) {
	files, err := NewIFlow(newSpec(t, `{"id":"Call_It","start":{"type":"processdirect","settings":{"address":"/m"}},"parameters":{"Host":"https://a.example.com"},
		"steps":[{"name":"Set","type":"content-modifier","headers":[{"name":"A","type":"constant","value":"1"}]},
		{"name":"Which","type":"router","routes":[{"name":"big","condition":"${header.A} > '5'","steps":[{"name":"Mark","type":"content-modifier","body":"x"}]},{"name":"else","steps":[]}]},
		{"name":"Call","type":"request-reply","receiver":{"type":"http","system":"ERP","settings":{"httpAddressWithoutQuery":"{{Host}}","httpMethod":"GET"}}}]}`), nil)
	require.NoError(t, err)
	model := files["src/main/resources/scenarioflows/integrationflow/Call_It.iflw"]
	m, err := iflow.Parse(model)
	require.NoError(t, err)
	way := ""
	for _, f := range m.Flows {
		if f.Condition != "" {
			way = f.ID
		}
	}
	http := m.Adapters[len(m.Adapters)-1]
	for _, a := range m.Adapters {
		if a.Props["httpMethod"] != "" {
			http = a
		}
	}
	s, err := catalog.ParseSchema("x", []byte(`{"navigationTabs":[{"key":"t","sections":[{"key":"s","rows":[{"key":"httpMethod","label":"Method","comboMetadata":[{"key":"GET"},{"key":"POST"}]},{"key":"httpAddressQuery","label":"Query","isPassword":true}]}]}]}`))
	require.NoError(t, err)
	schemas := map[string]*catalog.ComponentSchema{http.Props["cmdVariantUri"]: s}

	out, changes, err := ChangeStepSettings(model, []iflow.Setting{
		{Step: http.ID, Key: "httpMethod", Value: "POST"},
		{Step: way, Key: "condition", Value: "${header.A} > '7'"},
		{Step: "Set", Key: "headerTable", Value: `[{"Action":"Create","Type":"constant","Value":"a < b & c","Name":"A"},{"Action":"Create","Type":"constant","Value":"2","Name":"B"}]`},
	}, schemas)
	require.NoError(t, err)
	require.Len(t, changes, 3)
	assert.Equal(t, [3]string{"Method", "GET", "POST"}, [3]string{changes[0].Label, changes[0].Before, changes[0].After})
	assert.Equal(t, "Which → big", changes[1].Name)
	assert.NotEmpty(t, changes[1].Owner)
	assert.True(t, changes[2].Table)
	require.Len(t, changes[2].Rows, 2)
	assert.Equal(t, iflow.Cell{Column: "Value", Value: "a < b & c"}, changes[2].Rows[0][2])
	after, err := iflow.Parse(out)
	require.NoError(t, err)
	for _, a := range after.Adapters {
		if a.ID == http.ID {
			assert.Equal(t, "POST", a.Props["httpMethod"])
		}
	}
	d, err := iflow.DiffModels(model, out)
	require.NoError(t, err)
	assert.Empty(t, d.Collaboration)

	for _, c := range []struct{ step, key, value, want string }{
		{http.ID, "httpMethod", "FETCH", `Method of .*"FETCH" is not offered; possible: GET, POST`},
		{http.ID, "httpAddressQuery", "x", "is a secret"},
		{http.ID, "httpAddressWithoutQuery", "https://b.example.com", `parameter \{\{Host\}\}: change the parameter's value`},
		{http.ID, "httpRequestTimeout", "{{New}}", "Externalize"},
		{http.ID, "componentVersion", "9", "cannot be changed"},
		{http.ID, "nope", "9", "has no setting"},
		{"Nobody", "x", "9", "0 steps or adapters"},
		{way, "condition", " ", "cannot be empty"},
		{"Set", "headerTable", "A=1", "JSON array"},
		{"Set", "headerTable", `[{"Nme":"x"}]`, `no column "Nme"`},
	} {
		_, _, err := ChangeStepSettings(model, []iflow.Setting{{Step: c.step, Key: c.key, Value: c.value}}, schemas)
		require.Error(t, err, c.key)
		assert.Regexp(t, c.want, err.Error())
	}
	assert.False(t, strings.Contains(string(model), "POST</value>"), "the input stays as it is")
}
