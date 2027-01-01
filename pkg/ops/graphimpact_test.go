package ops

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestChangeImpact(t *testing.T) {
	d := testDiscovery()
	g := BuildGraph(d)
	assert.Equal(t, &Impact{Flows: []ImpactedFlow{
		{"Invoice_Send", "Finance", ImpactCalled, "Billing", ""},
		{"Orders_In", "Sales", ImpactCaller, "Billing", ""},
		{"Orders_In", "Sales", ImpactCopy, "Billing", "logging.groovy"},
	}}, ChangeImpact(d, g, map[string][]string{"Billing": {"src/main/resources/script/logging.groovy"}}))
	// flows of the change itself are not listed, unknown ones are named
	assert.Equal(t, &Impact{Flows: []ImpactedFlow{{"Invoice_Send", "Finance", ImpactCalled, "Billing", ""}}, Unknown: []string{"Z"}},
		ChangeImpact(d, g, map[string][]string{"Billing": {"logging.groovy"}, "Orders_In": nil, "Z": nil}))
	assert.Equal(t, &Impact{Flows: []ImpactedFlow{}}, ChangeImpact(d, g, map[string][]string{"A": {"none.groovy"}}))
}

func TestChangeImpactOfMappingsAndCollections(t *testing.T) {
	d := testDiscovery()
	d.IFlows[0].Mappings = []MappingRef{{Name: "order.xsl", Kind: "xslt", Hash: "m1"}}
	d.IFlows[3].Mappings = []MappingRef{{Name: "copy.xsl", Kind: "xslt", Hash: "m1"}, {Artifact: "MM_Order"}}
	d.ScriptCollections = []ScriptCollectionFacts{{ID: "Shared"}}
	d.IFlows[2].CollectionScripts = []CollectionScriptRef{{Collection: "Shared", Script: "log.groovy"}}
	d.IFlows[4].CollectionScripts = []CollectionScriptRef{{Collection: "Shared", Script: "other.groovy"}}
	g := BuildGraph(d)
	assert.Equal(t, &Impact{Flows: []ImpactedFlow{{"A", "Other", ImpactCopy, "Orders_In", "order.xsl"}, {"Billing", "Finance", ImpactCalled, "Orders_In", ""}}},
		ChangeImpact(d, g, map[string][]string{"Orders_In": {"src/main/resources/mapping/order.xsl"}}))
	assert.Equal(t, &Impact{Flows: []ImpactedFlow{{"Invoice_Send", "Finance", ImpactUser, "Shared", "log.groovy"}}},
		ChangeImpact(d, g, map[string][]string{"Shared": {"src/main/resources/script/log.groovy"}}))
}
