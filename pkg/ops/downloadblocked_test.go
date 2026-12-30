package ops

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/cpars-innovation/cpicli/pkg/httpclnt"
	"github.com/cpars-innovation/cpicli/pkg/pdaddress"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// SAP blocks the artifact download (SAP Note 3869706): content comes from
// the package export, one export per package, and equals the download.
func TestDownloadBlocked(t *testing.T) {
	files := map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\nBundle-SymbolicName: A\n", "metainfo.prop": "description=orders in\n"}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	art := func(typ string) *cpitest.Artifact {
		return &cpitest.Artifact{Type: typ, Package: "P", DesignVersion: "1.0.2", ModifiedAt: at, Zip: zipOf(t, files)}
	}
	arts := map[string]*cpitest.Artifact{"A": art("Integration"), "B": art("Integration"), "S": art("ScriptCollection"), "R": art("Integration")}
	arts["R"].Restricted = true
	m := cpitest.NewTenant(t, arts)
	m.Packages = []cpitest.Package{{ID: "P", Name: "P", Version: "1.0.0", ShortText: "p"}}
	m.DownloadBlocked = true
	exe := m.Executer()

	for id, typ := range map[string]string{"A": "Integration", "B": "Integration", "S": "ScriptCollection"} {
		dir := t.TempDir()
		_, err := DownloadArtifactToDir(exe, typ, id, "active", dir, true)
		require.NoError(t, err, id)
		assert.FileExists(t, dir+"/META-INF/MANIFEST.MF")
		b := readFile(t, dir+"/metainfo.prop")
		assert.Equal(t, "description=orders in\n", b)
	}
	exports := 0
	for _, r := range m.Requests() {
		if r == "GET /api/v1/IntegrationPackages('P')/$value" {
			exports++
		}
	}
	assert.Equal(t, 1, exports)

	_, err := cpi.DownloadArtifact(exe, "Integration", "R", "active")
	require.ErrorContains(t, err, "SAP Note 3869706")
	assert.ErrorContains(t, err, "restricted content")
	assert.Equal(t, http.StatusForbidden, httpclnt.StatusCode(err))
	_, err = cpi.DownloadArtifact(exe, "Integration", "A", "1.0.1")
	assert.Error(t, err)
}

func TestProcessDirectAddressesWhenBlocked(t *testing.T) {
	model := `<?xml version="1.0" encoding="UTF-8"?><bpmn2:definitions xmlns:bpmn2="http://www.omg.org/spec/BPMN/20100524/MODEL" xmlns:ifl="http:///com.sap.ifl.model/Ifl.xsd"><bpmn2:collaboration><bpmn2:messageFlow id="M"><bpmn2:extensionElements><ifl:property><key>ComponentType</key><value>ProcessDirect</value></ifl:property><ifl:property><key>direction</key><value>Sender</value></ifl:property><ifl:property><key>address</key><value>/sd/in</value></ifl:property></bpmn2:extensionElements></bpmn2:messageFlow></bpmn2:collaboration></bpmn2:definitions>`
	m := cpitest.NewTenant(t, map[string]*cpitest.Artifact{"A": {Type: "Integration", Package: "P", DesignVersion: "1.0.0",
		Zip: zipOf(t, map[string]string{"src/main/resources/scenarioflows/integrationflow/A.iflw": model})}})
	m.Packages = []cpitest.Package{{ID: "P", Name: "P", Version: "1.0.0", ShortText: "p"}}
	m.DownloadBlocked = true
	exe := m.Executer()
	got, err := pdaddress.Reader(func(ctx context.Context, path string) ([]byte, error) {
		resp, err := exe.WithContext(ctx).Exec(http.MethodGet, path, http.NoBody, map[string]string{"Accept": "application/json"})
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			_, err = exe.LogError(resp, "fetch")
			return nil, err
		}
		return exe.ReadRespBody(resp)
	})(context.Background(), "A")
	require.NoError(t, err)
	assert.Equal(t, []string{"/sd/in"}, got)
}
