package ops

import (
	"testing"

	"github.com/cpars-innovation/cpicli/pkg/iflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFlowPatterns(t *testing.T) {
	flow := func(id, in, to string, scripts int) IFlowFacts {
		return IFlowFacts{ID: id, Triggers: []Trigger{{Adapter: in}}, Receivers: []Trigger{{Adapter: to}, {Adapter: to}}, Steps: map[string]int{"GroovyScript": scripts}}
	}
	got := FlowPatterns([]IFlowFacts{flow("A", "HTTPS", "HTTP", 1), flow("B", "HTTPS", "HTTP", 9), flow("C", "HTTPS", "HTTP", 2), flow("D", "SFTP", "HTTP", 1), {ID: "E"}, {ID: "F"}})
	assert.Equal(t, []FlowPattern{{Senders: []string{"HTTPS"}, Receivers: []string{"HTTP"}, Typical: "C", Flows: []string{"A", "B", "C"}}}, got)
}

func TestTemplateFromIFlow(t *testing.T) {
	files, err := demoFlow(t)("Orders_Route")
	require.NoError(t, err)
	before := files["src/main/resources/scenarioflows/integrationflow/Orders_Route.iflw"]
	notes, err := TemplateFromIFlow(files, "/template/orders")
	require.NoError(t, err)
	assert.Contains(t, notes, "HTTP: credentialName")
	assert.Contains(t, notes, "parameter ERP_URL")
	after := files["src/main/resources/scenarioflows/integrationflow/Orders_Route.iflw"]
	assert.NotContains(t, string(after), "ERP_User")
	assert.Contains(t, string(after), "<value>/template/orders</value>")
	assert.Equal(t, "TEMPLATE", PropertyValues(files["src/main/resources/parameters.prop"])["ERP_URL"])
	// only adapters change
	d, err := iflow.DiffModels(before, after)
	require.NoError(t, err)
	for _, e := range d.Elements {
		assert.Equal(t, "messageFlow", e.Type)
	}
}

func TestScriptAddresses(t *testing.T) {
	got := ScriptAddresses(map[string][]byte{
		"src/main/resources/script/a.groovy": []byte(`def u = "https://erp.example.com/x"; u = 'HTTPS://ERP.example.com/y'; ns = "http://www.w3.org/2001/XMLSchema"`),
		"src/main/resources/mapping/m.xsl":   []byte(`xmlns:x="http://sap.com/xi"`),
	})
	assert.Equal(t, []string{"a.groovy: erp.example.com"}, got)
}
