package atomicfile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	require.NoError(t, err)
	return string(b)
}

func onlyFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	assert.ElementsMatch(t, want, got, "no temporary file is left")
}

func TestNewAndReplaced(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.iflw")
	require.NoError(t, WriteFile(p, []byte("one"), 0o640))
	assert.Equal(t, "one", read(t, p))
	require.NoError(t, os.Chmod(p, 0o600))
	require.NoError(t, WriteFile(p, []byte("two"), 0o644))
	assert.Equal(t, "two", read(t, p))
	if runtime.GOOS != "windows" {
		i, err := os.Stat(p)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), i.Mode().Perm(), "the mode is kept")
	}
	onlyFiles(t, dir, "a.iflw")
	assert.Error(t, WriteFile(dir, []byte("x"), 0o644), "a folder is not replaced")
}

func TestLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on Windows")
	}
	dir := t.TempDir()
	shared := filepath.Join(dir, "shared")
	require.NoError(t, os.Mkdir(shared, 0o755))
	model := filepath.Join(shared, "IFlow1.iflw")
	require.NoError(t, os.WriteFile(model, []byte("old"), 0o644))
	flow := filepath.Join(dir, "flow")
	require.NoError(t, os.Mkdir(flow, 0o755))
	link := filepath.Join(flow, "IFlow1.iflw")
	require.NoError(t, os.Symlink(filepath.Join("..", "shared", "IFlow1.iflw"), link))

	require.NoError(t, WriteFile(link, []byte("new"), 0o644))
	li, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, li.Mode()&os.ModeSymlink, "the link stays a link")
	assert.Equal(t, "new", read(t, model), "the shared model is written")
	onlyFiles(t, flow, "IFlow1.iflw")
	onlyFiles(t, shared, "IFlow1.iflw")

	hard := filepath.Join(dir, "hard.iflw")
	require.NoError(t, os.Link(model, hard))
	require.NoError(t, WriteFile(hard, []byte("both"), 0o644))
	assert.Equal(t, "both", read(t, model), "hard links stay one file")

	dangling := filepath.Join(dir, "dangling.iflw")
	require.NoError(t, os.Symlink(filepath.Join(dir, "gone.iflw"), dangling))
	require.NoError(t, WriteFile(dangling, []byte("d"), 0o644))
	assert.Equal(t, "d", read(t, filepath.Join(dir, "gone.iflw")), "written through the link")
}

func TestIsTemp(t *testing.T) {
	assert.True(t, IsTemp(".IFlow1.iflw.tmp-123"))
	assert.True(t, IsTemp(".tmp-probe-1"))
	assert.False(t, IsTemp(".project"))
	assert.False(t, IsTemp("x.tmp-1"))
}
