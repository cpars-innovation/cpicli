package cmd

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cpicli#106: catalog get with a gateway profile prints the page, from the
// cache within --max-age; a page that is not granted gets the 404 message.
func TestCatalogGet(t *testing.T) {
	const page = "# Orders_In\n\nReceives orders.\n"
	var requests atomic.Int32
	var auth, path atomic.Value
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		auth.Store(r.Header.Get("Authorization"))
		path.Store(r.URL.Path)
		switch r.URL.Path {
		case "/v1/catalog/docs/flows/Orders_In.md":
			w.Header().Set("ETag", `"bundle-1"`)
			_, _ = w.Write([]byte(page))
		case "/v1/catalog/manifest.json":
			w.Header().Set("ETag", `"bundle-1"`)
			_, _ = w.Write([]byte(`{"files":["docs/README.md","docs/flows/Orders_In.md"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gw.Close()
	home := t.TempDir()
	writeModeFile(t, filepath.Join(home, ".cpictl", "gw.yaml"), "gateway: "+gw.URL+"/t/dev\n", 0o600)
	env := func() {
		cpitest.SetHome(t, home)
		t.Setenv("CPICTL_GATEWAY_TOKEN", "gw-token")
	}

	r := runMainWith(t, env, "catalog", "get", "docs/flows/Orders_In.md", "--profile", "gw")
	require.Equal(t, 0, r.code, r.stderr)
	assert.Equal(t, page, r.stdout)
	assert.Equal(t, "Bearer gw-token", auth.Load())
	assert.Equal(t, "/v1/catalog/docs/flows/Orders_In.md", path.Load(), "the gateway's own API, not the tenant path")

	r = runMainWith(t, env, "catalog", "get", "--flow", "iflow:Orders_In", "--profile", "gw", "--output", "json")
	require.Equal(t, 0, r.code, r.stderr)
	assert.Contains(t, r.stdout, `"bundle": "\"bundle-1\""`)
	assert.EqualValues(t, 1, requests.Load(), "the second call is served from the cache")

	r = runMainWith(t, env, "catalog", "list", "--profile", "gw")
	require.Equal(t, 0, r.code, r.stderr)
	assert.Equal(t, "docs/README.md\ndocs/flows/Orders_In.md\n", r.stdout)

	r = runMainWith(t, env, "catalog", "get", "--flow", "Secret", "--profile", "gw")
	assert.NotEqual(t, 0, r.code)
	assert.Contains(t, r.stderr, "docs/flows/Secret.md: not in the catalogue, or not granted to you")

	n := requests.Load()
	for _, args := range [][]string{{"get", "docs/../graph.json"}, {"get", "secrets.txt"}, {"get"}, {"get", "docs/a.md", "--flow", "A"}} {
		r = runMainWith(t, env, append(append([]string{"catalog"}, args...), "--profile", "gw")...)
		assert.Equal(t, 2, r.code, "%v: %s", args, r.stderr)
	}
	assert.Equal(t, n, requests.Load(), "a bad path sends no request")

	// without a gateway: a clear error, no request
	r = runMainWith(t, func() { cpitest.SetHome(t, t.TempDir()) }, "catalog", "get", "docs/README.md")
	assert.NotEqual(t, 0, r.code)
	assert.True(t, strings.Contains(r.stderr, "no cpictl gateway"), r.stderr)
}

func TestStripControl(t *testing.T) {
	in := "# T\x1b]8;;http://x\x07link\x1b[2J\tok\r\n\u0085\u009bé\x7f"
	assert.Equal(t, "# T]8;;http://xlink[2J\tok\r\né", string(stripControl([]byte(in))))
	assert.Equal(t, "abcd\u200d", string(stripControl([]byte("a\u202eb\u2066c\u200fd\u200d"))), "bidi out, ZWJ stays")
	assert.Equal(t, "ab\u200ccd", string(stripControl([]byte("a\u200bb\u200c\u2060c\ufeff\U000e0041d\u00ad"))), "other format characters out, ZWNJ stays")
}
