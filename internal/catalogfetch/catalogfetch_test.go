package catalogfetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

	mu      sync.Mutex
	files   map[string]string
	etag    string
	status  int
	errBody string // with status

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
			_, _ = w.Write([]byte(g.errBody))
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
	g.set(func(g *gateway) { g.status, g.errBody = http.StatusServiceUnavailable, `{"code":"unavailable"}` })
	_, err = f.Get(ctx, "docs/README.md")
	assert.EqualError(t, err, "catalogue docs/README.md: the gateway cannot serve it now (HTTP 503)")
	_, err = f.Get(ctx, "docs/README.md")
	assert.Error(t, err, "backed off, still an error")
	g.set(func(g *gateway) { g.errBody = `{"error":{"code":"withdrawn","message":"x"}}` })
	f.failed = nil
	_, err = f.Get(ctx, "docs/README.md")
	assert.EqualError(t, err, "the catalogue is withdrawn (HTTP 503)")

	// a 5xx (also a 503 other than withdrawn) with a copy: the copy, with a
	// warning
	for _, st := range []struct {
		code int
		body string
		says string
	}{{http.StatusBadGateway, "", "HTTP 502"}, {http.StatusServiceUnavailable, `{"code":"unavailable"}`, "cannot serve it now"},
		{http.StatusServiceUnavailable, "", "cannot serve it now"}} {
		g.set(func(g *gateway) { g.status, g.errBody = 0, "" })
		now = now.Add(time.Second) // past the last drop
		f.failed = nil
		_, err = f.Get(ctx, "docs/README.md")
		require.NoError(t, err)
		now = now.Add(11 * time.Minute)
		g.set(func(g *gateway) { g.status, g.errBody = st.code, st.body })
		d, err := f.Get(ctx, "docs/README.md")
		require.NoError(t, err, st.says)
		assert.Equal(t, "# Catalogue\n", string(d.Data))
		assert.Contains(t, d.Stale, st.says)
	}

	// but not a copy older than a week
	f.failed = nil
	now = now.Add(8 * 24 * time.Hour)
	_, err = f.Get(ctx, "docs/README.md")
	assert.ErrorContains(t, err, "older than")

	// the file gone: its copy is dropped, not served
	for _, code := range []int{http.StatusNotFound, http.StatusUnauthorized} {
		g.set(func(g *gateway) { g.status, g.errBody = 0, "" })
		now = now.Add(time.Second) // past the last drop
		f.failed = nil
		_, err = f.Get(ctx, "docs/README.md")
		require.NoError(t, err)
		now = now.Add(11 * time.Minute)
		g.set(func(g *gateway) { g.status = code })
		_, err = f.Get(ctx, "docs/README.md")
		require.Error(t, err, code)
		g.set(func(g *gateway) { g.status = http.StatusBadGateway })
		_, err = f.Get(ctx, "docs/README.md")
		require.Error(t, err, "%d: no copy left to fall back on", code)
	}
	g.set(func(g *gateway) { g.status = http.StatusUnauthorized })
	f.failed = nil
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
	for _, c := range []struct {
		name, path, body string
		code             int
	}{
		{"403", "docs/README.md", "", http.StatusForbidden},
		{"401", "docs/README.md", "", http.StatusUnauthorized},
		{"withdrawn", "docs/README.md", `{"code":"withdrawn"}`, http.StatusServiceUnavailable},
		{"no manifest", "manifest.json", "", http.StatusNotFound},
	} {
		f.failed = nil
		g.set(func(g *gateway) { g.status, g.errBody = 0, "" })
		now = now.Add(time.Second) // past the last drop
		_, err := f.Get(ctx, "docs/README.md")
		require.NoError(t, err)
		now = now.Add(11 * time.Minute)
		_, err = f.Get(ctx, "docs/flows/A.md") // fresh: within MaxAge
		require.NoError(t, err)
		g.set(func(g *gateway) { g.status, g.errBody = c.code, c.body })
		_, err = f.Get(ctx, c.path) // asks, and is refused
		require.Error(t, err, c.name)
		n := g.gets.Load()
		_, err = f.Get(ctx, "docs/flows/A.md")
		assert.Error(t, err, "%s: the fresh copy of A is not served either", c.name)
		assert.Equal(t, n+1, g.gets.Load(), "%s: A is asked for, not taken from the cache", c.name)
	}

	// a 503 that is no withdrawal keeps the copies
	f.failed = nil
	g.set(func(g *gateway) { g.status, g.errBody = 0, "" })
	now = now.Add(time.Second) // past the last drop
	_, err := f.Get(ctx, "docs/README.md")
	require.NoError(t, err)
	now = now.Add(11 * time.Minute)
	_, err = f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	g.set(func(g *gateway) { g.status, g.errBody = http.StatusServiceUnavailable, `{"code":"unavailable"}` })
	d, err := f.Get(ctx, "docs/README.md")
	require.NoError(t, err)
	assert.NotEmpty(t, d.Stale)
	n := g.gets.Load()
	_, err = f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, n, g.gets.Load(), "A is still served from the cache")
}

// A request still on its way when the copies are dropped cannot write its
// copy back afterwards, and the drop does not wait for it.
func TestDropBeatsWritesInFlight(t *testing.T) {
	release := make(chan struct{})
	var started sync.WaitGroup
	started.Add(1)
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	slow := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/catalog/docs/flows/A.md" {
			started.Done()
			<-release
			w.Header().Set("ETag", `"b1"`)
			_, _ = w.Write([]byte("a"))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(slow.Close)
	now := time.Now()
	f := &Fetcher{Gateway: slow.URL, Token: func(context.Context) (string, error) { return "t", nil },
		CacheDir: t.TempDir(), Client: slow.Client(), Now: func() time.Time { return now }}
	ctx := context.Background()
	done := make(chan error)
	go func() { _, err := f.Get(ctx, "docs/flows/A.md"); done <- err }()
	started.Wait()
	dropped := make(chan struct{})
	go func() { _, _ = f.Get(ctx, "docs/README.md"); close(dropped) }() // 401: drop all
	time.Sleep(50 * time.Millisecond)
	close(release)
	require.NoError(t, <-done)
	<-dropped
	entries, err := os.ReadDir(filepath.Join(f.CacheDir, dirName(t, f.CacheDir)))
	require.NoError(t, err)
	for _, e := range entries {
		assert.False(t, strings.HasSuffix(e.Name(), ".data"), "copy %s written back after the drop", e.Name())
	}
}

func dirName(t *testing.T, cache string) string {
	entries, err := os.ReadDir(cache)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	return entries[0].Name()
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

// Another process's request that started before a drop may still write
// its copy back: the drop marker keeps it from being used.
func TestDropMarkerAcrossProcesses(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f1 := fetcher(t, g, &now)
	ctx := context.Background()
	_, err := f1.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	gw := filepath.Join(f1.CacheDir, dirName(t, f1.CacheDir))
	saved := map[string][]byte{}
	entries, err := os.ReadDir(gw)
	require.NoError(t, err)
	for _, e := range entries {
		saved[e.Name()], err = os.ReadFile(filepath.Join(gw, e.Name()))
		require.NoError(t, err)
	}

	now = now.Add(time.Second)
	process := func() *Fetcher { // another process: the same cache, nothing shared in memory
		return &Fetcher{Gateway: f1.Gateway, Token: f1.Token, CacheDir: f1.CacheDir, Client: f1.Client, Now: f1.Now}
	}
	f2 := process()
	g.set(func(g *gateway) { g.status = http.StatusUnauthorized })
	_, err = f2.Get(ctx, "docs/README.md")
	require.Error(t, err)
	for name, data := range saved { // the late write of the other process
		require.NoError(t, os.WriteFile(filepath.Join(gw, name), data, 0o600))
	}

	g.set(func(g *gateway) { g.status = 0 })
	f3 := process()
	n := g.gets.Load()
	_, err = f3.Get(ctx, "docs/flows/A.md") // within MaxAge, but older than the drop
	require.NoError(t, err)
	assert.Equal(t, n+1, g.gets.Load(), "the copy from before the drop is asked for again")
}

func TestMaxAgeIsCapped(t *testing.T) {
	f := &Fetcher{MaxAge: 30 * 24 * time.Hour}
	assert.Equal(t, maxStale, f.maxAge())
	f.MaxAge = 0
	assert.Equal(t, DefaultMaxAge, f.maxAge())
	f.MaxAge = time.Hour
	assert.Equal(t, time.Hour, f.maxAge())
}

// A drop marker that cannot be trusted counts as a drop now, and is
// written again: the cache works again afterwards.
func TestDropMarkerUntrusted(t *testing.T) {
	for name, marker := range map[string]string{
		"damaged": "{not json",
		"empty":   `{}`,
		"future":  `{"at":"2027-12-14T10:00:00Z"}`,
	} {
		t.Run(name, func(t *testing.T) {
			g := newGateway(t)
			g.files["docs/flows/A.md"] = "a"
			now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
			f := fetcher(t, g, &now)
			ctx := context.Background()
			_, err := f.Get(ctx, "docs/flows/A.md")
			require.NoError(t, err)
			gw := filepath.Join(f.CacheDir, dirName(t, f.CacheDir))
			require.NoError(t, os.WriteFile(filepath.Join(gw, droppedFile), []byte(marker), 0o600))

			now = now.Add(time.Minute)
			n := g.gets.Load()
			_, err = f.Get(ctx, "docs/flows/A.md")
			require.NoError(t, err)
			assert.Equal(t, n+1, g.gets.Load(), "the copy is not trusted: asked for again")
			at, bad := droppedAt(gw, now)
			assert.Empty(t, bad)
			assert.Equal(t, now, at, "the marker is written again")

			now = now.Add(time.Minute)
			_, err = f.Get(ctx, "docs/flows/A.md")
			require.NoError(t, err)
			assert.Equal(t, n+1, g.gets.Load(), "the new copy is used")
		})
	}
}

// A copy fetched in the same clock tick as the drop is not used.
func TestDropSameTick(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, g, &now)
	ctx := context.Background()
	gwDir := func() string { return filepath.Join(f.CacheDir, dirName(t, f.CacheDir)) }
	_, err := f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	saved := map[string][]byte{}
	entries, err := os.ReadDir(gwDir())
	require.NoError(t, err)
	for _, e := range entries {
		saved[e.Name()], err = os.ReadFile(filepath.Join(gwDir(), e.Name()))
		require.NoError(t, err)
	}
	gl := f.gatewayLock(gwDir())
	gl.Lock()
	f.dropAll(gwDir())
	gl.Unlock()
	for name, data := range saved { // written back in the drop's tick (another process's late write)
		require.NoError(t, os.WriteFile(filepath.Join(gwDir(), name), data, 0o600))
	}
	n := g.gets.Load()
	_, err = f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, n+1, g.gets.Load(), "no copy from the drop's tick is used")
	_, err = f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, n+1, g.gets.Load(), "the copy fetched after the drop, in the same tick, is used")
}

// Temporary files left by an ended process are removed when the folder is
// opened; recent ones are another process's writes in progress.
func TestSweepOldTemporaryFiles(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	now := time.Now()
	f := fetcher(t, g, &now)
	ctx := context.Background()
	_, err := f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	gw := filepath.Join(f.CacheDir, dirName(t, f.CacheDir))
	old, recent := filepath.Join(gw, ".tmp-1"), filepath.Join(gw, ".tmp-2")
	require.NoError(t, os.WriteFile(old, nil, 0o600))
	require.NoError(t, os.WriteFile(recent, nil, 0o600))
	require.NoError(t, os.Chtimes(old, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour)))

	f2 := &Fetcher{Gateway: f.Gateway, Token: f.Token, CacheDir: f.CacheDir, Client: f.Client, Now: f.Now}
	_, err = f2.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.NoFileExists(t, old)
	assert.FileExists(t, recent)
}

// Something else in the marker's place is replaced: the cache works again.
func TestDropMarkerReplaced(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, g, &now)
	ctx := context.Background()
	_, err := f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	gw := filepath.Join(f.CacheDir, dirName(t, f.CacheDir))
	require.NoError(t, os.MkdirAll(filepath.Join(gw, droppedFile, "x"), 0o700))

	now = now.Add(time.Minute)
	n := g.gets.Load()
	_, err = f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, n+1, g.gets.Load())
	at, bad := droppedAt(gw, now)
	assert.Empty(t, bad, "the folder is replaced by a marker")
	assert.Equal(t, now, at)
	now = now.Add(time.Minute)
	_, err = f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, n+1, g.gets.Load(), "the cache works again")
}

// A copy dated in the future (fetched while the clock was ahead) is asked
// for again, and not used when the gateway fails.
func TestCopyFromTheFuture(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC).Add(time.Hour) // ahead
	f := fetcher(t, g, &now)
	ctx := context.Background()
	_, err := f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)

	now = now.Add(-time.Hour) // corrected
	g.set(func(g *gateway) { g.status = http.StatusBadGateway })
	_, err = f.Get(ctx, "docs/flows/A.md")
	assert.Error(t, err, "not served as a stale copy either")
	g.set(func(g *gateway) { g.status = 0 })
	f.failed = nil
	n := g.gets.Load()
	_, err = f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, n+1, g.gets.Load(), "asked for again")
}

// A copy that cannot be written does not fail the request.
func TestCacheWriteFails(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, g, &now)
	ctx := context.Background()
	_, err := f.Get(ctx, "docs/README.md") // makes the folder
	require.Error(t, err)
	gw := filepath.Join(f.CacheDir, dirName(t, f.CacheDir))
	sum := sha256.Sum256([]byte("docs/flows/A.md"))
	require.NoError(t, os.MkdirAll(filepath.Join(gw, hex.EncodeToString(sum[:12])+".data", "x"), 0o700))
	d, err := f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, "a", string(d.Data))
}

// A drop that cannot be recorded (a read-only or full cache folder) still
// keeps every copy from being used, and the marker is tried again later.
func TestDropNotRecorded(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, g, &now)
	ctx := context.Background()
	_, err := f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	gw := filepath.Join(f.CacheDir, dirName(t, f.CacheDir))
	saved := map[string][]byte{}
	entries, err := os.ReadDir(gw)
	require.NoError(t, err)
	for _, e := range entries {
		saved[e.Name()], err = os.ReadFile(filepath.Join(gw, e.Name()))
		require.NoError(t, err)
	}

	full := errors.New("no space left on device")
	writeMarker = func(string, []byte) error { return full }
	t.Cleanup(func() { writeMarker = graphfetch.WriteFile })
	now = now.Add(time.Second)
	g.set(func(g *gateway) { g.status = http.StatusUnauthorized })
	_, err = f.Get(ctx, "docs/README.md")
	require.Error(t, err)
	for name, data := range saved { // the copies could not be removed either
		require.NoError(t, os.WriteFile(filepath.Join(gw, name), data, 0o600))
	}

	g.set(func(g *gateway) { g.status = 0 })
	for i := 0; i < 2; i++ {
		now = now.Add(time.Second)
		n := g.gets.Load()
		_, err = f.Get(ctx, "docs/flows/A.md")
		require.NoError(t, err)
		assert.Equal(t, n+1, g.gets.Load(), "%d: no copy is used while the drop is not recorded", i)
	}

	writeMarker = graphfetch.WriteFile // the disk has room again
	now = now.Add(failBackoff)
	_, err = f.Get(ctx, "docs/flows/A.md") // records the drop, fetches again
	require.NoError(t, err)
	now = now.Add(time.Second)
	n := g.gets.Load()
	_, err = f.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, n, g.gets.Load(), "the cache works again")
}

// A new process in a cache folder it cannot write (where a drop may not
// have been recorded) uses no copy: neither fresh nor as a fallback.
func TestReadOnlyCacheFolder(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f1 := fetcher(t, g, &now)
	ctx := context.Background()
	_, err := f1.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)

	probeDir = func(string) error { return errors.New("read-only file system") }
	t.Cleanup(func() { probeDir = defaultProbe })
	f2 := &Fetcher{Gateway: f1.Gateway, Token: f1.Token, CacheDir: f1.CacheDir, Client: f1.Client, Now: f1.Now}
	now = now.Add(time.Second)
	n := g.gets.Load()
	_, err = f2.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, n+1, g.gets.Load(), "the copy is not used")
	now = now.Add(time.Second)
	g.set(func(g *gateway) { g.status = http.StatusBadGateway })
	f2.failed = nil
	_, err = f2.Get(ctx, "docs/flows/A.md")
	assert.Error(t, err, "nor as a fallback")
}

// On a full disk a valid marker is kept, not removed to make room.
func TestMarkKeepsAValidMarker(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f := &Fetcher{Now: func() time.Time { return now }}
	f.mark(dir)
	writeMarker = func(string, []byte) error { return errors.New("no space left on device") }
	t.Cleanup(func() { writeMarker = graphfetch.WriteFile })
	now = now.Add(time.Minute)
	f.mark(dir)
	at, bad := droppedAt(dir, now)
	assert.Empty(t, bad)
	assert.Equal(t, now.Add(-time.Minute), at, "the earlier marker stays")
	_, unmarked := f.unmarkedSince(dir)
	assert.True(t, unmarked)
}

// The first reads of a folder wait for its probe: none uses a copy of a
// folder that turns out not to be writable.
func TestProbeBeforeAnyRead(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	g.files["docs/flows/B.md"] = "b"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f1 := fetcher(t, g, &now)
	ctx := context.Background()
	_, err := f1.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	_, err = f1.Get(ctx, "docs/flows/B.md")
	require.NoError(t, err)

	entered, release := make(chan struct{}), make(chan struct{})
	probeDir = func(string) error {
		close(entered)
		<-release
		return errors.New("read-only file system")
	}
	t.Cleanup(func() { probeDir = defaultProbe })
	f2 := &Fetcher{Gateway: f1.Gateway, Token: f1.Token, CacheDir: f1.CacheDir, Client: f1.Client, Now: f1.Now}
	n := g.gets.Load()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = f2.Get(ctx, "docs/flows/A.md") }()
	<-entered
	go func() { defer wg.Done(); _, _ = f2.Get(ctx, "docs/flows/B.md") }()
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	assert.Equal(t, n+2, g.gets.Load(), "neither read used the copy")
}

// A panic while the folder is checked counts as a folder that cannot be
// written.
func TestProbePanics(t *testing.T) {
	g := newGateway(t)
	g.files["docs/flows/A.md"] = "a"
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	f1 := fetcher(t, g, &now)
	ctx := context.Background()
	_, err := f1.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	probeDir = func(string) error { panic("boom") }
	t.Cleanup(func() { probeDir = defaultProbe })
	f2 := &Fetcher{Gateway: f1.Gateway, Token: f1.Token, CacheDir: f1.CacheDir, Client: f1.Client, Now: f1.Now}
	now = now.Add(time.Second)
	n := g.gets.Load()
	_, err = f2.Get(ctx, "docs/flows/A.md")
	require.NoError(t, err)
	assert.Equal(t, n+1, g.gets.Load(), "the copy is not used")
}
