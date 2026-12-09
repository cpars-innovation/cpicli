package cpi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every executer retries throttled reads, never writes.
func TestInitHTTPExecuterRetriesReads(t *testing.T) {
	old := ReadBackoff
	ReadBackoff = time.Millisecond
	t.Cleanup(func() { ReadBackoff = old })

	var gets, posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-CSRF-Token", "token")
		if r.URL.Path != "/x" {
			return // CSRF token fetch
		}
		n := gets.Load()
		if r.Method == http.MethodPost {
			posts.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		gets.Add(1)
		if n < 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	exe := InitHTTPExecuter(&ServiceDetails{Host: srv.URL, Userid: "u", Password: "p"})
	resp, err := exe.ExecGetRequest("/x", nil)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, int32(3), gets.Load())

	resp, err = exe.Exec(http.MethodPost, "/x", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	assert.Equal(t, int32(1), posts.Load(), "writes are not retried")
}

func TestParseGateway(t *testing.T) {
	for in, want := range map[string][4]any{
		"https://gw.example.com/t/dev":       {"https", "gw.example.com", 443, "/t/dev"},
		"https://gw.example.com:8443/t/dev/": {"https", "gw.example.com", 8443, "/t/dev"},
		"gw.example.com/t/dev":               {"https", "gw.example.com", 443, "/t/dev"},
		"http://127.0.0.1:8080/t/dev":        {"http", "127.0.0.1", 8080, "/t/dev"},
		"http://gw.example.com/t/dev":        {"https", "gw.example.com", 443, "/t/dev"}, // no token in clear text
		"https://gw.example.com":             {"https", "gw.example.com", 443, ""},
	} {
		s, h, p, path := ParseGateway(in)
		assert.Equal(t, want, [4]any{s, h, p, path}, in)
	}
}

func TestGatewayExecuter(t *testing.T) {
	var auth, path atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Get("Authorization"))
		path.Store(r.URL.Path)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	exe := InitHTTPExecuter(&ServiceDetails{Gateway: srv.URL + "/t/dev", GatewayToken: "tok",
		OauthHost: "ignored.example.com", OauthClientId: "x", OauthClientSecret: "y"})
	resp, err := exe.Exec(http.MethodPost, "/api/v1/IntegrationPackages", nil, nil)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, "Bearer tok", auth.Load(), "the user's token, no service key")
	assert.Equal(t, "/t/dev/api/v1/IntegrationPackages", path.Load())
	assert.Equal(t, "BEARER", exe.AuthType)
}

// The token server keeps its own scheme and port: a tenant host with plain
// http or another port must not take the client secret there (cpicli#101).
func TestTokenURLOwnSchemeAndPort(t *testing.T) {
	old := ReadRetries
	ReadRetries = 0
	t.Cleanup(func() { ReadRetries = old })
	for _, c := range []struct{ tenant, oauth, want string }{
		{"http://localhost:80", "auth.example.com", "https://auth.example.com:443/oauth/token"},
		{"tenant.example.com:8443", "auth.example.com", "https://auth.example.com:443/oauth/token"},
		{"tenant.example.com", "http://auth.example.com:8080", "https://auth.example.com:8080/oauth/token"},
		{"tenant.example.com", "https://auth.example.com:9443", "https://auth.example.com:9443/oauth/token"},
		{"http://127.0.0.1:5000", "127.0.0.1:5000", "http://127.0.0.1:5000/oauth/token"},
		{"http://127.0.0.1:5000", "127.0.0.1", "http://127.0.0.1:5000/oauth/token"}, // a local mock
		{"http://127.0.0.1:5000", "http://127.0.0.1:6000", "http://127.0.0.1:6000/oauth/token"},
	} {
		var first atomic.Value
		tr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			first.CompareAndSwap(nil, r.URL.String())
			return nil, errors.New("stop")
		})
		exe := InitHTTPExecuter(&ServiceDetails{Host: c.tenant, OauthHost: c.oauth, OauthPath: "/oauth/token",
			OauthClientId: "id", OauthClientSecret: "s", HTTPClient: &http.Client{Transport: tr}})
		_, _ = exe.Exec(http.MethodGet, "/api/v1/x", nil, nil)
		assert.Equal(t, c.want, first.Load(), c.tenant+" + "+c.oauth)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// oauth-path cannot move the token request to another host: the URL is
// built from its parts and nothing is sent (cpicli#101).
func TestTokenPathCannotChangeHost(t *testing.T) {
	old := ReadRetries
	ReadRetries = 0
	t.Cleanup(func() { ReadRetries = old })
	for _, p := range []string{"@evil.example.com/oauth/token", "/x?u=@evil", "//evil.example.com/x", "http://evil.example.com/x"} {
		var sent atomic.Bool
		tr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			sent.Store(true)
			return nil, errors.New("stop")
		})
		exe := InitHTTPExecuter(&ServiceDetails{Host: "tenant.example.com", OauthHost: "auth.example.com", OauthPath: p,
			OauthClientId: "id", OauthClientSecret: "s", HTTPClient: &http.Client{Transport: tr}})
		_, err := exe.Exec(http.MethodGet, "/api/v1/x", nil, nil)
		require.Error(t, err, p)
		assert.Contains(t, err.Error(), "oauth-path", p)
		assert.False(t, sent.Load(), p+": no request leaves")
	}
}
