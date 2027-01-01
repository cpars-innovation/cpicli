package ops

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cpars-innovation/cpicli/pkg/catalog"
)

func TestCheckFlowSettings(t *testing.T) {
	files, err := NewIFlow(newSpec(t, `{"id":"Call_It","start":{"type":"processdirect","settings":{"address":"/m"}},"parameters":{"Method":"FETCH"},
		"steps":[{"name":"Call","type":"request-reply","receiver":{"type":"http","system":"ERP","settings":{"httpAddressWithoutQuery":"https://erp.example.com","httpMethod":"{{Method}}"}}}]}`), nil)
	require.NoError(t, err)
	model := files["src/main/resources/scenarioflows/integrationflow/Call_It.iflw"]
	uris, err := FlowComponents(model)
	require.NoError(t, err)
	at := -1
	for i, u := range uris {
		if strings.Contains(u, "sap:HTTP/") {
			at = i
		}
	}
	require.GreaterOrEqual(t, at, 0, "%v", uris)
	s, err := catalog.ParseSchema(uris[at], []byte(`{"navigationTabs":[{"key":"t","sections":[{"key":"s","rows":[{"key":"httpMethod","label":"Method","comboMetadata":[{"key":"GET"},{"key":"POST"}]}]}]}]}`))
	require.NoError(t, err)
	schemas := map[string]*catalog.ComponentSchema{uris[at]: s}
	found, err := CheckFlowSettings(model, map[string]string{"Method": "FETCH"}, schemas)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, `"FETCH" is not offered; possible: GET, POST`, found[0].Message)
	assert.Equal(t, "HTTP", strings.TrimPrefix(found[0].Component, "sap:"))
	for _, parameters := range []map[string]string{nil, {"Method": "GET"}} {
		found, err = CheckFlowSettings(model, parameters, schemas)
		require.NoError(t, err)
		assert.Empty(t, found)
	}
}

// The condition of a way or of a repeated step is an element of its own in the
// model: it is not missing among the properties.
func TestCheckFlowSettingsConditions(t *testing.T) {
	prop := func(k, v string) string {
		return "<ifl:property><key>" + k + "</key><value>" + v + "</value></ifl:property>"
	}
	model := []byte(`<bpmn2:definitions xmlns:bpmn2="b" xmlns:ifl="i"><bpmn2:process id="P">
<bpmn2:callActivity id="L" name="Again"><bpmn2:extensionElements>` + prop("cmdVariantUri", "loop") + `</bpmn2:extensionElements><bpmn2:standardLoopCharacteristics id="C" loopMaximum="9"><bpmn2:loopCondition>${property.x} = 1</bpmn2:loopCondition></bpmn2:standardLoopCharacteristics></bpmn2:callActivity>
<bpmn2:callActivity id="O" name="Once"><bpmn2:extensionElements>` + prop("cmdVariantUri", "loop") + `</bpmn2:extensionElements></bpmn2:callActivity>
<bpmn2:sequenceFlow id="W" name="way" sourceRef="L" targetRef="O"><bpmn2:extensionElements>` + prop("cmdVariantUri", "way") + `</bpmn2:extensionElements><bpmn2:conditionExpression>x</bpmn2:conditionExpression></bpmn2:sequenceFlow>
</bpmn2:process></bpmn2:definitions>`)
	schemas := map[string]*catalog.ComponentSchema{}
	for _, uri := range []string{"loop", "way"} {
		s, err := catalog.ParseSchema(uri, []byte(`{"navigationTabs":[{"key":"t","sections":[{"key":"s","rows":[{"key":"expression","label":"Condition Expression","isMandatory":true}]}]}]}`))
		require.NoError(t, err)
		schemas[uri] = s
	}
	found, err := CheckFlowSettings(model, nil, schemas)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, "O", found[0].Element)
}
