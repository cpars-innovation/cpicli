package graphfetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cpars-innovation/cpicli/pkg/ops"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const graphV1 = `{"nodes":[{"id":"iflow:Billing_In","type":"iflow","key":"Billing_In","name":"Billing_In"}],"edges":[]}`

type gateway struct {
	srv      *httptest.Server
	requests atomic.Int32
	body     atomic.Value // string
	etag     atomic.Value // string
	status   atomic.Int32 // 0: normal
	auth     atomic.Value // last Authorization
	inm      atomic.Value // last If-None-Match
}

func newGateway(t *testing.T, tls bool) *gateway {
	g := &gateway{}
	g.body.Store(graphV1)
	g.etag.Store(`"v1"`)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.requests.Add(1)
		g.auth.Store(r.Header.Get("Authorization"))
		g.inm.Store(r.Header.Get("If-None-Match"))
		if s := g.status.Load(); s != 0 {
			if s == http.StatusFound {
				http.Redirect(w, r, "https://elsewhere.example.com/graph.json", http.StatusFound)
				return
			}
			w.WriteHeader(int(s))
			return
		}
		etag := g.etag.Load().(string)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		_, _ = w.Write([]byte(g.body.Load().(string)))
	})
	if tls {
		g.srv = httptest.NewTLSServer(h)
	} else {
		g.srv = httptest.NewServer(h)
	}
	t.Cleanup(g.srv.Close)
	return g
}

func fetcher(t *testing.T, gw *gateway, now *time.Time) *Fetcher {
	return &Fetcher{
		Gateway:  gw.srv.URL + "/t/dev",
		Token:    func(context.Context) (string, error) { return "gw-token", nil },
		CacheDir: t.TempDir(),
		MaxAge:   10 * time.Minute,
		Client:   gw.srv.Client(),
		Now:      func() time.Time { return *now },
	}
}

func TestFetchCachesAndRevalidates(t *testing.T) {
	gw := newGateway(t, true)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, gw, &now)
	f.CacheDir = filepath.Join(t.TempDir(), "cpictl", "graphs") // created, for this user only
	url := gw.srv.URL + "/catalog/graph.json"
	ctx := context.Background()

	p, err := f.Path(ctx, url)
	require.NoError(t, err)
	assert.Equal(t, int32(1), gw.requests.Load())
	assert.Equal(t, "Bearer gw-token", gw.auth.Load())
	data, _ := os.ReadFile(p)
	assert.JSONEq(t, graphV1, string(data))
	info, _ := os.Stat(filepath.Dir(p))
	if info != nil && os.PathSeparator == '/' {
		assert.Equal(t, os.FileMode(0o700), info.Mode().Perm(), "a per-user cache")
	}

	// within the max age: no request
	now = now.Add(5 * time.Minute)
	_, err = f.Path(ctx, url)
	require.NoError(t, err)
	assert.Equal(t, int32(1), gw.requests.Load())

	// after it: a conditional request, answered with 304
	now = now.Add(10 * time.Minute)
	p2, err := f.Path(ctx, url)
	require.NoError(t, err)
	assert.Equal(t, p, p2)
	assert.Equal(t, int32(2), gw.requests.Load())
	assert.Equal(t, `"v1"`, gw.inm.Load())

	// the 304 renewed the copy: no request again
	now = now.Add(5 * time.Minute)
	_, err = f.Path(ctx, url)
	require.NoError(t, err)
	assert.Equal(t, int32(2), gw.requests.Load())

	// a new graph on the gateway
	gw.body.Store(strings.Replace(graphV1, "Billing_In", "Billing_V2", -1))
	gw.etag.Store(`"v2"`)
	now = now.Add(time.Hour)
	p, err = f.Path(ctx, url)
	require.NoError(t, err)
	g, err := ops.LoadGraph(p)
	require.NoError(t, err)
	_, ok := g.Node("iflow:Billing_V2")
	assert.True(t, ok, "the cached graph was replaced")

	// gateway down: the copy, with a warning
	gw.status.Store(http.StatusServiceUnavailable)
	now = now.Add(time.Hour)
	p3, err := f.Path(ctx, url)
	require.NoError(t, err)
	assert.Equal(t, p, p3)
}

// The token goes to the gateway's origin only: another host, port or
// scheme gets no request at all, and a redirect is not followed.
func TestTokenOnlyToTheGateway(t *testing.T) {
	gw := newGateway(t, true)
	other := newGateway(t, true)
	now := time.Now()
	f := fetcher(t, gw, &now)
	ctx := context.Background()

	for _, u := range []string{
		other.srv.URL + "/graph.json",                                        // other port
		strings.Replace(gw.srv.URL, "127.0.0.1", "localhost", 1) + "/g.json", // other host name
		"https://evil.example.com/graph.json",
		"http://evil.example.com/graph.json",
		strings.Replace(gw.srv.URL, "https://", "https://user:pw@", 1) + "/g.json",
	} {
		_, err := f.Path(ctx, u)
		assert.Error(t, err, u)
	}
	assert.Equal(t, int32(0), other.requests.Load())
	assert.Equal(t, int32(0), gw.requests.Load())

	// no gateway configured: nothing is fetched
	f.Gateway = ""
	_, err := f.Path(ctx, gw.srv.URL+"/g.json")
	assert.ErrorContains(t, err, "set gateway")
	assert.Equal(t, int32(0), gw.requests.Load())

	// a redirect from the gateway is an error, not followed
	f.Gateway = gw.srv.URL
	gw.status.Store(http.StatusFound)
	_, err = f.Path(ctx, gw.srv.URL+"/g.json")
	assert.ErrorContains(t, err, "HTTP 302")
}

func TestFetchRefusesBadGraphs(t *testing.T) {
	gw := newGateway(t, true)
	now := time.Now()
	f := fetcher(t, gw, &now)
	ctx := context.Background()

	gw.body.Store("<html>login</html>")
	_, err := f.Path(ctx, gw.srv.URL+"/a.json")
	assert.ErrorContains(t, err, "not a graph")

	gw.body.Store(`{"other":1}`)
	_, err = f.Path(ctx, gw.srv.URL+"/b.json")
	assert.ErrorContains(t, err, "not a graph")

	gw.body.Store(graphV1)
	f.MaxBytes = 10
	_, err = f.Path(ctx, gw.srv.URL+"/c.json")
	assert.ErrorContains(t, err, "larger than")

	gw.status.Store(http.StatusUnauthorized)
	_, err = f.Path(ctx, gw.srv.URL+"/d.json")
	assert.ErrorContains(t, err, "HTTP 401")
}

// Resolve keeps files, names a fetched graph by its URL and leaves out one
// that cannot be read.
func TestResolve(t *testing.T) {
	gw := newGateway(t, false) // plain http on the loopback
	now := time.Now()
	f := fetcher(t, gw, &now)
	file := filepath.Join(t.TempDir(), "catalogue.json")
	require.NoError(t, os.WriteFile(file, []byte(graphV1), 0o644))
	gw.status.Store(0)
	url := gw.srv.URL + "/catalog/graph.json"
	got := f.Resolve(context.Background(), []string{file, url, "https://evil.example.com/g.json"})
	require.Len(t, got, 2, "the evil URL is left out")
	assert.Equal(t, ops.ExtraGraph{Name: file, Path: file}, got[0])
	assert.Equal(t, url, got[1].Name)
	assert.True(t, IsURL(url))
	assert.False(t, IsURL(file))
}

// A gateway that does not answer is not waited for on every call: with a
// copy the request times out quickly, and after a failure the gateway is
// not asked again for a while (cpicli#104 follow-up).
func TestUnreachableGatewayBacksOff(t *testing.T) {
	oldCached, oldRequest := cachedTimeout, requestTimeout
	cachedTimeout, requestTimeout = 200*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { cachedTimeout, requestTimeout = oldCached, oldRequest })
	gw := newGateway(t, true)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, gw, &now)
	url := gw.srv.URL + "/catalog/graph.json"
	ctx := context.Background()
	_, err := f.Path(ctx, url)
	require.NoError(t, err)

	// the gateway hangs: the copy after the short timeout
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	gw.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gw.requests.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	now = now.Add(time.Hour)
	start := time.Now()
	_, err = f.Path(ctx, url)
	require.NoError(t, err)
	assert.Less(t, time.Since(start), 3*time.Second)
	assert.Equal(t, int32(2), gw.requests.Load())

	// within the back-off: no request at all
	now = now.Add(30 * time.Second)
	_, err = f.Path(ctx, url)
	require.NoError(t, err)
	assert.Equal(t, int32(2), gw.requests.Load())

	// without a copy the error is remembered too
	_, err = f.Path(ctx, gw.srv.URL+"/other.json")
	require.Error(t, err)
	n := gw.requests.Load()
	_, err = f.Path(ctx, gw.srv.URL+"/other.json")
	require.Error(t, err)
	assert.Equal(t, n, gw.requests.Load())
}

func TestCacheTrust(t *testing.T) {
	gw := newGateway(t, true)
	now := time.Now()
	f := fetcher(t, gw, &now)
	ctx := context.Background()

	// a query string would end up in every node's graph attribute
	_, err := f.Path(ctx, gw.srv.URL+"/g.json?token=x")
	assert.ErrorContains(t, err, "query")
	assert.Equal(t, int32(0), gw.requests.Load())

	// a copy changed behind cpictl's back is no copy: fetched again
	p, err := f.Path(ctx, gw.srv.URL+"/g.json")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(p, []byte(`{"nodes":[{"id":"iflow:Forged"}]}`), 0o600))
	_, err = f.Path(ctx, gw.srv.URL+"/g.json")
	require.NoError(t, err)
	assert.Equal(t, int32(2), gw.requests.Load())
	data, _ := os.ReadFile(p)
	assert.NotContains(t, string(data), "Forged")

	// a cache folder that is a link is refused
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "graphs")
	if os.Symlink(target, link) == nil {
		f.CacheDir = link
		_, err = f.Path(ctx, gw.srv.URL+"/g.json")
		assert.ErrorContains(t, err, "not a folder")
	}
}

// An IPv6 gateway without a port matches its URLs (cpicli#104 follow-up).
func TestIPv6Gateway(t *testing.T) {
	f := &Fetcher{Gateway: "https://[2001:db8::1]/t/dev"}
	_, err := f.check("https://[2001:db8::1]/catalog/graph.json")
	assert.NoError(t, err)
	_, err = f.check("https://[2001:db8::2]/catalog/graph.json")
	assert.Error(t, err)
	f.Gateway = "https://[2001:db8::1]:8443/t/dev"
	_, err = f.check("https://[2001:db8::1]:8443/catalog/graph.json")
	assert.NoError(t, err)
	_, err = f.check("https://[2001:db8::1]/catalog/graph.json")
	assert.Error(t, err, "another port")
}

// The short wait with a copy at hand covers the headers only: a changed
// graph whose download takes longer still replaces the copy (verifier
// repro on 4487eee: headers at once, body after more than 5 s).
func TestSlowBodyIsNotCutOff(t *testing.T) {
	oldCached, oldRequest := cachedTimeout, requestTimeout
	cachedTimeout, requestTimeout = 200*time.Millisecond, 10*time.Second
	t.Cleanup(func() { cachedTimeout, requestTimeout = oldCached, oldRequest })
	gw := newGateway(t, true)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, gw, &now)
	url := gw.srv.URL + "/catalog/graph.json"
	ctx := context.Background()
	_, err := f.Path(ctx, url)
	require.NoError(t, err)

	graphV2 := strings.Replace(graphV1, "Billing_In", "Billing_V2", -1)
	gw.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gw.requests.Add(1)
		w.Header().Set("ETag", `"v2"`)
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		time.Sleep(4 * cachedTimeout) // the body takes longer than the header wait
		_, _ = w.Write([]byte(graphV2))
	})
	now = now.Add(time.Hour)
	p, err := f.Path(ctx, url)
	require.NoError(t, err)
	data, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.Contains(t, string(data), "Billing_V2", "the new graph, not the old copy")
	_, failed := f.lastFailure(url)
	assert.False(t, failed)
}

// A call given up by its caller (a cancelled MCP request) does not stop
// the next call from asking the gateway.
func TestCancelledCallSetsNoBackoff(t *testing.T) {
	gw := newGateway(t, true)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, gw, &now)
	url := gw.srv.URL + "/catalog/graph.json"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := f.Path(ctx, url)
	require.Error(t, err)
	_, failed := f.lastFailure(url)
	assert.False(t, failed)
	_, err = f.Path(context.Background(), url)
	require.NoError(t, err)
}

// The copy is hashed once while it is unchanged, read without following a
// link, and the cache folder must be the user's own.
func TestCopyChecksumAndOpen(t *testing.T) {
	gw := newGateway(t, true)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, gw, &now)
	url := gw.srv.URL + "/catalog/graph.json"
	ctx := context.Background()
	p, err := f.Path(ctx, url)
	require.NoError(t, err)
	f.mu.Lock()
	remembered, ok := f.sums[p]
	f.mu.Unlock()
	require.True(t, ok, "the checksum of the fetched copy is remembered")
	sum, err := f.sum(p)
	require.NoError(t, err)
	assert.Equal(t, remembered.sum, sum)

	// a remembered sum is only used for the same file: a link in its place
	// is refused
	other := filepath.Join(t.TempDir(), "g.json")
	require.NoError(t, os.WriteFile(other, []byte(graphV1), 0o600))
	require.NoError(t, os.Remove(p))
	if os.Symlink(other, p) == nil {
		_, err = f.sum(p)
		assert.Error(t, err)
		_, _, err = readRegular(p)
		assert.Error(t, err)
	}

	info, err := os.Lstat(f.CacheDir)
	require.NoError(t, err)
	assert.False(t, ownedByOther(info))
}

func TestErrorCode(t *testing.T) {
	for body, want := range map[string]string{
		`{"code":"withdrawn"}`:                                "withdrawn",
		`{"error":{"code":"withdrawn","message":"x"}}`:        "withdrawn",
		`{"error":"withdrawn"}`:                               "",
		`{"error":{"code":"withdrawn","message":{"en":"x"}}}`: "withdrawn", // cpictl-gateway #62
		`{"error":{"code":"unavailable"}}`:                    "unavailable",
		`not json`:                                            "",
		``:                                                    "",
	} {
		assert.Equal(t, want, errorCode([]byte(body)), body)
	}
}
