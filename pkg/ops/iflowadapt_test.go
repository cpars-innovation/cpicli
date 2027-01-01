package ops

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCopyAndAdaptIFlowFiles(t *testing.T) {
	source, err := demoFlow(t)("Orders_Route")
	require.NoError(t, err)
	before := string(source["src/main/resources/parameters.prop"])
	files, res, err := CopyIFlowFiles(source, IFlowCopyOptions{ID: "Copy", Name: "My copy", Addresses: []string{"/copy"}})
	require.NoError(t, err)
	assert.Equal(t, "Orders_Route", res.SourceID)
	model := "src/main/resources/scenarioflows/integrationflow/Copy.iflw"
	require.Contains(t, files, model)
	require.NoError(t, AdaptIFlow(files, IFlowChanges{Parameters: map[string]string{"ERP_URL": "https://new.example.com"}, Settings: []SettingChange{{Step: "MessageFlow_R0", Key: "credentialName", Value: "A & B"}}}))
	assert.Contains(t, string(files[model]), "<value>A &amp; B</value>")
	assert.Equal(t, before, string(source["src/main/resources/parameters.prop"]), "the source stays")

	fsys := fstest.MapFS{}
	for p, data := range files {
		fsys[p] = &fstest.MapFile{Data: data}
	}
	list, err := FlowParameters(fsys)
	require.NoError(t, err)
	var found bool
	for _, p := range list {
		if p.Name == "ERP_URL" {
			found = true
			assert.Equal(t, "https://new.example.com", p.Value)
			require.NotEmpty(t, p.Uses)
			assert.Equal(t, "httpAddressWithoutQuery", p.Uses[0].Key)
		}
	}
	assert.True(t, found)

	for _, c := range []struct {
		change IFlowChanges
		want   string
	}{{IFlowChanges{Parameters: map[string]string{"X": "y"}}, `no parameter "X"`},
		{IFlowChanges{Files: []NewFile{{Name: "x.groovy"}}}, "no script or stylesheet"},
		{IFlowChanges{Settings: []SettingChange{{Step: "MessageFlow_R0", Key: "cmdVariantUri"}}}, "cannot be changed"},
		{IFlowChanges{Settings: []SettingChange{{Step: "MessageFlow_R0", Key: "pass"}}}, `no setting "pass"`},
		{IFlowChanges{Settings: []SettingChange{{Step: "nobody", Key: "x"}}}, "0 steps"}} {
		assert.ErrorContains(t, AdaptIFlow(files, c.change), c.want)
	}
}
