package file

import (
	"archive/zip"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A temporary file left by a write that was cut off is not packed (it
// would be uploaded to the tenant); dotfiles of the content are.
func TestZipDirSkipsTemporaryFiles(t *testing.T) {
	src := t.TempDir()
	flows := filepath.Join(src, "src", "main", "resources", "scenarioflows", "integrationflow")
	require.NoError(t, os.MkdirAll(flows, 0o755))
	for name, data := range map[string]string{
		".project": "p",
		"src/main/resources/scenarioflows/integrationflow/IFlow1.iflw":          "m",
		"src/main/resources/scenarioflows/integrationflow/.IFlow1.iflw.tmp-123": "cut",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(src, filepath.FromSlash(name)), []byte(data), 0o644))
	}
	dst := filepath.Join(t.TempDir(), "a.zip")
	require.NoError(t, ZipDir(src, dst, false))
	r, err := zip.OpenReader(dst)
	require.NoError(t, err)
	defer r.Close()
	var files []string
	for _, f := range r.File {
		if !f.FileInfo().IsDir() {
			files = append(files, f.Name)
		}
	}
	sort.Strings(files)
	assert.Equal(t, []string{".project", "src/main/resources/scenarioflows/integrationflow/IFlow1.iflw"}, files)
}
