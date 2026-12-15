package file

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/cpars-innovation/cpicli/pkg/atomicfile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// CopyFile writes through atomicfile: under confinement a target linked
// outside the root is refused and the file there is untouched.
func TestCopyFileConfined(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on Windows")
	}
	base := t.TempDir()
	root := filepath.Join(base, "root")
	require.NoError(t, os.MkdirAll(root, 0o755))
	src, outside := filepath.Join(root, "src.prop"), filepath.Join(base, "theirs.prop")
	require.NoError(t, os.WriteFile(src, []byte("new"), 0o644))
	require.NoError(t, os.WriteFile(outside, []byte("theirs"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "dst.prop")))
	require.NoError(t, atomicfile.Confine(root))
	t.Cleanup(func() { _ = atomicfile.Confine("") })

	assert.ErrorIs(t, CopyFile(src, filepath.Join(root, "dst.prop")), atomicfile.ErrOutside)
	got, _ := os.ReadFile(outside)
	assert.Equal(t, "theirs", string(got))
	require.NoError(t, CopyFile(src, filepath.Join(root, "sub", "copy.prop")))
	got, _ = os.ReadFile(filepath.Join(root, "sub", "copy.prop"))
	assert.Equal(t, "new", string(got))
}
