package ops

import (
	"context"
	"io/fs"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every flow and script collection is handed over once, with its files.
func TestDiscoverHandsOverFiles(t *testing.T) {
	m := backupTenant(t)
	var mu sync.Mutex
	got := map[string]int{}
	d, err := DiscoverTenant(context.Background(), m.Executer(), "t", DiscoverOptions{OnArtifact: func(pkg, typ, id string, files fs.FS) {
		_, err := fs.Stat(files, "META-INF/MANIFEST.MF")
		mu.Lock()
		defer mu.Unlock()
		assert.NoError(t, err, id)
		got[pkg+"/"+typ+"/"+id]++
	}})
	require.NoError(t, err)
	want := map[string]int{}
	for _, f := range d.IFlows {
		want[f.PackageID+"/Integration/"+f.ID] = 1
	}
	for _, c := range d.ScriptCollections {
		want[c.PackageID+"/ScriptCollection/"+c.ID] = 1
	}
	assert.NotEmpty(t, want)
	assert.Equal(t, want, got)
}
