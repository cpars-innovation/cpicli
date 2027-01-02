package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// test xslt with Saxon needs no tenant settings; --online does.
func TestXSLTOffline(t *testing.T) {
	dir := t.TempDir()
	cases := filepath.Join(dir, "tests", "pd", "ACME", "Map")
	require.NoError(t, os.MkdirAll(cases, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(cases, "a.yaml"), []byte("skip: no Saxon here\ninput: <a/>\nexpect: {output: <a/>}\n"), 0o600))
	args := []string{"test", "xslt", "--dir", filepath.Join(dir, "tests"), "--command", "none"}
	r := runMain(t, args...)
	assert.Equal(t, 0, r.code, r.stderr)
	assert.NotContains(t, r.stderr, "no tenant configured")
	r = runMain(t, append(args, "--online")...)
	assert.Equal(t, 2, r.code)
	assert.Contains(t, r.stderr, "no tenant configured")
}
