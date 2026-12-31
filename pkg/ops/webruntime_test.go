package ops

import (
	"context"
	"testing"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/cpars-innovation/cpicli/pkg/versioning"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetFlowStatus(t *testing.T) {
	mock := cpitest.NewTenant(t, map[string]*cpitest.Artifact{
		"A": {Type: "Integration", EndpointURL: "https://rt.example/http/a", Runtime: &cpitest.Runtime{Version: "1.0.2", Status: "STARTED", DeployedOn: t0}},
		"B": {Type: "Integration", ErrorInfo: "No component found for scheme x", Runtime: &cpitest.Runtime{Version: "1", Status: "ERROR"}},
		"C": {Type: "Integration"},
	})
	exe := mock.Executer()
	_, err := SetLogLevel(exe, LogLevelRequest{ArtifactID: "A", Level: "TRACE"})
	require.NoError(t, err)

	a, err := GetFlowStatus(exe, "A")
	require.NoError(t, err)
	assert.Equal(t, []any{true, "STARTED", "1.0.2", "INFO", ""}, []any{a.Deployed, a.Status, a.Version, a.LogLevel, a.Incomplete})
	assert.Equal(t, []string{"https://rt.example/http/a"}, a.Endpoints)
	assert.True(t, t0.Equal(*a.DeployedOn))
	assert.NotNil(t, a.TraceUntil)

	b, err := GetFlowStatus(exe, "B")
	require.NoError(t, err)
	assert.Equal(t, "No component found for scheme x", b.Error)
	assert.Nil(t, b.TraceUntil)

	c, err := GetFlowStatus(exe, "C")
	require.NoError(t, err)
	assert.False(t, c.Deployed)
}

func TestWebTenant(t *testing.T) {
	mock := cpitest.NewTenant(t, map[string]*cpitest.Artifact{
		"A": {Type: "Integration", Runtime: &cpitest.Runtime{Version: "1", Status: "STARTED"}, UndeployAfter: 2},
		"D": {Type: "Integration", DesignVersion: "Active", AfterDeploy: []*cpitest.Runtime{{Version: "1.0.1", Status: "STARTED", DeployedOn: t0}}},
	})
	tenant := NewWebTenant(mock.Executer())
	res := Undeploy(context.Background(), tenant, []Artifact{{ID: "A"}}, fastOpts())
	assert.Equal(t, StatusUndeployed, res[0].Status, res[0].Error)
	assert.Equal(t, 1, mock.Count("POST /Operations/com.sap.it.nm.commands.deploy.DeleteContentCommand"))
	assert.Equal(t, 0, mock.Count("DELETE /api/v1/IntegrationRuntimeArtifacts('A')"))

	opts := fastOpts()
	opts.AllowDraft, opts.Versioning = true, versioning.Keep
	res = Deploy(context.Background(), tenant, []Artifact{{ID: "D", Type: "Integration"}}, opts)
	assert.Equal(t, StatusDeployed, res[0].Status, res[0].Error)
	assert.Equal(t, 1, mock.Artifacts["D"].Deploys)
}
