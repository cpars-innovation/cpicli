// Package skillfetch reads the skills of the cpictl gateway, so that
// `cpictl mcp` serves them next to the skills cpictl ships: the gateway
// extends the built-in skills with customer-specific ones (cpictl wins on
// a name clash, see skills.Catalog).
//
// The gateway lists the skills the token's user may see at
// <origin>/v1/skills and serves each file at
// <origin>/v1/skills/<name>/<path>; the contract is in
// docs/gateway-skills.md. The token goes only to the gateway's origin, and
// redirects are not followed. Every file is checked against the digest
// and size of the list before it is used, and again when it is read from
// the cache. Skills are instructions an agent follows, so their front
// matter is checked too: a name and a description, no control
// characters, and no allowed-tools (a gateway skill never pre-approves
// tools).
//
// The skills are cached per user (<user cache dir>/cpictl/skills, for
// this user only), files by their digest. Within MaxAge no request is
// made, after it a conditional one; when the gateway cannot be reached
// the cached skills are served with a warning.
package skillfetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cpars-innovation/cpicli/internal/graphfetch"
	"github.com/cpars-innovation/cpicli/internal/skills"
	"github.com/rs/zerolog/log"
	"golang.org/x/text/unicode/norm"
)

// Limits: per skill those of the MCP Skills extension; the gateway
// enforces the same when it loads its bundle.
const (
	DefaultMaxAge = 15 * time.Minute
	maxFiles      = 512
	maxSkillBytes = 16 << 20
	maxTotalBytes = 64 << 20
	maxListBytes  = 4 << 20
	maxValueBytes = 8 << 10
	maxPathLen    = 512
)

var (
	// with skills at hand a slow gateway is not waited for long (for the
	// headers; a download has the full request time)
	cachedTimeout = 5 * time.Second
	// after a failed request the gateway is not asked again for this long
	failBackoff = time.Minute
	// Stop waits at most this long for a background refresh
	stopWait = 2 * time.Second
	// collect leaves files younger than this alone: another cpictl process
	// may have fetched them for a list it has not saved yet
	collectAge = time.Hour
)

// allowedKeys are the front matter keys a gateway skill may have (exact,
// case-sensitive; the gateway enforces the same list when it loads its
// bundle). Anything else, allowed-tools above all, refuses the skill.
var allowedKeys = []string{"name", "description", "license", "compatibility", "metadata", "version",
	"disable-model-invocation", "user-invocable", "argument-hint", "inputs"}

var (
	reName   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	reDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// Fetcher fetches and caches the gateway's skills.
type Fetcher struct {
	// Gateway is the cpictl gateway URL; empty: no gateway skills.
	Gateway string
	// Token returns the gateway token; "" (not logged in) leaves the
	// gateway skills out, apart from those already cached.
	Token func(ctx context.Context) (string, error)
	// CacheDir holds the copies (default: the user cache dir,
	// cpictl/skills).
	CacheDir string
	MaxAge   time.Duration
	Client   *http.Client
	Now      func() time.Time

	mu       sync.Mutex
	idx      *index
	built    []skills.Extra
	verified sync.Map // path -> stamp: cached copies already checked
	failedAt time.Time
	noToken  bool

	// snap is what Available returns; running is set while a background
	// refresh runs
	snap    atomic.Pointer[[]skills.Extra]
	running atomic.Bool
	bgOnce  sync.Once
	bgCtx   context.Context
	bgStop  context.CancelFunc
	bg      sync.WaitGroup
}

// Stop cancels a background refresh and waits for it (when the server
// stops).
func (f *Fetcher) Stop() {
	if f == nil {
		return
	}
	f.background()
	f.bgStop()
	done := make(chan struct{})
	go func() { f.bg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(stopWait):
		// a token refresh takes no context: it ends with the process
	}
}

func (f *Fetcher) background() context.Context {
	f.bgOnce.Do(func() { f.bgCtx, f.bgStop = context.WithCancel(context.Background()) })
	return f.bgCtx
}

// Available returns the skills at hand without waiting for the gateway,
// and refreshes them in the background when they are older than MaxAge:
// the MCP server never stalls on a slow gateway.
func (f *Fetcher) Available() []skills.Extra {
	if f == nil || strings.TrimSpace(f.Gateway) == "" {
		return nil
	}
	if ctx := f.background(); ctx.Err() == nil && f.running.CompareAndSwap(false, true) {
		f.bg.Add(1)
		go func() {
			defer f.bg.Done()
			defer f.running.Store(false)
			f.Skills(ctx)
		}()
	}
	if p := f.snap.Load(); p != nil {
		return *p
	}
	return nil
}

// LoadCached reads the cached skills without a request (at start, so that
// the first listing has them).
func (f *Fetcher) LoadCached() {
	if f == nil || strings.TrimSpace(f.Gateway) == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	origin, err := graphfetch.GatewayOrigin(f.Gateway)
	if err != nil {
		return
	}
	dir, err := f.cacheDir(origin.String())
	if err != nil {
		return
	}
	if f.idx == nil {
		f.load(dir, origin.String())
	}
	f.publish()
}

func (f *Fetcher) publish() {
	built := f.built
	f.snap.Store(&built)
}

type file struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type entry struct {
	Name  string `json:"name"`
	Files []file `json:"files"`
}

// index is the cached list.
type index struct {
	Origin  string    `json:"origin"`
	ETag    string    `json:"etag,omitempty"`
	Fetched time.Time `json:"fetched"`
	Skills  []entry   `json:"skills"`
}

// Skills returns the gateway's skills, fetching them when the cached list
// is older than MaxAge. Errors are warnings: the cached skills (or none)
// are returned.
func (f *Fetcher) Skills(ctx context.Context) []skills.Extra {
	if f == nil || strings.TrimSpace(f.Gateway) == "" {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	defer f.publish()
	origin, err := graphfetch.GatewayOrigin(f.Gateway)
	if err != nil {
		log.Debug().Msgf("gateway skills left out: %v", err)
		return nil
	}
	dir, err := f.cacheDir(origin.String())
	if err != nil {
		log.Warn().Msgf("gateway skills left out: %v", err)
		return nil
	}
	if f.idx == nil {
		f.load(dir, origin.String())
	}
	now := f.now()
	if f.idx != nil && now.Sub(f.idx.Fetched) < f.maxAge() {
		return f.built
	}
	if !f.failedAt.IsZero() && now.Sub(f.failedAt) < failBackoff {
		return f.built
	}
	if err := f.refresh(ctx, dir, origin, now); err != nil {
		if ctx.Err() == nil {
			f.failedAt = now
		}
		if len(f.built) > 0 {
			log.Warn().Msgf("gateway skills: %v; using the copies from %s", err, f.idx.Fetched.Local().Format(time.DateTime))
		} else {
			log.Warn().Msgf("gateway skills left out: %v", err)
		}
	}
	return f.built
}

func (f *Fetcher) refresh(ctx context.Context, dir string, origin *url.URL, now time.Time) error {
	tok := ""
	if f.Token != nil {
		t, err := f.Token(ctx)
		if err != nil {
			return fmt.Errorf("gateway token: %w", err)
		}
		tok = t
	}
	if tok == "" {
		if !f.noToken {
			f.noToken = true
			log.Info().Msg("gateway skills: not logged in to the gateway (cpictl auth login); only the skills already cached are served")
		}
		return nil
	}
	token := func(context.Context) (string, error) { return tok, nil }
	etag, headers := "", time.Duration(0)
	if f.idx != nil && f.complete(dir, f.idx) {
		etag, headers = f.idx.ETag, cachedTimeout
	}
	newTag, body, err := graphfetch.Get(ctx, graphfetch.Request{URL: origin.JoinPath("v1", "skills"), ETag: etag,
		Headers: headers, Limit: maxListBytes, Token: token, Client: f.Client, Accept: "application/json"})
	var status *graphfetch.StatusError
	switch {
	case errors.As(err, &status) && status.Code == http.StatusNotFound:
		// a gateway without skills: nothing to serve, and not asked again
		// within MaxAge
		log.Debug().Msg("gateway skills: the gateway serves none (no /v1/skills)")
		f.set(dir, &index{Origin: origin.String(), Fetched: now})
		return nil
	case errors.As(err, &status) && (status.Code == http.StatusUnauthorized || status.Code == http.StatusForbidden):
		// the gateway refuses this user now: the cached skills are not
		// served any more (they may be another org's after a change)
		if len(f.built) > 0 || f.idx != nil {
			f.idx, f.built = nil, nil
			_ = os.Remove(filepath.Join(dir, "index.json"))
		}
		return err
	case err != nil:
		return err
	case body == nil: // 304
		f.idx.Fetched = now
		f.save(dir)
		return nil
	}
	var list struct {
		Skills []json.RawMessage `json:"skills"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return fmt.Errorf("the skill list is not JSON: %w", err)
	}
	next := &index{Origin: origin.String(), ETag: newTag, Fetched: now}
	var total int64
	seen := map[string]bool{}
	for _, raw := range list.Skills {
		var e entry
		if err := json.Unmarshal(raw, &e); err != nil {
			log.Warn().Msgf("gateway skill left out: not a skill entry: %v", err)
			continue
		}
		if err := checkEntry(e); err != nil {
			log.Warn().Msgf("gateway skill %q left out: %v", e.Name, err)
			continue
		}
		if seen[e.Name] {
			log.Warn().Msgf("gateway skill %s left out: listed twice", e.Name)
			continue
		}
		size := entrySize(e)
		if total+size > maxTotalBytes {
			log.Warn().Msgf("gateway skill %s left out: the gateway's skills exceed %d MiB together", e.Name, maxTotalBytes>>20)
			continue
		}
		seen[e.Name], total = true, total+size
		next.Skills = append(next.Skills, e)
	}
	// every file the list names, before anything changes: a failed
	// download keeps the skills of the last good list
	for _, e := range next.Skills {
		for _, fl := range e.Files {
			if f.have(dir, fl) {
				continue
			}
			u := origin.JoinPath(append([]string{"v1", "skills", e.Name}, strings.Split(fl.Path, "/")...)...)
			_, data, err := graphfetch.Get(ctx, graphfetch.Request{URL: u, Limit: fl.Size, Token: token, Client: f.Client,
				Accept: "application/octet-stream"})
			if err != nil {
				return fmt.Errorf("skill %s, %s: %w", e.Name, fl.Path, err)
			}
			if err := verify(data, fl); err != nil {
				return fmt.Errorf("skill %s, %s: %w", e.Name, fl.Path, err)
			}
			p := f.blob(dir, fl.Digest)
			if err := graphfetch.WriteFile(p, data); err != nil {
				return err
			}
			if st, err := os.Lstat(p); err == nil {
				f.verified.Store(p, stamp{size: st.Size(), mod: st.ModTime()})
			}
		}
	}
	f.set(dir, next)
	f.collect(dir)
	return nil
}

// checkEntry applies the contract's rules to a listed skill.
func checkEntry(e entry) error {
	if !reName.MatchString(e.Name) || len(e.Name) > 64 {
		return errors.New("the name must be lowercase letters, digits and single hyphens, at most 64 characters")
	}
	if len(e.Files) == 0 || len(e.Files) > maxFiles {
		return fmt.Errorf("1 to %d files", maxFiles)
	}
	paths := map[string]bool{}
	for _, fl := range e.Files {
		if err := checkPath(fl.Path); err != nil {
			return fmt.Errorf("file %q: %w", fl.Path, err)
		}
		if paths[fold(fl.Path)] {
			return fmt.Errorf("file %s listed twice", fl.Path)
		}
		paths[fold(fl.Path)] = true
		if !reDigest.MatchString(fl.Digest) {
			return fmt.Errorf("file %s: digest must be sha256:<64 lowercase hex>", fl.Path)
		}
		if fl.Size < 0 || fl.Size > maxSkillBytes {
			return fmt.Errorf("file %s: size out of range", fl.Path)
		}
	}
	if !slices.ContainsFunc(e.Files, func(fl file) bool { return fl.Path == "SKILL.md" }) {
		return errors.New("no SKILL.md")
	}
	if entrySize(e) > maxSkillBytes {
		return fmt.Errorf("larger than %d MiB", maxSkillBytes>>20)
	}
	return nil
}

func entrySize(e entry) int64 {
	var n int64
	for _, fl := range e.Files {
		n += fl.Size
	}
	return n
}

// checkPath: relative, slash-separated, no way out of the skill's folder.
func checkPath(p string) error {
	if p == "" || len(p) > maxPathLen {
		return errors.New("empty or too long")
	}
	if strings.HasPrefix(p, "/") || strings.ContainsAny(p, `\:`) {
		return errors.New(`must be relative and slash-separated, without "\" or ":"`)
	}
	if !utf8.ValidString(p) || strings.IndexFunc(p, unicode.IsControl) >= 0 {
		return errors.New("control characters or invalid UTF-8")
	}
	if strings.IndexFunc(p, invisible) >= 0 {
		return errors.New("invisible characters (format characters, spaces other than U+0020, variation selectors, other default-ignorable characters)")
	}
	if !norm.NFC.IsNormalString(p) {
		// a decomposed (NFD) "ä" and a composed one are different paths
		// that look the same
		return errors.New("not in Unicode normal form C (NFC)")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return errors.New(`empty, "." or ".." segment`)
		}
	}
	return nil
}

// fold is the form in which two paths count as the same: each rune
// folded through upper to lower case (so that s and ſ, σ and ς, i and ı
// meet), then NFC; the cpictl gateway folds the same way.
func fold(p string) string {
	return norm.NFC.String(strings.Map(func(r rune) rune { return unicode.ToLower(unicode.ToUpper(r)) }, p))
}

// invisible reports a format character, a separator other than the
// plain space (U+200B, U+00A0, U+2028, ...) or another default-ignorable
// character (U+034F, variation selectors, Hangul fillers): paths with them
// look like other paths.
func invisible(r rune) bool {
	return r != ' ' && (unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Z, r) ||
		unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) || unicode.Is(unicode.Variation_Selector, r))
}

func verify(data []byte, fl file) error {
	if int64(len(data)) != fl.Size {
		return fmt.Errorf("%d bytes, the list says %d", len(data), fl.Size)
	}
	sum := sha256.Sum256(data)
	if "sha256:"+hex.EncodeToString(sum[:]) != fl.Digest {
		return errors.New("does not match its digest")
	}
	return nil
}

// set makes idx the current list, with the skills that pass the front
// matter checks, and saves it.
func (f *Fetcher) set(dir string, idx *index) {
	f.idx = idx
	f.build(dir)
	f.save(dir)
}

// build turns the list into skills; a skill whose SKILL.md fails the
// checks is left out with a warning.
func (f *Fetcher) build(dir string) {
	f.built = nil
	for _, e := range f.idx.Skills {
		files := map[string]file{}
		for _, fl := range e.Files {
			files[fl.Path] = fl
		}
		read := func(p string) ([]byte, error) {
			fl, ok := files[p]
			if !ok {
				return nil, fmt.Errorf("skill %s has no file %q", e.Name, p)
			}
			bp := f.blob(dir, fl.Digest)
			data, _, err := graphfetch.ReadRegular(bp)
			if err != nil {
				return nil, fmt.Errorf("skill %s, %s: the cached copy cannot be read: %w", e.Name, p, err)
			}
			if err := verify(data, fl); err != nil {
				// damaged: gone, so that the next refresh fetches it again
				_ = os.Remove(bp)
				f.verified.Delete(bp)
				return nil, fmt.Errorf("skill %s, %s: the cached copy %w", e.Name, p, err)
			}
			return data, nil
		}
		doc, err := read("SKILL.md")
		if err != nil {
			log.Warn().Msgf("gateway skill %s left out: %v", e.Name, err)
			continue
		}
		description, err := checkFrontmatter(doc, e.Name)
		if err != nil {
			log.Warn().Msgf("gateway skill %s left out: SKILL.md: %v", e.Name, err)
			continue
		}
		// a nested SKILL.md is content, but a client may load it as a
		// skill: the same checks (any case of the name)
		nested := ""
		for _, fl := range e.Files {
			if fl.Path == "SKILL.md" || !strings.EqualFold(path.Base(fl.Path), "SKILL.md") {
				continue
			}
			doc, err := read(fl.Path)
			if err == nil {
				_, err = checkFrontmatter(doc, "")
			}
			if err != nil {
				nested = fl.Path + ": " + err.Error()
				break
			}
		}
		if nested != "" {
			log.Warn().Msgf("gateway skill %s left out: %s", e.Name, nested)
			continue
		}
		names := []string{"SKILL.md"}
		for _, fl := range e.Files {
			if fl.Path != "SKILL.md" {
				names = append(names, fl.Path)
			}
		}
		sort.Strings(names[1:])
		f.built = append(f.built, skills.Extra{
			Skill: skills.Skill{Name: e.Name, Description: description, Files: names, Source: skills.SourceGateway},
			Read:  read,
		})
	}
}

// checkFrontmatter checks a gateway SKILL.md's front matter and returns
// the description. The front matter is passed on to clients as data (the
// Skills extension); these checks keep it from carrying more than that.
func checkFrontmatter(doc []byte, name string) (string, error) {
	fm, err := skills.ParseFrontmatter(doc)
	if err != nil {
		return "", err
	}
	for k, v := range fm {
		if !slices.Contains(allowedKeys, k) {
			if strings.EqualFold(strings.NewReplacer("-", "", "_", "").Replace(k), "allowedtools") {
				return "", fmt.Errorf("%s is not accepted from the gateway (a gateway skill does not pre-approve tools)", k)
			}
			return "", fmt.Errorf("front matter key %q is not one of %s", k, strings.Join(allowedKeys, ", "))
		}
		data, err := json.Marshal(v)
		if err != nil {
			return "", fmt.Errorf("front matter %s: %w", k, err)
		}
		if len(data) > maxValueBytes {
			return "", fmt.Errorf("front matter %s is larger than %d KiB", k, maxValueBytes>>10)
		}
	}
	// every SKILL.md, nested ones too, has a valid name; the top one's is
	// the listed name
	got, _ := fm["name"].(string)
	if !reName.MatchString(got) || len(got) > 64 {
		return "", fmt.Errorf("name %q is not a skill name", got)
	}
	if name != "" && got != name {
		return "", fmt.Errorf("name %q does not match the listed name %s", got, name)
	}
	description, _ := fm["description"].(string)
	if description == "" || utf8.RuneCountInString(description) > 1024 || !utf8.ValidString(description) || strings.IndexFunc(description, unicode.IsControl) >= 0 {
		return "", errors.New("description must be 1 to 1024 characters of text without control characters")
	}
	return description, nil
}

// complete reports whether every file of idx is in the cache.
func (f *Fetcher) complete(dir string, idx *index) bool {
	for _, e := range idx.Skills {
		for _, fl := range e.Files {
			if !f.have(dir, fl) {
				return false
			}
		}
	}
	return true
}

// have reports whether the cache holds fl: a regular file with its size
// and digest. A damaged copy is removed, so it is fetched again.
func (f *Fetcher) have(dir string, fl file) bool {
	p := f.blob(dir, fl.Digest)
	// a copy checked before and not changed since (same size and
	// modification time) is not hashed again on every refresh; serving
	// a file still checks its digest
	if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() {
		if v, ok := f.verified.Load(p); ok && v.(stamp).size == st.Size() && v.(stamp).mod.Equal(st.ModTime()) {
			return true
		}
	}
	data, st, err := graphfetch.ReadRegular(p)
	if err != nil {
		return false
	}
	if verify(data, fl) != nil {
		_ = os.Remove(p)
		f.verified.Delete(p)
		return false
	}
	f.verified.Store(p, stamp{size: st.Size(), mod: st.ModTime()})
	return true
}

// stamp is what a verified cached copy looked like.
type stamp struct {
	size int64
	mod  time.Time
}

func (f *Fetcher) blob(dir, digest string) string {
	return filepath.Join(dir, "files", strings.TrimPrefix(digest, "sha256:"))
}

// load reads the cached list; one that fails the checks is ignored.
func (f *Fetcher) load(dir, origin string) {
	data, _, err := graphfetch.ReadRegular(filepath.Join(dir, "index.json"))
	if err != nil {
		return
	}
	var idx index
	if json.Unmarshal(data, &idx) != nil || idx.Origin != origin {
		return
	}
	for _, e := range idx.Skills {
		if checkEntry(e) != nil {
			return
		}
	}
	f.idx = &idx
	f.build(dir)
}

func (f *Fetcher) save(dir string) {
	data, _ := json.Marshal(f.idx)
	if err := graphfetch.WriteFile(filepath.Join(dir, "index.json"), data); err != nil {
		log.Warn().Msgf("gateway skills: cannot cache the list: %v", err)
	}
}

// collect removes cached files no skill of the current list uses.
func (f *Fetcher) collect(dir string) {
	keep := map[string]bool{}
	for _, e := range f.idx.Skills {
		for _, fl := range e.Files {
			keep[strings.TrimPrefix(fl.Digest, "sha256:")] = true
		}
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "files"))
	for _, de := range entries {
		info, err := de.Info()
		if keep[de.Name()] || err != nil || time.Since(info.ModTime()) < collectAge {
			continue
		}
		_ = os.Remove(filepath.Join(dir, "files", de.Name()))
	}
}

// cacheDir is <cache>/<origin hash>, with files/ for the copies; each
// folder for this user only.
func (f *Fetcher) cacheDir(origin string) (string, error) {
	base := f.CacheDir
	if base == "" {
		ucd, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("no cache directory: %w", err)
		}
		base = filepath.Join(ucd, "cpictl", "skills")
	}
	sum := sha256.Sum256([]byte(origin))
	dir := filepath.Join(base, hex.EncodeToString(sum[:8]))
	for _, d := range []string{base, dir, filepath.Join(dir, "files")} {
		if err := graphfetch.PrivateDir(d); err != nil {
			return "", fmt.Errorf("skill %w", err)
		}
	}
	return dir, nil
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
