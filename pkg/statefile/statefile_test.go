package statefile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
}

// Links under .cpi are resolved as the kernel does: one leading out of the
// folder that holds .cpi fails the write, one inside works.
func TestWriteThroughRoot(t *testing.T) {
	repo, outside := t.TempDir(), t.TempDir()
	cpi := filepath.Join(repo, ".cpi")
	require.NoError(t, os.MkdirAll(cpi, 0o755))

	// .cpi/s -> . and .cpi/discovery.json -> s/../../created.json: a lexical
	// check sees .cpi/../created.json (inside); the kernel resolves s first
	symlink(t, ".", filepath.Join(cpi, "s"))
	symlink(t, filepath.Join("s", "..", "..", "..", filepath.Base(outside), "created.json"), filepath.Join(cpi, "discovery.json"))
	err := WriteFile(filepath.Join(cpi, "discovery.json"), []byte("{}"), 0o644)
	require.Error(t, err)
	_, err = os.Stat(filepath.Join(outside, "created.json"))
	assert.ErrorIs(t, err, os.ErrNotExist)

	// a link to a file outside, and a folder link out
	victim := filepath.Join(outside, "victim")
	require.NoError(t, os.WriteFile(victim, []byte("keep"), 0o644))
	symlink(t, victim, filepath.Join(cpi, "graph.json"))
	require.Error(t, WriteFile(filepath.Join(cpi, "graph.json"), []byte("x"), 0o644))
	symlink(t, outside, filepath.Join(cpi, "loops"))
	require.Error(t, WriteFile(filepath.Join(cpi, "loops", "l.md"), []byte("x"), 0o644))
	f, err := OpenFile(filepath.Join(cpi, "loops", "l.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		f.Close()
	}
	require.Error(t, err)
	require.Error(t, MkdirAll(filepath.Join(cpi, "loops", "sub"), 0o755))
	data, _ := os.ReadFile(victim)
	assert.Equal(t, "keep", string(data))
	entries, _ := os.ReadDir(outside)
	assert.Len(t, entries, 1, "only the victim")

	// inside: a plain file, a new folder, and .cpi itself a link to a folder
	// next to it
	require.NoError(t, WriteFile(filepath.Join(cpi, "new", "state.json"), []byte("ok"), 0o644))
	require.NoError(t, os.Rename(cpi, filepath.Join(repo, "st")))
	symlink(t, "st", cpi)
	require.NoError(t, WriteFile(filepath.Join(cpi, "pending-deploy.json"), []byte("ok"), 0o644))
	data, err = os.ReadFile(filepath.Join(repo, "st", "pending-deploy.json"))
	require.NoError(t, err)
	assert.Equal(t, "ok", string(data))

	// a path without .cpi is written as given
	require.NoError(t, WriteFile(filepath.Join(outside, "out", "x.json"), []byte("ok"), 0o644))
}
