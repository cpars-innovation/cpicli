package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cpictl graph search reads a --graph URL from the gateway with the gateway
// token, caches it, and sends no token to another host (cpicli#104).
func TestGraphFromGatewayURL(t *testing.T) {
	var requests, otherRequests atomic.Int32
	var auth atomic.Value
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		auth.Store(r.Header.Get("Authorization"))
		if r.URL.Path != "/catalog/graph.json" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(`{"nodes":[{"id":"iflow:Billing_In","type":"iflow","key":"Billing_In","name":"Billing_In"}],"edges":[]}`))
	}))
	defer gw.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherRequests.Add(1)
		auth.Store(r.Header.Get("Authorization"))
	}))
	defer other.Close()

	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".cpi"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".cpi", "graph.json"),
		[]byte(`{"nodes":[{"id":"iflow:Orders_In","type":"iflow","key":"Orders_In","name":"Orders_In"}],"edges":[]}`), 0o644))
	cache := t.TempDir()
	env := func() {
		t.Setenv("XDG_CACHE_HOME", cache)
		t.Setenv("LOCALAPPDATA", cache) // the user cache dir on Windows
		t.Setenv("CPICTL_GATEWAY_TOKEN", "gw-token")
	}
	url := gw.URL + "/catalog/graph.json"
	search := func(graphURL string) cliRun {
		return runMainWith(t, env, "graph", "search", "billing", "--gateway", gw.URL+"/t/dev", "--graph", graphURL, "--output", "json")
	}

	r := search(url)
	require.Equal(t, 0, r.code, r.stderr)
	assert.Contains(t, r.stdout, "iflow:Billing_In")
	assert.Contains(t, r.stdout, url, "the node names the graph by its URL")
	assert.Equal(t, int32(1), requests.Load())
	assert.Equal(t, "Bearer gw-token", auth.Load())

	// a second call within --graph-max-age makes no request
	r = search(url)
	require.Equal(t, 0, r.code, r.stderr)
	assert.Contains(t, r.stdout, "iflow:Billing_In")
	assert.Equal(t, int32(1), requests.Load())

	// another host: no request, no token; the local graph still works
	r = search(other.URL + "/catalog/graph.json")
	require.Equal(t, 0, r.code, r.stderr)
	assert.Contains(t, r.stderr, "only read from the gateway")
	assert.Equal(t, int32(0), otherRequests.Load())
	assert.NotContains(t, r.stderr, "gw-token")
}
