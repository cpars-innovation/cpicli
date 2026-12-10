// Package graphfetch reads extra graphs (--graph) from an https URL on the
// cpictl gateway, with the login developers already use (cpicli#104). This
// is the client side: the gateway needs an endpoint that serves the graph.
//
// The gateway's token is sent only to the gateway: a URL on any other
// origin (scheme, host, port) is refused before a request is made. A graph
// is cached per user with its ETag; within MaxAge no request is made, after
// it a conditional GET. When the gateway cannot be reached the cached copy
// is used with a warning; without one the graph is left out with a warning
// and the local graph still works.
package graphfetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/cpars-innovation/cpicli/pkg/ops"
	"github.com/rs/zerolog/log"
)

// Defaults.
const (
	DefaultMaxAge   = 15 * time.Minute
	DefaultMaxBytes = 256 << 20
)

var (
	requestTimeout = 60 * time.Second
	// with a copy at hand a slow gateway is not waited for long
	cachedTimeout = 5 * time.Second
	// after a failed request the gateway is not asked again for this long:
	// every MCP graph tool call would otherwise wait for it
	failBackoff = time.Minute
)

// IsURL tells a --graph value that is a URL from a file.
func IsURL(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://")
}

// Fetcher fetches and caches remote graphs.
type Fetcher struct {
	// Gateway is the cpictl gateway URL (gateway: / --gateway); only URLs
	// of its origin are fetched.
	Gateway string
	// Token returns the gateway token (login or CPICTL_GATEWAY_TOKEN); ""
	// sends no Authorization header.
	Token func(ctx context.Context) (string, error)
	// CacheDir holds the copies (default: the user cache dir,
	// cpictl/graphs).
	CacheDir string
	// MaxAge: a copy younger than this is used without a request.
	MaxAge time.Duration
	// MaxBytes limits a graph's size.
	MaxBytes int64
	// Client makes the requests (redirects are not followed).
	Client *http.Client
	Now    func() time.Time

	mu     sync.Mutex
	locks  map[string]*sync.Mutex
	failed map[string]failure
	sums   map[string]copySum
}

// copySum remembers a copy's checksum by the file it was computed from, so
// a graph tool call does not hash the copy again while it is unchanged.
type copySum struct {
	info os.FileInfo
	sum  string
}

type failure struct {
	at  time.Time
	err error
}

type meta struct {
	URL     string    `json:"url"`
	ETag    string    `json:"etag,omitempty"`
	Fetched time.Time `json:"fetched"`
	// SHA256 of the graph file: a copy that does not match (written by
	// another process in between, or changed) is no copy
	SHA256 string `json:"sha256"`
}

// Resolve turns --graph values into the graphs to join: files as given
// (absolute), URLs as their cached copy named by the URL. A URL that cannot
// be read and has no copy is left out with a warning.
func (f *Fetcher) Resolve(ctx context.Context, values []string) []ops.ExtraGraph {
	var out []ops.ExtraGraph
	for _, v := range values {
		if !IsURL(v) {
			abs, err := filepath.Abs(v)
			if err != nil {
				abs = v
			}
			out = append(out, ops.ExtraGraph{Name: abs, Path: abs})
			continue
		}
		p, err := f.Path(ctx, v)
		if err != nil {
			log.Warn().Msgf("graph %s left out: %v", v, err)
			continue
		}
		out = append(out, ops.ExtraGraph{Name: v, Path: p})
	}
	return out
}

// Path returns the local copy of the graph at rawURL, fetching it when the
// copy is missing or older than MaxAge.
func (f *Fetcher) Path(ctx context.Context, rawURL string) (string, error) {
	u, err := f.check(rawURL)
	if err != nil {
		return "", err
	}
	key := u.String()
	lock := f.lock(key)
	lock.Lock()
	defer lock.Unlock()

	dir, err := f.cacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(key))
	base := filepath.Join(dir, hex.EncodeToString(sum[:12]))
	file, metaFile := base+".json", base+".meta.json"
	var m meta
	cached := false
	if data, _, err := readRegular(metaFile); err == nil && json.Unmarshal(data, &m) == nil && m.URL == key {
		if sum, err := f.sum(file); err == nil && sum == m.SHA256 {
			cached = true
		}
	}
	now := f.now()
	if cached && now.Sub(m.Fetched) < f.maxAge() {
		return file, nil
	}
	if last, ok := f.lastFailure(key); ok && now.Sub(last.at) < failBackoff {
		if cached {
			return file, nil // warned when it failed
		}
		return "", last.err
	}
	etag, timeout := "", requestTimeout
	if cached {
		etag, timeout = m.ETag, cachedTimeout
	}
	newTag, body, err := f.get(ctx, u, etag, timeout)
	if err != nil && ctx.Err() == nil {
		// a cancelled call (an MCP request given up) says nothing about
		// the gateway: no back-off for it
		f.setFailure(key, failure{at: now, err: err})
	}
	switch {
	case err != nil && cached:
		log.Warn().Msgf("graph %s: %v; using the copy from %s", key, err, m.Fetched.Local().Format(time.DateTime))
		return file, nil
	case err != nil:
		return "", err
	case body == nil: // 304
		m.Fetched = now
	default:
		if err := writeFile(file, body); err != nil {
			return "", err
		}
		m = meta{URL: key, ETag: newTag, Fetched: now, SHA256: sha(body)}
		if info, err := os.Lstat(file); err == nil {
			f.setSum(file, copySum{info: info, sum: m.SHA256})
		}
		ops.ForgetGraph(file)
	}
	data, _ := json.Marshal(m)
	if err := writeFile(metaFile, data); err != nil {
		return "", err
	}
	return file, nil
}

// check refuses URLs the token must not go to.
func (f *Fetcher) check(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("not a URL: %w", err)
	}
	if u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery {
		return nil, errors.New("a graph URL may not carry user info, a query or a fragment")
	}
	scheme, host, port := origin(u)
	if scheme != "https" && !(scheme == "http" && loopback(host)) {
		return nil, errors.New("a graph URL must use https:// (plain http only for localhost)")
	}
	if f.Gateway == "" {
		return nil, errors.New("graph URLs are read from the cpictl gateway: set gateway (--gateway) first")
	}
	gs, gh, gp, _ := cpi.ParseGateway(f.Gateway)
	gh = strings.TrimSuffix(strings.TrimPrefix(gh, "["), "]") // an IPv6 gateway without a port keeps its brackets
	if !strings.EqualFold(gh, host) || gp != port || gs != scheme {
		return nil, fmt.Errorf("graph URLs are only read from the gateway (%s://%s): %s gets neither your token nor a request",
			gs, net.JoinHostPort(gh, strconv.Itoa(gp)), net.JoinHostPort(host, strconv.Itoa(port)))
	}
	return u, nil
}

func origin(u *url.URL) (scheme, host string, port int) {
	scheme, host = strings.ToLower(u.Scheme), u.Hostname()
	port = 443
	if scheme == "http" {
		port = 80
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}
	return scheme, host, port
}

func loopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// get fetches the graph; a nil body with no error is a 304. headers limits
// the wait for the response headers only: a large graph may take up to
// requestTimeout to download.
func (f *Fetcher) get(ctx context.Context, u *url.URL, etag string, headers time.Duration) (_ string, _ []byte, err error) {
	ctx, cancelAll := context.WithTimeoutCause(ctx, requestTimeout,
		fmt.Errorf("no complete answer within %s", requestTimeout))
	defer cancelAll()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = context.Cause(ctx)
		}
	}()
	var timer *time.Timer
	if headers < requestTimeout {
		timer = time.AfterFunc(headers, func() { cancel(fmt.Errorf("no answer within %s", headers)) })
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Accept", "application/json")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if f.Token != nil {
		tok, err := f.Token(ctx)
		if err != nil {
			return "", nil, fmt.Errorf("gateway token: %w", err)
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	client := f.Client
	if client == nil {
		client = &http.Client{}
	}
	// a redirect could lead the token elsewhere: never follow one
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if timer != nil {
		timer.Stop() // the headers are in: the body has the rest of requestTimeout
	}
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified && etag != "":
		return etag, nil, nil
	case resp.StatusCode != http.StatusOK:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	limit := f.MaxBytes
	if limit <= 0 {
		limit = DefaultMaxBytes
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", nil, err
	}
	if int64(len(body)) > limit {
		return "", nil, fmt.Errorf("larger than %d bytes", limit)
	}
	var g ops.Graph
	if err := json.Unmarshal(body, &g); err != nil {
		return "", nil, fmt.Errorf("not a graph: %w", err)
	}
	if g.Nodes == nil && g.Edges == nil {
		return "", nil, errors.New("not a graph: no nodes")
	}
	return resp.Header.Get("ETag"), body, nil
}

func (f *Fetcher) lock(key string) *sync.Mutex {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.locks == nil {
		f.locks = map[string]*sync.Mutex{}
	}
	if f.locks[key] == nil {
		f.locks[key] = &sync.Mutex{}
	}
	return f.locks[key]
}

func (f *Fetcher) cacheDir() (string, error) {
	dir := f.CacheDir
	if dir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("no cache directory for graph URLs: %w", err)
		}
		dir = filepath.Join(base, "cpictl", "graphs")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// the copies decide what the graph tools show: a folder others can
	// write, or a link to one, is not trusted
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("graph cache %s is not a folder (a symbolic link?)", dir)
	}
	if ownedByOther(info) {
		return "", fmt.Errorf("graph cache %s belongs to another user", dir)
	}
	if info.Mode().Perm()&0o022 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", fmt.Errorf("graph cache %s is writable by others: %w", dir, err)
		}
	}
	return dir, nil
}

func (f *Fetcher) lastFailure(key string) (failure, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	last, ok := f.failed[key]
	return last, ok
}

func (f *Fetcher) setFailure(key string, x failure) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failed == nil {
		f.failed = map[string]failure{}
	}
	f.failed[key] = x
}

func (f *Fetcher) setSum(path string, s copySum) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sums == nil {
		f.sums = map[string]copySum{}
	}
	f.sums[path] = s
}

// sum returns the checksum of the copy at path, hashing it only when the
// file changed (another file, size or time) since the last time.
func (f *Fetcher) sum(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	last, ok := f.sums[path]
	f.mu.Unlock()
	if ok && info.Mode().IsRegular() && os.SameFile(last.info, info) &&
		last.info.Size() == info.Size() && last.info.ModTime().Equal(info.ModTime()) {
		return last.sum, nil
	}
	data, opened, err := readRegular(path)
	if err != nil {
		return "", err
	}
	s := copySum{info: opened, sum: sha(data)}
	f.setSum(path, s)
	return s.sum, nil
}

// readRegular reads a regular file in the cache folder, not through a
// symbolic link: opened inside the folder (os.Root) without following a
// link, and it must be the file looked at before the open.
func readRegular(path string) ([]byte, os.FileInfo, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", path)
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	fh, err := root.OpenFile(filepath.Base(path), os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, nil, err
	}
	defer fh.Close()
	info, err := fh.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(before, info) {
		return nil, nil, fmt.Errorf("%s changed while it was read", path)
	}
	data, err := io.ReadAll(fh)
	return data, info, err
}

func sha(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func (f *Fetcher) maxAge() time.Duration {
	if f.MaxAge <= 0 {
		return DefaultMaxAge
	}
	return f.MaxAge
}

func (f *Fetcher) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// writeFile replaces path atomically (a temp file in the same folder).
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
