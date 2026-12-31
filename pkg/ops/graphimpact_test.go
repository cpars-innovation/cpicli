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
