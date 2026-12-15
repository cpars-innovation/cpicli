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

// A removed scratch folder is no longer allowed: a folder made later at the
// same path is not cpictl's.
func TestRemoveTemp(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	require.NoError(t, os.Mkdir(root, 0o755))
	require.NoError(t, Confine(root))
	t.Cleanup(func() { _ = Confine("") })
	scratch, err := MkdirTemp(base, "cpictl-*")
	require.NoError(t, err)
	require.NoError(t, WriteFile(filepath.Join(scratch, "a"), []byte("x"), 0o644))
	require.NoError(t, RemoveTemp(scratch))
	assert.NoDirExists(t, scratch)
	require.NoError(t, os.Mkdir(scratch, 0o755))
	assert.ErrorIs(t, WriteFile(filepath.Join(scratch, "a"), []byte("x"), 0o644), ErrOutside)
}

// A path that names a folder is not a file: "a/b/" would otherwise write
// a/b/b.
func TestNotAFileName(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "b"), 0o755))
	for _, p := range []string{dir + string(filepath.Separator) + "b" + string(filepath.Separator), dir + "/b/", filepath.Join(dir, "b") + "/.", dir + "/b/..", ""} {
		assert.Error(t, WriteFile(p, []byte("x"), 0o644), "%q", p)
	}
	assert.NoFileExists(t, filepath.Join(dir, "b", "b"))
}

// Under Confine, MkdirAll refuses a folder outside before creating any of it.
func TestMkdirAllConfined(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	require.NoError(t, os.Mkdir(root, 0o755))
	require.NoError(t, Confine(root))
	t.Cleanup(func() { _ = Confine("") })

	assert.ErrorIs(t, MkdirAll(filepath.Join(root, "..", "esc", "deep"), 0o755), ErrOutside)
	assert.ErrorIs(t, MkdirAll(root+"/new/../../esc2/x", 0o755), ErrOutside, "climbing through a new folder")
	assert.NoDirExists(t, filepath.Join(base, "esc"))
	assert.NoDirExists(t, filepath.Join(root, "new"), "nothing created before the refusal")
	require.NoError(t, MkdirAll(filepath.Join(root, "a", "b"), 0o755))
	require.NoError(t, MkdirAll(root+"/n/../c/d", 0o755), "a .. that stays inside")
	assert.DirExists(t, filepath.Join(root, "c", "d"))

	if runtime.GOOS != "windows" {
		require.NoError(t, os.Symlink(base, filepath.Join(root, "up")))
		assert.ErrorIs(t, MkdirAll(filepath.Join(root, "up", "esc3"), 0o755), ErrOutside, "through a linked folder")
		require.NoError(t, os.Symlink(filepath.Join(root, "a", "b"), filepath.Join(root, "deep")))
		assert.ErrorIs(t, MkdirAll(root+"/deep/../../../esc4", 0o755), ErrOutside, "a .. after a link leaves its target")
		require.NoError(t, MkdirAll(root+"/deep/../x", 0o755), "root/a/x")
		out := filepath.Join(base, "outside", "a")
		require.NoError(t, os.MkdirAll(out, 0o755))
		require.NoError(t, os.Symlink(out, filepath.Join(root, "link")))
		assert.ErrorIs(t, MkdirAll(root+"/link/../new1", 0o755), ErrOutside, "the .. leaves the link's target, not root/link")
		assert.ErrorIs(t, MkdirAll(root+"/link/../new2/deep", 0o755), ErrOutside)
		assert.NoDirExists(t, filepath.Join(base, "outside", "new1"))
		require.NoError(t, os.Symlink(filepath.Join(base, "nothing"), filepath.Join(root, "dl")))
		err := MkdirAll(root+"/dl/a", 0o755)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "a link to nothing", "refused by the check, not left to the system")
		assert.NoDirExists(t, filepath.Join(base, "nothing"))
		assert.NoDirExists(t, filepath.Join(base, "outside", "new2"))
		assert.DirExists(t, filepath.Join(root, "a", "x"))
		assert.NoDirExists(t, filepath.Join(base, "esc3"))
		assert.NoDirExists(t, filepath.Join(base, "esc4"))
	}
	require.NoError(t, Confine(""))
	require.NoError(t, MkdirAll(filepath.Join(base, "free"), 0o755), "not confined")
}
