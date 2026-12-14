package catalogfetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cpars-innovation/cpicli/internal/graphfetch"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type gateway struct {
	srv *httptest.Server

	mu     sync.Mutex
	files  map[string]string
	etag   string
	status int

	gets, notModified atomic.Int32
	auth, inm, path   atomic.Value
}

func newGateway(t *testing.T) *gateway {
	g := &gateway{files: map[string]string{}, etag: `"bundle-1"`}
	g.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.gets.Add(1)
		g.auth.Store(r.Header.Get("Authorization"))
		g.inm.Store(r.Header.Get("If-None-Match"))
		g.path.Store(r.URL.EscapedPath())
		if g.status != 0 {
			w.WriteHeader(g.status)
			return
		}
		body, ok := g.files[strings.TrimPrefix(r.URL.Path, "/v1/catalog/")]
		if !ok || !strings.HasPrefix(r.URL.Path, "/v1/catalog/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", g.etag)
		if r.Header.Get("If-None-Match") == g.etag {
			g.notModified.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *gateway) set(fn func(g *gateway)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	fn(g)
}

func fetcher(t *testing.T, g *gateway, now *time.Time) *Fetcher {
	return &Fetcher{
		Gateway:  g.srv.URL + "/t/dev",
		Token:    func(context.Context) (string, error) { return "gw-token", nil },
		CacheDir: filepath.Join(t.TempDir(), "catalog"),
		MaxAge:   10 * time.Minute,
		Client:   g.srv.Client(),
		Now:      func() time.Time { return *now },
	}
}

const page = "# Orders_In\n\nReceives orders.\n"

func TestGetCachesAndRevalidates(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/Orders_In.md"] = page
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, g, &now)
	ctx := context.Background()

	d, err := f.Get(ctx, "docs/flows/Orders_In.md")
	require.NoError(t, err)
	assert.Equal(t, page, string(d.Data))
	assert.Equal(t, `"bundle-1"`, d.ETag)
	assert.Empty(t, d.Stale)
	assert.Equal(t, "Bearer gw-token", g.auth.Load())
	assert.Equal(t, "/v1/catalog/docs/flows/Orders_In.md", g.path.Load(), "the gateway's origin, not its tenant path")

	// within MaxAge: no request
	_, err = f.Get(ctx, "docs/flows/Orders_In.md")
	require.NoError(t, err)
	assert.EqualValues(t, 1, g.gets.Load())

	// after it: a conditional request, 304
	now = now.Add(11 * time.Minute)
	d, err = f.Get(ctx, "docs/flows/Orders_In.md")
	require.NoError(t, err)
	assert.Equal(t, page, string(d.Data))
	assert.EqualValues(t, 1, g.notModified.Load())
	assert.Equal(t, `"bundle-1"`, g.inm.Load())

	// a new process reads the same cache
	f2 := fetcher(t, g, &now)
	f2.CacheDir = f.CacheDir
	_, err = f2.Get(ctx, "docs/flows/Orders_In.md")
	require.NoError(t, err)
	assert.EqualValues(t, 2, g.gets.Load())
}

// One new bundle makes every cached file stale, also within MaxAge.
func TestNewBundleInvalidatesAll(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a1"
	g.files["docs/flows/B.md"] = "b1"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, g, &now)
	ctx := context.Background()
	_, err := f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	_, err = f.Get(ctx, "docs/flows/B.md")
	require.NoError(t, err)

	g.set(func(g *gateway) {
		g.etag, g.files["docs/flows/A.md"], g.files["docs/flows/B.md"] = `"bundle-2"`, "a2", "b2"
	})
	now = now.Add(11 * time.Minute)
	d, err := f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, "a2", string(d.Data))

	// B was fetched 11 minutes ago, but from the old bundle
	now = now.Add(time.Minute)
	n := g.gets.Load()
	d, err = f.Get(ctx, "docs/flows/B.md")
	require.NoError(t, err)
	assert.Equal(t, "b2", string(d.Data))
	assert.Equal(t, n+1, g.gets.Load())
	_, err = f.Get(ctx, "docs/flows/B.md")
	require.NoError(t, err)
	assert.Equal(t, n+1, g.gets.Load(), "current again")
}

func TestStatusAnswers(t *testing.T) {
	g := newGateway(t)
	g.files["docs/README.md"] = "# Catalogue\n"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, g, &now)
	ctx := context.Background()

	// not there, or not granted: the same message
	_, err := f.Get(ctx, "docs/flows/Secret.md")
	var nf *NotFoundError
	require.ErrorAs(t, err, &nf)
	assert.EqualError(t, err, "docs/flows/Secret.md: not in the catalogue, or not granted to you")

	// a gateway without a catalogue answers 404 too
	g.set(func(g *gateway) { g.status = http.StatusNotFound })
	_, err = f.Get(ctx, "manifest.json")
	require.ErrorAs(t, err, &nf)

	// 503 without a copy
	g.set(func(g *gateway) { g.status = http.StatusServiceUnavailable })
	_, err = f.Get(ctx, "docs/README.md")
	assert.EqualError(t, err, "the catalogue is unavailable or withdrawn (HTTP 503)")
	_, err = f.Get(ctx, "docs/README.md")
	assert.Error(t, err, "backed off, still an error")

	// another 5xx with a copy: the copy, with a warning
	g.set(func(g *gateway) { g.status = 0 })
	f.failed = nil
	_, err = f.Get(ctx, "docs/README.md")
	require.NoError(t, err)
	now = now.Add(11 * time.Minute)
	g.set(func(g *gateway) { g.status = http.StatusBadGateway })
	d, err := f.Get(ctx, "docs/README.md")
	require.NoError(t, err)
	assert.Equal(t, "# Catalogue\n", string(d.Data))
	assert.Contains(t, d.Stale, "HTTP 502")

	// access gone: the copy is dropped, not served
	f.failed = nil
	for _, code := range []int{http.StatusForbidden, http.StatusUnauthorized, http.StatusNotFound, http.StatusServiceUnavailable} {
		g.set(func(g *gateway) { g.status = 0 })
		_, err = f.Get(ctx, "docs/README.md")
		require.NoError(t, err)
		now = now.Add(11 * time.Minute)
		g.set(func(g *gateway) { g.status = code })
		_, err = f.Get(ctx, "docs/README.md")
		require.Error(t, err, code)
		g.set(func(g *gateway) { g.status = http.StatusBadGateway })
		_, err = f.Get(ctx, "docs/README.md")
		require.Error(t, err, "%d: no copy left to fall back on", code)
		f.failed = nil
	}
	g.set(func(g *gateway) { g.status = http.StatusUnauthorized })
	_, err = f.Get(ctx, "docs/README.md")
	assert.ErrorContains(t, err, "cpictl auth login")
}

// A 401 or 403 on one file drops the copies of all of them: access is gone.
func TestLostAccessDropsEveryCopy(t *testing.T) {
	g := newGateway(t)
	g.files["docs/README.md"] = "r"
	g.files["docs/flows/A.md"] = "a"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, g, &now)
	ctx := context.Background()
	for _, code := range []int{http.StatusForbidden, http.StatusUnauthorized, http.StatusServiceUnavailable} {
		f.failed = nil
		g.set(func(g *gateway) { g.status = 0 })
		_, err := f.Get(ctx, "docs/README.md")
		require.NoError(t, err)
		now = now.Add(11 * time.Minute)
		_, err = f.Get(ctx, "docs/flows/A.md") // fresh: within MaxAge
		require.NoError(t, err)
		g.set(func(g *gateway) { g.status = code })
		_, err = f.Get(ctx, "docs/README.md") // stale: asks, and is refused
		require.Error(t, err)
		n := g.gets.Load()
		_, err = f.Get(ctx, "docs/flows/A.md")
		assert.Error(t, err, "%d: the fresh copy of A is not served either", code)
		assert.Equal(t, n+1, g.gets.Load(), "%d: A is asked for, not taken from the cache", code)
	}
}

func TestBodyMustMatchThePath(t *testing.T) {
	g := newGateway(t)
	g.files["graph.json"] = "<html>"
	g.files["docs/x.md"] = "\xff\xfe"
	now := time.Now()
	f := fetcher(t, g, &now)
	_, err := f.Get(context.Background(), "graph.json")
	assert.ErrorContains(t, err, "not JSON")
	_, err = f.Get(context.Background(), "docs/x.md")
	assert.ErrorContains(t, err, "not UTF-8")
}

func TestPaths(t *testing.T) {
	for _, p := range []string{"manifest.json", "graph.json", "discovery.json", "docs/README.md", "docs/flows/Orders_In.md",
		"docs/team-a/Billing.md", "docs/flows/INT_COM_-_Outbound_Error_Handler.md", "docs/..md"} {
		assert.NoError(t, CheckPath(p), p)
	}
	for _, p := range []string{"", "docs/", "docs/.md", "docs/a.txt", "docs/../graph.json", "/docs/a.md", "other.json",
		"docs/a​.md", "docs/a\\b.md", "docs//a.md", "docs/a%2F.md:x", "Manifest.json", "docs/ä.md", "v1/skills",
		"docs/flows/Größe.md", "docs/a b.md", "docs/./a.md", "docs/a/../b.md", "docs/a.MD", "manifest.json/"} {
		assert.Error(t, CheckPath(p), "%q", p)
	}
	for in, want := range map[string]string{"Orders_In": "docs/flows/Orders_In.md", "iflow:Orders_In": "docs/flows/Orders_In.md",
		" iflow:A.B-1 ": "docs/flows/A.B-1.md"} {
		got, err := FlowPath(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got)
	}
	for _, in := range []string{"", "iflow:", "a/b", "..", ".", "iflow:../x", "Größe", "a b", "a%2Fb"} {
		_, err := FlowPath(in)
		assert.Error(t, err, "%q", in)
	}
}

// The token goes to the gateway's origin only: never after a redirect, and
// a path is checked before any request.
func TestTokenStaysOnTheGateway(t *testing.T) {
	var elsewhere atomic.Int32
	var leaked atomic.Value
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
		leaked.Store(r.Header.Get("Authorization"))
	}))
	t.Cleanup(other.Close)
	gw := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(gw.Close)
	now := time.Now()
	f := &Fetcher{Gateway: gw.URL, Token: func(context.Context) (string, error) { return "gw-token", nil },
		CacheDir: t.TempDir(), Client: gw.Client(), Now: func() time.Time { return now }}
	_, err := f.Get(context.Background(), "docs/README.md")
	assert.Error(t, err)
	assert.Zero(t, elsewhere.Load(), "the redirect is not followed")
	assert.Nil(t, leaked.Load())

	// plain http to a remote gateway becomes https (no request here: the
	// tests stay offline)
	o, err := graphfetch.GatewayOrigin("http://gateway.example.com/t/dev")
	require.NoError(t, err)
	assert.Equal(t, "https://gateway.example.com:443", o.String())
	f.Gateway = ""
	_, err = f.Get(context.Background(), "docs/README.md")
	assert.ErrorContains(t, err, "no cpictl gateway")
}

func TestList(t *testing.T) {
	g := newGateway(t)
	g.files["manifest.json"] = `{"version":"7","files":["docs/README.md",{"path":"docs/flows/A.md"},"graph.json","docs/../x.md",42]}`
	now := time.Now()
	f := fetcher(t, g, &now)
	ix, err := f.List(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"docs/README.md", "docs/flows/A.md"}, ix.Files)

	// a manifest without files, or none: the overview page
	for _, m := range []string{`{"version":"7"}`, ""} {
		g2 := newGateway(t)
		if m != "" {
			g2.files["manifest.json"] = m
		}
		g2.files["docs/README.md"] = "# Catalogue\n"
		f2 := fetcher(t, g2, &now)
		ix, err = f2.List(context.Background())
		require.NoError(t, err)
		assert.Empty(t, ix.Files)
		require.NotNil(t, ix.Readme)
		assert.Equal(t, "# Catalogue\n", string(ix.Readme.Data))
	}

	// no catalogue at all
	g3 := newGateway(t)
	_, err = fetcher(t, g3, &now).List(context.Background())
	var nf *NotFoundError
	assert.True(t, errors.As(err, &nf))
}

// The cache folder is private.
func TestCacheIsPrivate(t *testing.T) {
	g := newGateway(t)
	g.files["docs/README.md"] = "x"
	now := time.Now()
	f := fetcher(t, g, &now)
	_, err := f.Get(context.Background(), "docs/README.md")
	require.NoError(t, err)
	entries, err := os.ReadDir(f.CacheDir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	info, err := os.Stat(filepath.Join(f.CacheDir, entries[0].Name()))
	require.NoError(t, err)
	if os.PathSeparator == '/' {
		assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	}
}
