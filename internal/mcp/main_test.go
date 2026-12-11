package mcp

import (
	"os"
	"testing"
)

// TestMain keeps the tests out of the real user cache: a server without a
// root keeps its payloads there (newRootStore).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "cpictl-mcp-test-")
	if err != nil {
		panic(err)
	}
	for _, k := range []string{"XDG_CACHE_HOME", "LOCALAPPDATA", "HOME", "USERPROFILE"} {
		_ = os.Setenv(k, dir)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
