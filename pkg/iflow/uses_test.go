package iflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUses(t *testing.T) {
	prop := func(k, v string) string { return "<property><key>" + k + "</key><value>" + v + "</value></property>" }
	step := func(id, name, props string) string {
		return `<callActivity id="` + id + `" name="` + name + `"><extensionElements>` + props + `</extensionElements></callActivity>`
	}
	model := `<definitions><collaboration id="C">
<messageFlow id="M1" name="HTTP"><extensionElements>` + prop("ComponentType", "HTTP") + prop("credentialName", "{{Login}}") + prop("privateKeyAlias", "") + `</extensionElements></messageFlow>
<messageFlow id="M2" name="Out"><extensionElements>` + prop("ComponentType", "JMS") + prop("QueueName_outbound", "Q.Orders") + `</extensionElements></messageFlow>
<messageFlow id="M3" name="DB"><extensionElements>` + prop("ComponentType", "JDBC") + prop("alias", "ERP_DB") + `</extensionElements></messageFlow>
</collaboration><process id="P">` +
		step("S1", "Keep it", prop("storageName", "Orders")) +
		step("S2", "Sign", prop("privateKeyAlias", "${header.key}")) +
		step("S3", "Number", prop("headerTable", "&lt;row&gt;&lt;cell id='Name'&gt;no&lt;/cell&gt;&lt;cell id='Type'&gt;nrc&lt;/cell&gt;&lt;cell id='Value'&gt;INVOICE&lt;/cell&gt;&lt;/row&gt;&lt;row&gt;&lt;cell id='Name'&gt;x&lt;/cell&gt;&lt;cell id='Type'&gt;constant&lt;/cell&gt;&lt;cell id='Value'&gt;y&lt;/cell&gt;&lt;/row&gt;")) +
		step("S4", "Remember", prop("variable", "&lt;row&gt;&lt;cell&gt;lastRun&lt;/cell&gt;&lt;cell&gt;&lt;/cell&gt;&lt;cell&gt;constant&lt;/cell&gt;&lt;cell&gt;one&lt;/cell&gt;&lt;cell&gt;local&lt;/cell&gt;&lt;/row&gt;")) +
		step("S5", "Shared", prop("scriptBundleId", "Common")+prop("script", "log.groovy")) +
		step("S6", "Map", prop("mappingpath", "p://dir/Orders_MM")) +
		step("S7", "Ask", prop("credentialName", "{{Unset}}")) +
		step("S8", "Map partner", prop("mappinguri", "pd:{{Partner}}:Order_Map:Binary")) +
		step("S9", "Route", prop("mappinguri", "pd:${property.pid}:Routing:Binary")) +
		`</process></definitions>`
	uses, err := Uses([]byte(model), map[string]string{"Login": "ERP_User", "Partner": "ACME"}, map[string]string{
		"a.groovy": `service.getUserCredential("ERP_User"); map.getKey("not a key")`,
		"b.groovy": `ITApiFactory.getService(KeystoreService.class, null).getKey('signer'); s.getUserCredential("x_${env}")`,
		"c.groovy": `PartnerDirectoryService pd; pd.getParameter("Limits", "ACME", String.class); pd.getParameter("Stage", pid, String.class); other = "pd:ACME:Order_Map:Binary"`,
	})
	require.NoError(t, err)
	assert.Equal(t, []Use{
		{Kind: UseCredential, Name: "ERP_User", Parameter: "Login", Where: []string{"HTTP", "a.groovy"}},
		{Kind: UseCredential, Name: "{{Unset}}", Parameter: "Unset", AtRuntime: true, Where: []string{"Ask"}},
		{Kind: UseDataStore, Name: "Orders", Where: []string{"Keep it"}},
		{Kind: UseJDBC, Name: "ERP_DB", Where: []string{"DB (JDBC)"}},
		{Kind: UseKey, Name: "${header.key}", AtRuntime: true, Where: []string{"Sign"}},
		{Kind: UseKey, Name: "signer", Where: []string{"b.groovy"}},
		{Kind: UseMapping, Name: "Orders_MM", Where: []string{"Map"}},
		{Kind: UseNumberRange, Name: "INVOICE", Where: []string{"Number"}},
		{Kind: UsePD, Name: "${property.pid}:Routing", AtRuntime: true, Entry: "Routing", Where: []string{"Route"}},
		{Kind: UsePD, Name: ":Stage", AtRuntime: true, Entry: "Stage", Where: []string{"c.groovy"}},
		{Kind: UsePD, Name: "ACME:Limits", Entry: "Limits", Where: []string{"c.groovy"}},
		{Kind: UsePD, Name: "ACME:Order_Map", Parameter: "Partner", Entry: "Order_Map", Where: []string{"Map partner", "c.groovy"}},
		{Kind: UseQueue, Name: "Q.Orders", Where: []string{"Out (JMS)"}},
		{Kind: UseCollection, Name: "Common", Where: []string{"Shared"}},
		{Kind: UseVariable, Name: "lastRun", Where: []string{"Remember"}},
	}, uses)
	_, err = Uses([]byte("<a>"), nil, nil)
	assert.Error(t, err)
}
