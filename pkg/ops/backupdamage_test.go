package ops

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// One changed byte anywhere in the compressed data is noticed, also where
// the tar reader does not look (padding, the end of the archive).
func TestBackupNoticesEveryDamagedByte(t *testing.T) {
	m := backupTenant(t)
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	_, err := CreateBackup(context.Background(), m.Executer(), "source", BackupOptions{Output: archive})
	require.NoError(t, err)
	good, err := os.ReadFile(archive)
	require.NoError(t, err)
	content := unpacked(t, good)
	bad := filepath.Join(t.TempDir(), "bad.tar.gz")
	step := max(1, len(good)/400)
	check := func(i int) {
		data := append([]byte{}, good...)
		data[i] ^= 0xff
		require.NoError(t, os.WriteFile(bad, data, 0o600))
		if _, _, err := ReadBackup(bad); err == nil {
			// gzip has a few unused bits: nothing is lost there
			assert.True(t, bytes.Equal(content, unpacked(t, data)), "damage at byte %d of %d not noticed", i, len(good))
		}
	}
	for i := 10; i < len(good); i += step { // after the gzip header
		check(i)
	}
	for i := len(good) - 40; i < len(good); i++ {
		check(i)
	}
}

func unpacked(t *testing.T, data []byte) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	require.NoError(t, err)
	out, err := io.ReadAll(gz)
	require.NoError(t, err)
	return out
}
