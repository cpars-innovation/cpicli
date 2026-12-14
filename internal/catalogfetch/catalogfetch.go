// Package catalogfetch reads the system catalogue of the cpictl gateway
// (cpicli#106): GET <gateway origin>/v1/catalog/<path> for manifest.json,
// graph.json, discovery.json and the generated pages under docs/, with the
// gateway login developers already use.
//
// The same rules as --graph URLs (cpicli#104): the token goes to the
// gateway's origin only, never after a redirect; a file is cached per user
// with its ETag (the bundle version), used without a request within MaxAge
// and asked for again with If-None-Match after it. One new bundle makes
// every other cached file stale at once. When the gateway cannot be reached
// (network, timeout, 5xx) the cached copy is used with a warning, up to a
// week old; a 404 drops the file's copy, a 401, 403, a 503 with code
// withdrawn or a 404 for manifest.json every copy of that gateway.
package catalogfetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cpars-innovation/cpicli/internal/graphfetch"
	"github.com/rs/zerolog/log"
)

// DefaultMaxAge is how long a cached file is used without asking.
const DefaultMaxAge = 15 * time.Minute

const (
	maxDocBytes      = 8 << 20  // a generated page
	maxJSONBytes     = 64 << 20 // graph.json, discovery.json: the gateway's limit per file
	maxManifestBytes = 1 << 20  // the gateway's limit for the manifest
	flowPrefix       = "docs/flows/"
	// a copy older than this is not served when the gateway does not answer
	maxStale = 7 * 24 * time.Hour
)

// The gateway serves exactly these paths (matched on the escaped path):
// anything else is a 404, so it is refused before a request.
var (
	rePath   = regexp.MustCompile(`^(manifest\.json|graph\.json|discovery\.json|docs/[A-Za-z0-9._/-]+\.md)$`)
	reFlowID = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

var (
	// with a copy at hand a slow gateway is not waited for long
	cachedTimeout = 5 * time.Second
	// after a failed request the gateway is not asked again for this long
	failBackoff = time.Minute
)

// JSONFiles are the catalogue's files outside docs/.
var JSONFiles = []string{"manifest.json", "graph.json", "discovery.json"}

// Doc is a catalogue file.
type Doc struct {
	Path string
	Data []byte
	// ETag is the bundle version the file is from.
	ETag    string
	Fetched time.Time
	// Stale says why a cached copy was used ("" when it is current).
	Stale string
}

// NotFoundError is a 404: the file is not in the catalogue, or the caller
// may not read it (the gateway answers both alike, on purpose).
type NotFoundError struct{ Path string }

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("%s: not in the catalogue, or not granted to you", e.Path)
}

// Fetcher fetches and caches catalogue files.
type Fetcher struct {
	// Gateway is the cpictl gateway URL (gateway, --gateway).
	Gateway string
	// Token returns the gateway token ("" sends none: the gateway answers
	// 401).
	Token func(ctx context.Context) (string, error)
	// CacheDir holds the copies (default: the user cache dir,
	// cpictl/catalog).
	CacheDir string
	// MaxAge: a copy younger than this is used without a request.
	MaxAge time.Duration
	// Client makes the requests (redirects are not followed).
	Client *http.Client
	Now    func() time.Time

	mu       sync.Mutex
	locks    map[string]*sync.Mutex
	gwLocks  map[string]*sync.RWMutex
	gen      map[string]int // per gateway folder: drops in this process
	swept    map[string]*sync.Once
	unmarked map[string]time.Time // folders whose drop marker cannot be written: since when
	failed   map[string]failure
}

type failure struct {
	at  time.Time
	err error
}

type meta struct {
	Path    string    `json:"path"`
	ETag    string    `json:"etag,omitempty"`
	Fetched time.Time `json:"fetched"`
	SHA256  string    `json:"sha256"`
}

// bundle is the newest ETag seen for any file: a copy with another ETag is
// from an older bundle and asked for again.
type bundle struct {
	ETag string    `json:"etag"`
	Seen time.Time `json:"seen"`
}

// CheckPath refuses a path the catalogue does not serve: manifest.json,
// graph.json, discovery.json or a page docs/…/<name>.md in ASCII letters,
// digits and . _ -, without empty, "." or ".." segments (the gateway's
// rule).
func CheckPath(p string) error {
	if !rePath.MatchString(p) {
		return fmt.Errorf("catalogue path %q: only %s and docs/…/*.md of letters, digits and . _ - are served",
			p, strings.Join(JSONFiles, ", "))
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf(`catalogue path %q: empty, "." or ".." segment`, p)
		}
	}
	return nil
}

// FlowPath is the page of a flow: its artifact id, or a graph node id
// iflow:<id> (as graph_search returns it).
func FlowPath(flow string) (string, error) {
	id := strings.TrimPrefix(strings.TrimSpace(flow), "iflow:")
	if !reFlowID.MatchString(id) || id == "." || id == ".." {
		return "", fmt.Errorf("flow %q: give an artifact id (letters, digits, . _ -) or a graph node id iflow:<id>", flow)
	}
	p := flowPrefix + id + ".md"
	if err := CheckPath(p); err != nil {
		return "", fmt.Errorf("flow %q: %w", flow, err)
	}
	return p, nil
}

// Get returns the catalogue file at p, from the cache when it is current.
func (f *Fetcher) Get(ctx context.Context, p string) (*Doc, error) {
	if err := CheckPath(p); err != nil {
		return nil, err
	}
	origin, err := graphfetch.GatewayOrigin(f.Gateway)
	if err != nil {
		return nil, err
	}
	dir, err := f.cacheDir(origin.String())
	if err != nil {
		return nil, err
	}
	d, drop, err := f.get(ctx, p, origin, dir)
	if drop {
		gl := f.gatewayLock(dir)
		gl.Lock()
		f.mu.Lock()
		if f.gen == nil {
			f.gen = map[string]int{}
		}
		f.gen[dir]++
		f.mu.Unlock()
		f.dropAll(dir)
		gl.Unlock()
	}
	return d, err
}

// get reads and writes the cache under the gateway's lock, shared, but not
// across the request: dropping every copy takes it alone and does not wait
// for a slow download. A request that started before a drop does not write
// its copy (in this process: the drop count; in another one: its copy's
// fetch time is before the drop marker).
func (f *Fetcher) get(ctx context.Context, p string, origin *url.URL, dir string) (_ *Doc, drop bool, _ error) {
	// per gateway: a failure of one says nothing about another
	key := origin.String() + "/" + p
	lock := f.lock(key)
	lock.Lock()
	defer lock.Unlock()

	sum := sha256.Sum256([]byte(p))
	base := filepath.Join(dir, hex.EncodeToString(sum[:12]))
	file, metaFile := base+".data", base+".meta.json"
	gl := f.gatewayLock(dir)
	gl.RLock()
	gen := f.generation(dir)
	var m meta
	var data []byte
	if raw, _, err := graphfetch.ReadRegular(metaFile); err == nil && json.Unmarshal(raw, &m) == nil && m.Path == p {
		if d, _, err := graphfetch.ReadRegular(file); err == nil && sha(d) == m.SHA256 {
			data = d
		}
	}
	b := f.bundle(dir)
	dropped, bad := droppedAt(dir, f.now())
	gl.RUnlock()
	switch since, unmarked := f.unmarkedSince(dir); {
	case unmarked && f.now().Sub(since) < failBackoff:
		// the last drop (or a damaged marker) could not be recorded, and
		// the old marker may still read fine: no copy is used
		dropped = f.now()
	case unmarked || bad != "":
		// an unreadable marker, one from the future (a clock jump), or one
		// not written last time: counted as a drop now, and written again
		if bad != "" && !unmarked {
			log.Warn().Msgf("catalogue cache: drop marker %s, so every copy is fetched again", bad)
		}
		// again under the lock alone: another request may have written it
		gl.Lock()
		since, unmarked := f.unmarkedSince(dir)
		d, bad := droppedAt(dir, f.now())
		switch {
		case unmarked && f.now().Sub(since) < failBackoff:
			dropped = f.now()
		case !unmarked && bad == "":
			dropped = d
		default:
			dropped = f.mark(dir)
		}
		gl.Unlock()
	}
	now := f.now()
	if m.Fetched.After(now.Add(futureSlack)) {
		data = nil // dated in the future (the clock was ahead): not trusted
	}
	if !m.Fetched.After(dropped) {
		data = nil // fetched by a request not newer than the last drop
	}
	cached := data != nil
	if !now.After(dropped) {
		// this request read the marker, so it started after that drop: its
		// copy counts as newer, also within the same clock tick
		now = dropped.Add(time.Nanosecond)
	}
	current := cached && (b.ETag == "" || b.ETag == m.ETag || b.Seen.Before(m.Fetched))
	if current && now.Sub(m.Fetched) < f.maxAge() {
		return &Doc{Path: p, Data: data, ETag: m.ETag, Fetched: m.Fetched}, false, nil
	}
	if last, ok := f.lastFailure(key); ok && now.Sub(last.at) < failBackoff {
		if cached {
			return f.stale(p, data, m, last.err, now)
		}
		return nil, false, last.err
	}
	etag, headers := "", time.Duration(0)
	if cached {
		etag, headers = m.ETag, cachedTimeout
	}
	limit := int64(maxDocBytes)
	accept := "text/markdown"
	switch {
	case p == "manifest.json":
		limit, accept = maxManifestBytes, "application/json"
	case !strings.HasPrefix(p, "docs/"):
		limit, accept = maxJSONBytes, "application/json"
	}
	newTag, body, err := graphfetch.Get(ctx, graphfetch.Request{URL: origin.JoinPath(append([]string{"v1", "catalog"}, strings.Split(p, "/")...)...),
		ETag: etag, Headers: headers, Limit: limit, Token: f.Token, Client: f.Client, Accept: accept})
	if err == nil && body != nil {
		err = check(p, body)
	}
	var status *graphfetch.StatusError
	switch {
	case errors.As(err, &status) && (status.Code == http.StatusUnauthorized || status.Code == http.StatusForbidden ||
		status.Code == http.StatusServiceUnavailable && status.ErrorCode == "withdrawn" ||
		status.Code == http.StatusNotFound && p == "manifest.json"):
		// access gone, the catalogue withdrawn, or no catalogue (no
		// manifest): no copy of this gateway's catalogue is served any more
		return nil, true, statusError(p, status)
	case errors.As(err, &status) && status.Code == http.StatusNotFound:
		// the file is gone, or no longer granted: its copy is not served
		gl.RLock()
		_ = os.Remove(file)
		_ = os.Remove(metaFile)
		gl.RUnlock()
		return nil, false, statusError(p, status)
	case err != nil:
		// network, timeout, 5xx (a 503 other than withdrawn: the gateway
		// cannot read its store or this file): the copy, with a warning
		if errors.As(err, &status) {
			err = statusError(p, status)
		} else {
			err = fmt.Errorf("catalogue %s: %w", p, err)
		}
		if ctx.Err() == nil {
			// a cancelled call says nothing about the gateway
			f.setFailure(key, failure{at: now, err: err})
		}
		if cached {
			return f.stale(p, data, m, err, now)
		}
		return nil, false, err
	case body == nil: // 304
		m.Fetched = now
	default:
		data = body
		m = meta{Path: p, ETag: newTag, Fetched: now, SHA256: sha(body)}
	}
	doc := &Doc{Path: p, Data: data, ETag: m.ETag, Fetched: m.Fetched}
	gl.RLock()
	defer gl.RUnlock()
	if f.generation(dir) != gen {
		return doc, false, nil // every copy was dropped meanwhile: this one is not kept
	}
	// a copy that cannot be written does not fail the request: without
	// both files (or with the old ones) it is fetched again next time
	if body != nil {
		if err := graphfetch.WriteFile(file, body); err != nil {
			log.Warn().Err(err).Msgf("catalogue %s: not cached", p)
			return doc, false, nil
		}
	}
	raw, _ := json.Marshal(m)
	if err := graphfetch.WriteFile(metaFile, raw); err != nil {
		log.Warn().Err(err).Msgf("catalogue %s: not cached", p)
		return doc, false, nil
	}
	if m.ETag != "" && m.ETag != b.ETag {
		raw, _ := json.Marshal(bundle{ETag: m.ETag, Seen: now})
		_ = graphfetch.WriteFile(filepath.Join(dir, "bundle.json"), raw)
	}
	return doc, false, nil
}

// dropAll removes every cached file of the gateway (the folder stays) and
// leaves the drop marker; the caller holds the gateway's lock alone.
// Temporary files are another process's writes in progress, unless they
// are older than an hour (left by a process that ended).
func (f *Fetcher) dropAll(dir string) {
	// the marker first: if removing a copy fails, the marker still hides it
	f.mark(dir)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() == droppedFile || strings.HasPrefix(e.Name(), ".tmp-") && !oldTemp(e) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Warn().Err(err).Msg("catalogue cache: a dropped copy is not removed")
		}
	}
}

// droppedFile marks the last drop: a copy fetched before it was written by
// a request (of another process) not newer than the drop, and is not used.
const droppedFile = "dropped.json"

// futureSlack is how far a drop marker may be ahead of the clock.
const futureSlack = 5 * time.Minute

// writeMarker writes the drop marker (tests make it fail: as root, a
// read-only folder does not).
var writeMarker = graphfetch.WriteFile

type dropMarker struct {
	At time.Time `json:"at"`
}

// mark writes the drop marker with the current time; the caller holds the
// gateway's lock alone.
// Whatever is in the marker's place (a folder, say) is removed first when
// the write fails. While a marker cannot be written, this Fetcher uses no
// cached copy (one warning) and tries again after failBackoff.
func (f *Fetcher) mark(dir string) time.Time {
	now := f.now()
	raw, _ := json.Marshal(dropMarker{At: now})
	path := filepath.Join(dir, droppedFile)
	err := writeMarker(path, raw)
	if i, lerr := os.Lstat(path); err != nil && lerr == nil && !i.Mode().IsRegular() {
		// something else in the marker's place (a valid marker stays: on a
		// full disk, removing it would only lose it)
		_ = os.RemoveAll(path)
		err = writeMarker(path, raw)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.unmarked, dir)
		return now
	}
	if _, ok := f.unmarked[dir]; !ok {
		log.Warn().Err(err).Msg("catalogue cache: the drop marker is not written, so no cached copy is used")
	}
	if f.unmarked == nil {
		f.unmarked = map[string]time.Time{}
	}
	f.unmarked[dir] = now
	return now
}

// unmarkedSince is when the drop marker last failed to be written; it is
// tried again after failBackoff.
func (f *Fetcher) unmarkedSince(dir string) (time.Time, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.unmarked[dir]
	return t, ok
}

// droppedAt reads the drop marker: zero without one, and a reason when it
// cannot be trusted (unreadable, or ahead of the clock).
func droppedAt(dir string, now time.Time) (time.Time, string) {
	raw, _, err := graphfetch.ReadRegular(filepath.Join(dir, droppedFile))
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, ""
	}
	var d dropMarker
	switch {
	case err != nil:
		return now, "not readable"
	case json.Unmarshal(raw, &d) != nil || d.At.IsZero():
		return now, "damaged"
	case d.At.After(now.Add(futureSlack)):
		return now, "dated " + d.At.Local().Format(time.DateTime) + ", in the future"
	}
	return d.At, ""
}

// oldTemp is a temporary file older than an hour: left by a process that
// ended, not a write in progress.
func oldTemp(e fs.DirEntry) bool {
	i, err := e.Info()
	return err == nil && time.Since(i.ModTime()) > time.Hour
}

// probeDir checks that a file can be written in dir (tests make it fail:
// as root, a read-only folder does not).
var probeDir = defaultProbe

func defaultProbe(dir string) error {
	tmp, err := os.CreateTemp(dir, ".tmp-probe-*")
	if err != nil {
		return err
	}
	_ = tmp.Close()
	return os.Remove(tmp.Name())
}

// sweep removes old temporary files and checks that the folder can be
// written, once per folder and Fetcher. In a folder that cannot be written
// a drop cannot be recorded, so no copy is used (another process may have
// failed to record one): the folder counts as unmarked.
func (f *Fetcher) sweep(dir string) {
	// the other first reads of the folder wait for the probe
	f.mu.Lock()
	if f.swept == nil {
		f.swept = map[string]*sync.Once{}
	}
	if f.swept[dir] == nil {
		f.swept[dir] = &sync.Once{}
	}
	once := f.swept[dir]
	f.mu.Unlock()
	once.Do(func() {
		defer func() {
			// a panic leaves the folder unchecked: counted as not writable
			if r := recover(); r != nil {
				log.Warn().Msgf("catalogue cache: checking the folder failed: %v", r)
				f.setUnmarked(dir)
			}
		}()
		f.sweepNow(dir)
	})
}

func (f *Fetcher) sweepNow(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") && oldTemp(e) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	if err := probeDir(dir); err != nil {
		log.Warn().Err(err).Msg("catalogue cache: the folder cannot be written, so no cached copy is used")
		f.setUnmarked(dir)
	}
}

func (f *Fetcher) generation(dir string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gen[dir]
}

func (f *Fetcher) gatewayLock(dir string) *sync.RWMutex {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.gwLocks == nil {
		f.gwLocks = map[string]*sync.RWMutex{}
	}
	if f.gwLocks[dir] == nil {
		f.gwLocks[dir] = &sync.RWMutex{}
	}
	return f.gwLocks[dir]
}

// stale serves the cached copy when the gateway does not answer, but not
// one older than maxStale: a withdrawal must reach a client some time.
func (f *Fetcher) stale(p string, data []byte, m meta, err error, now time.Time) (*Doc, bool, error) {
	if now.Sub(m.Fetched) > maxStale {
		return nil, false, fmt.Errorf("%w; the cached copy from %s is older than %s and not used", err,
			m.Fetched.Local().Format(time.DateTime), maxStale)
	}
	why := fmt.Sprintf("%v; using the copy from %s", err, m.Fetched.Local().Format(time.DateTime))
	log.Warn().Msgf("catalogue %s: %s", p, why)
	return &Doc{Path: p, Data: data, ETag: m.ETag, Fetched: m.Fetched, Stale: why}, false, nil
}

// check refuses a body that is not what the path says: UTF-8 text for a
// page, JSON for the other files.
func check(p string, body []byte) error {
	if strings.HasPrefix(p, "docs/") {
		if !utf8.Valid(body) {
			return fmt.Errorf("catalogue %s: not UTF-8 text", p)
		}
		return nil
	}
	if !json.Valid(body) {
		return fmt.Errorf("catalogue %s: not JSON", p)
	}
	return nil
}

func statusError(p string, st *graphfetch.StatusError) error {
	switch code := st.Code; code {
	case http.StatusNotFound:
		return &NotFoundError{Path: p}
	case http.StatusUnauthorized:
		return errors.New("the gateway refused your login (HTTP 401): cpictl auth login, or CPICTL_GATEWAY_TOKEN")
	case http.StatusForbidden:
		return fmt.Errorf("%s: no access to the catalogue (HTTP 403)", p)
	case http.StatusServiceUnavailable:
		if st.ErrorCode == "withdrawn" {
			return errors.New("the catalogue is withdrawn (HTTP 503)")
		}
		return fmt.Errorf("catalogue %s: the gateway cannot serve it now (HTTP 503)", p)
	}
	return fmt.Errorf("catalogue %s: HTTP %d", p, st.Code)
}

// Index lists the pages of the catalogue: the docs files manifest.json
// names, or else the overview page docs/README.md.
type Index struct {
	Files  []string `json:"files,omitempty"`
	Readme *Doc     `json:"-"`
	Stale  string   `json:"stale,omitempty"`
}

// List returns the index.
func (f *Fetcher) List(ctx context.Context) (*Index, error) {
	m, err := f.Get(ctx, "manifest.json")
	var nf *NotFoundError
	if err != nil && !errors.As(err, &nf) {
		return nil, err
	}
	if m != nil {
		if files := manifestFiles(m.Data); len(files) > 0 {
			return &Index{Files: files, Stale: m.Stale}, nil
		}
	}
	r, err := f.Get(ctx, "docs/README.md")
	if err != nil {
		return nil, err
	}
	return &Index{Readme: r, Stale: r.Stale}, nil
}

// manifestFiles reads the docs pages of a manifest: "files" as paths or
// objects with a path.
func manifestFiles(data []byte) []string {
	var m struct {
		Files []json.RawMessage `json:"files"`
	}
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	var out []string
	for _, raw := range m.Files {
		var p string
		if json.Unmarshal(raw, &p) != nil {
			var o struct {
				Path string `json:"path"`
			}
			if json.Unmarshal(raw, &o) != nil {
				continue
			}
			p = o.Path
		}
		if strings.HasPrefix(p, "docs/") && CheckPath(p) == nil {
			out = append(out, p)
		}
	}
	return out
}

func (f *Fetcher) bundle(dir string) bundle {
	var b bundle
	if raw, _, err := graphfetch.ReadRegular(filepath.Join(dir, "bundle.json")); err == nil {
		_ = json.Unmarshal(raw, &b)
	}
	return b
}

func (f *Fetcher) cacheDir(origin string) (string, error) {
	dir := f.CacheDir
	if dir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("no cache directory for the catalogue: %w", err)
		}
		dir = filepath.Join(base, "cpictl", "catalog")
	}
	sum := sha256.Sum256([]byte(origin))
	dir = filepath.Join(dir, hex.EncodeToString(sum[:8]))
	// the copies are what agents read as the catalogue: a folder others
	// can write, or a link to one, is not trusted
	if err := graphfetch.PrivateDir(filepath.Dir(dir)); err != nil {
		return "", fmt.Errorf("catalogue %w", err)
	}
	if err := graphfetch.PrivateDir(dir); err != nil {
		return "", fmt.Errorf("catalogue %w", err)
	}
	f.sweep(dir)
	return dir, nil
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

func (f *Fetcher) maxAge() time.Duration {
	switch {
	case f.MaxAge <= 0:
		return DefaultMaxAge
	case f.MaxAge > maxStale:
		return maxStale // a copy is never used longer than a stale one would be
	}
	return f.MaxAge
}

func (f *Fetcher) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func sha(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func (f *Fetcher) setUnmarked(dir string) {
	now := f.now()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unmarked == nil {
		f.unmarked = map[string]time.Time{}
	}
	f.unmarked[dir] = now
}
