package ops

import (
	"testing"

	"github.com/cpars-innovation/cpicli/pkg/iflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCalledFlows(t *testing.T) {
	to := func(name, adapter, key, address string) iflow.StepSpec {
		return iflow.StepSpec{Name: name, Type: "request-reply", Receiver: &iflow.AdapterSpec{Type: adapter, System: name, Settings: map[string]string{key: address}}}
	}
	b, err := iflow.Build(iflow.FlowSpec{Start: iflow.AdapterSpec{Type: "processdirect", System: "Caller", Settings: map[string]string{"address": "/billing/in"}}, Steps: []iflow.StepSpec{
		to("Billing", "processdirect", "address", "{{Target}}"),
		to("Unknown", "processdirect", "address", "{{Missing}}"),
		to("Nobody", "processdirect", "address", "/nobody"),
		to("Own", "http", "httpAddressWithoutQuery", "https://runtime.example.com/http/orders/in"),
		to("ERP", "http", "httpAddressWithoutQuery", "https://erp.example.com/orders/in"),
	}}, nil)
	require.NoError(t, err)
	m, err := iflow.Parse(b.Model)
	require.NoError(t, err)
	systems := map[string]string{}
	for _, p := range m.Participants {
		systems[p.ID] = p.Name
	}
	d := testDiscovery()
	got, err := BuildGraph(d).CalledFlows(b.Model, map[string]string{"Target": "/billing/in"})
	require.NoError(t, err)
	named := map[string][]string{}
	for id, flows := range got {
		for _, a := range m.Adapters {
			if a.ID == id {
				named[systems[a.Target]] = flows
			}
		}
	}
	assert.Equal(t, map[string][]string{"Billing": {"Billing"}, "Own": {"Orders_In"}}, named)

	_, err = BuildGraph(d).CalledFlows([]byte("<a><b"), nil)
	assert.Error(t, err)
}
