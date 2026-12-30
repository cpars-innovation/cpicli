package ops

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/cpars-innovation/cpicli/pkg/httpclnt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recorder struct {
	mu    sync.Mutex
	paths []string
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.paths = append(r.paths, req.URL.Path)
	r.mu.Unlock()
	return http.DefaultTransport.RoundTrip(req)
}

func TestBackupContentOnly(t *testing.T) {
	m := cpitest.NewTenant(t, map[string]*cpitest.Artifact{"F": {Type: "Integration", Package: "P", DesignVersion: "1.0.0", Runtime: &cpitest.Runtime{Version: "1.0.0", Status: "STARTED"},
		Parameters: map[string]string{"Host": "a"}, Zip: zipOf(t, map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\nBundle-SymbolicName: F\n"})}})
	m.Packages = []cpitest.Package{{ID: "P", Name: "P", Version: "1.0.0", ShortText: "p"}}
	rec := &recorder{}
	host, port := m.HostPort()
	exe := httpclnt.NewWithOptions(httpclnt.Options{Host: host, Port: port, Scheme: "http", BasicUserID: "u", BasicPassword: "p", HTTPClient: &http.Client{Transport: rec}})
	ctx := context.Background()
	res, err := CreateBackup(ctx, exe, "mytenant", BackupOptions{Output: filepath.Join(t.TempDir(), "b.tar.gz"), ContentOnly: true})
	require.NoError(t, err)
	assert.True(t, res.Manifest.Complete, "%v", res.Manifest.Warnings)
	for _, p := range rec.paths {
		assert.True(t, strings.HasPrefix(p, "/api/v1/IntegrationPackages") || strings.Contains(p, "DesigntimeArtifacts("), "read %s", p)
	}
	v, err := VerifyBackup(res.File)
	require.NoError(t, err)
	assert.True(t, v.OK, "%v", v.Problems)

	// against a full index: what was not read is not "added"
	_, idx, err := ReadBackup(res.File)
	require.NoError(t, err)
	assert.True(t, idx.ContentOnly)
	full, _, err := BuildTenantIndex(ctx, m.Executer(), "mytenant", BackupOptions{})
	require.NoError(t, err)
	require.NotEmpty(t, full.Runtime)
	assert.Empty(t, DiffBackupIndexes(idx, full))
	assert.Empty(t, DiffBackupIndexes(full, idx))

	// a restore finds nothing to do and nothing to fail on
	r, err := RestoreBackup(ctx, m.Executer(), res.File, RestoreOptions{})
	require.NoError(t, err)
	assert.Zero(t, r.Counts[RestoreFailed])
}
