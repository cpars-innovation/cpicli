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
