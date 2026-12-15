package scripttest

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/cpars-innovation/cpicli/pkg/atomicfile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Under cpictl mcp's confinement, a build folder linked outside the root
// gets no plan file: the run stops before Gradle.
func TestRunPlanConfined(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on Windows")
	}
	base := t.TempDir()
	root, outside := filepath.Join(base, "root"), filepath.Join(base, "outside")
	require.NoError(t, os.MkdirAll(root, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "build")))
	require.NoError(t, atomicfile.Confine(root))
	t.Cleanup(func() { _ = atomicfile.Confine("") })

	_, err := runPlan(context.Background(), nil, CaseOptions{Project: root})
	assert.ErrorIs(t, err, atomicfile.ErrOutside)
	assert.NoDirExists(t, filepath.Join(outside, "cpictl"))
}
