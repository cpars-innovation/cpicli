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
	assert.ErrorContains(t, WriteFile(dangling, []byte("d"), 0o644), "a link to nothing")
	assert.NoFileExists(t, filepath.Join(dir, "gone.iflw"))
}

func TestIsTemp(t *testing.T) {
	assert.True(t, IsTemp(".IFlow1.iflw.tmp-123"))
	assert.True(t, IsTemp(".tmp-probe-1"))
	assert.False(t, IsTemp(".project"))
	assert.False(t, IsTemp("x.tmp-1"))
}

// Under Confine a link inside the folder cannot lead a write outside it.
func TestConfine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on Windows")
	}
	base := t.TempDir()
	root, outside := filepath.Join(base, "root"), filepath.Join(base, "outside.iflw")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "flow"), 0o755))
	require.NoError(t, os.WriteFile(outside, []byte("theirs"), 0o644))
	link := filepath.Join(root, "flow", "IFlow1.iflw")
	require.NoError(t, os.Symlink(outside, link))
	inner := filepath.Join(root, "flow", "own.iflw")
	require.NoError(t, os.WriteFile(inner, []byte("own"), 0o644))
	require.NoError(t, os.Symlink(inner, filepath.Join(root, "flow", "alias.iflw")))
	require.NoError(t, os.Symlink(base, filepath.Join(root, "up")))

	require.NoError(t, Confine(root))
	t.Cleanup(func() { _ = Confine("") })
	assert.ErrorIs(t, WriteFile(link, []byte("x"), 0o644), ErrOutside)
	assert.Equal(t, "theirs", read(t, outside), "the outside file is untouched")
	assert.ErrorIs(t, WriteFile(filepath.Join(root, "up", "new.iflw"), []byte("x"), 0o644), ErrOutside, "a new file through a linked folder")
	assert.ErrorIs(t, WriteFile(filepath.Join(base, "x.iflw"), []byte("x"), 0o644), ErrOutside, "outside the folder")
	assert.ErrorIs(t, WriteFile(filepath.Join(root, "..", "x.iflw"), []byte("x"), 0o644), ErrOutside, "a path out of the folder (lint.yaml: ../..)")
	scratch, err := MkdirTemp(base, "cpictl-compare-*")
	require.NoError(t, err)
	require.NoError(t, WriteFile(filepath.Join(scratch, "x.iflw"), []byte("x"), 0o644), "cpictl's own scratch folder")
	other := filepath.Join(base, "cpictl-compare-unregistered")
	require.NoError(t, os.Mkdir(other, 0o755))
	assert.ErrorIs(t, WriteFile(filepath.Join(other, "x.iflw"), []byte("x"), 0o644), ErrOutside, "a folder that only looks like one")
	require.NoError(t, WriteFile(filepath.Join(root, "flow", "alias.iflw"), []byte("new"), 0o644), "a link inside the folder")
	assert.Equal(t, "new", read(t, inner))
	require.NoError(t, WriteFile(filepath.Join(root, "flow", "fresh.iflw"), []byte("f"), 0o644))

	require.NoError(t, Confine(""))
	require.NoError(t, WriteFile(link, []byte("x"), 0o644), "not confined")
}

// A new file gets perm less the umask, as with os.WriteFile.
func TestNewFileUmask(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no umask")
	}
	dir := t.TempDir()
	want := filepath.Join(dir, "want")
	require.NoError(t, os.WriteFile(want, nil, 0o666))
	got := filepath.Join(dir, "got")
	require.NoError(t, WriteFile(got, nil, 0o666))
	wi, err := os.Stat(want)
	require.NoError(t, err)
	gi, err := os.Stat(got)
	require.NoError(t, err)
	assert.Equal(t, wi.Mode().Perm(), gi.Mode().Perm())
}

// The path is resolved as given: a ".." after a link leaves the link's
// target, and the file is written (and checked) there.
func TestDotDotAfterLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on Windows")
	}
	base := t.TempDir()
	root := filepath.Join(base, "root")
	sub := filepath.Join(base, "etc", "sub")
	require.NoError(t, os.MkdirAll(root, 0o755))
	require.NoError(t, os.MkdirAll(sub, 0o755))
	require.NoError(t, os.Symlink(sub, filepath.Join(root, "link")))
	raw := root + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "x"

	require.NoError(t, Confine(root))
	t.Cleanup(func() { _ = Confine("") })
	assert.ErrorIs(t, WriteFile(raw, []byte("x"), 0o644), ErrOutside, "checked where it lands, not as root/x")
	assert.NoFileExists(t, filepath.Join(base, "etc", "x"))
	assert.NoFileExists(t, filepath.Join(root, "x"))

	require.NoError(t, Confine(""))
	require.NoError(t, WriteFile(raw, []byte("x"), 0o644))
	assert.FileExists(t, filepath.Join(base, "etc", "x"), "written where the system resolves it")
	assert.NoFileExists(t, filepath.Join(root, "x"))
}
