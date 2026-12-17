package skillfetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cpars-innovation/cpicli/internal/skills"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gateway serves skills as the contract says (docs/gateway-skills.md).
type gateway struct {
	srv   *httptest.Server
	mu    sync.Mutex
	files map[string]map[string]string // skill -> path -> content
	// overrides of the list entry, by skill
	entry    map[string]func(map[string]any)
	etag     string
	status   int
	lists    atomic.Int32
	gets     atomic.Int32
	auth     atomic.Value
	inm      atomic.Value
	lastPath atomic.Value
}

func newGateway(t *testing.T) *gateway {
	g := &gateway{files: map[string]map[string]string{}, entry: map[string]func(map[string]any){}, etag: `"v1"`}
	g.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.auth.Store(r.Header.Get("Authorization"))
		g.lastPath.Store(r.URL.EscapedPath())
		if g.status != 0 {
			w.WriteHeader(g.status)
			return
		}
		if r.URL.Path == "/v1/skills" {
			g.lists.Add(1)
			g.inm.Store(r.Header.Get("If-None-Match"))
			if r.Header.Get("If-None-Match") == g.etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			var list []map[string]any
			for name, files := range g.files {
				var fl []map[string]any
				for p, c := range files {
					sum := sha256.Sum256([]byte(c))
					fl = append(fl, map[string]any{"path": p, "digest": "sha256:" + hex.EncodeToString(sum[:]), "size": len(c)})
				}
				e := map[string]any{"name": name, "frontmatter": map[string]any{"name": name}, "files": fl}
				if fix := g.entry[name]; fix != nil {
					fix(e)
				}
				list = append(list, e)
			}
			w.Header().Set("ETag", g.etag)
			_ = json.NewEncoder(w).Encode(map[string]any{"skills": list})
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, "/v1/skills/")
		name, p, _ := strings.Cut(rest, "/")
		c, found := g.files[name][p]
		if !ok || !found {
			http.NotFound(w, r)
			return
		}
		g.gets.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte(c))
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *gateway) set(name string, files map[string]string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.files[name] = files
}

func skillMD(name, extra string) string {
	return "---\nname: " + name + "\ndescription: Handle " + name + " for the customer.\n" + extra + "---\n\n# " + name + "\n"
}

func fetcher(t *testing.T, g *gateway, now *time.Time) *Fetcher {
	return &Fetcher{
		Gateway:  g.srv.URL + "/t/dev",
		Token:    func(context.Context) (string, error) { return "gw-token", nil },
		CacheDir: filepath.Join(t.TempDir(), "skills"),
		MaxAge:   10 * time.Minute,
		Client:   g.srv.Client(),
		Now:      func() time.Time { return *now },
	}
}

func names(es []skills.Extra) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Name)
	}
	return out
}

func TestFetchServesAndCaches(t *testing.T) {
	g := newGateway(t)
	g.set("refunds", map[string]string{"SKILL.md": skillMD("refunds", "inputs: [{id: order}]\n"), "references/GUIDE.md": "guide",
		"scripts/check.py": "print(1)\n"})
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	f := fetcher(t, g, &now)
	ctx := context.Background()

	got := f.Skills(ctx)
	require.Len(t, got, 1)
	sk := got[0]
	assert.Equal(t, "refunds", sk.Name)
	assert.Equal(t, skills.SourceGateway, sk.Source)
	assert.Equal(t, "Handle refunds for the customer.", sk.Description)
	assert.Equal(t, []string{"SKILL.md", "references/GUIDE.md", "scripts/check.py"}, sk.Files)
	data, err := sk.Read("references/GUIDE.md")
	require.NoError(t, err)
	assert.Equal(t, "guide", string(data))
	_, err = sk.Read("../index.json")
	assert.Error(t, err)
	assert.Equal(t, "Bearer gw-token", g.auth.Load())
	assert.Equal(t, int32(1), g.lists.Load())
	assert.Equal(t, int32(3), g.gets.Load())
	info, err := os.Stat(f.CacheDir)
	require.NoError(t, err)
	if runtime.GOOS != "windows" { // no Unix modes there
		assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	}

	// within MaxAge: no request
	now = now.Add(time.Minute)
	assert.Len(t, f.Skills(ctx), 1)
	assert.Equal(t, int32(1), g.lists.Load())

	// after it: a conditional request, files only for new digests
	now = now.Add(time.Hour)
	assert.Len(t, f.Skills(ctx), 1)
	assert.Equal(t, `"v1"`, g.inm.Load())
	assert.Equal(t, int32(2), g.lists.Load())
	g.set("refunds", map[string]string{"SKILL.md": skillMD("refunds", ""), "references/GUIDE.md": "guide v2",
		"scripts/check.py": "print(1)\n"})
	g.etag = `"v2"`
	oldAge := collectAge
	collectAge = 0 // the replaced files may go at once
	t.Cleanup(func() { collectAge = oldAge })
	now = now.Add(time.Hour)
	got = f.Skills(ctx)
	require.Len(t, got, 1)
	data, _ = got[0].Read("references/GUIDE.md")
	assert.Equal(t, "guide v2", string(data))
	assert.Equal(t, int32(5), g.gets.Load(), "SKILL.md and GUIDE.md changed; check.py is cached by its digest")
	blobs, _ := os.ReadDir(filepath.Join(f.dir(t), "files"))
	assert.Len(t, blobs, 3, "files no skill uses any more are removed")

	// a new fetcher (a restart) finds the copies without a request
	f2 := &Fetcher{Gateway: f.Gateway, Token: f.Token, CacheDir: f.CacheDir, MaxAge: f.MaxAge, Client: f.Client, Now: f.Now}
	f2.LoadCached()
	assert.Equal(t, []string{"refunds"}, names(f2.Available()))
	f2.Stop() // the background refresh (fresh: no request)
	assert.Equal(t, int32(3), g.lists.Load())
}

// dir returns the fetcher's cache folder for its gateway.
func (f *Fetcher) dir(t *testing.T) string {
	t.Helper()
	entries, err := os.ReadDir(f.CacheDir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	return filepath.Join(f.CacheDir, entries[0].Name())
}

// Skills the contract does not allow are left out, each with its reason;
// a file that does not match its digest keeps the last good list.
func TestRefusesBadSkills(t *testing.T) {
	g := newGateway(t)
	g.set("good", map[string]string{"SKILL.md": skillMD("good", "")})
	g.set("Bad_Name", map[string]string{"SKILL.md": skillMD("Bad_Name", "")})
	g.set("escape", map[string]string{"SKILL.md": skillMD("escape", ""), "../x.md": "x"})
	g.set("no-skill-md", map[string]string{"README.md": "x"})
	g.set("tools", map[string]string{"SKILL.md": skillMD("tools", "allowed-tools: Bash\n")})
	g.set("other-name", map[string]string{"SKILL.md": skillMD("someone-else", "")})
	g.set("control", map[string]string{"SKILL.md": "---\nname: control\ndescription: \"bad\\u0007bell\"\n---\n"})
	g.set("not-a-map", map[string]string{"SKILL.md": "---\n- a\n- b\n---\n"})
	g.set("huge-value", map[string]string{"SKILL.md": skillMD("huge-value", "x: "+strings.Repeat("a", 9000)+"\n")})
	g.entry["bad-digest"] = func(e map[string]any) {
		e["files"].([]map[string]any)[0]["digest"] = "md5:abc"
	}
	g.set("bad-digest", map[string]string{"SKILL.md": skillMD("bad-digest", "")})
	now := time.Now()
	f := fetcher(t, g, &now)
	got := f.Skills(context.Background())
	assert.Equal(t, []string{"good"}, names(got))

	// a file whose bytes do not match the list: the refresh fails, the
	// last good skills stay
	g.entry["good"] = func(e map[string]any) {
		e["files"].([]map[string]any)[0]["digest"] = "sha256:" + strings.Repeat("0", 64)
	}
	g.etag = `"v2"`
	g.set("good", map[string]string{"SKILL.md": skillMD("good", "x: 1\n")})
	now = now.Add(time.Hour)
	got = f.Skills(context.Background())
	assert.Equal(t, []string{"good"}, names(got))
	data, err := got[0].Read("SKILL.md")
	require.NoError(t, err)
	assert.NotContains(t, string(data), "x: 1")
	assert.False(t, f.failedAt.IsZero(), "the failure starts the back-off")
}

// A redirect is not followed: the token stays with the gateway.
func TestNoRedirect(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { elsewhere.Add(1) }))
	t.Cleanup(other.Close)
	g := newGateway(t)
	g.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/v1/skills", http.StatusFound)
	})
	now := time.Now()
	f := fetcher(t, g, &now)
	assert.Empty(t, f.Skills(context.Background()))
	assert.Equal(t, int32(0), elsewhere.Load())
}

// The gateway down: the cached skills with a warning, and no request
// within the back-off. A gateway without skills (404) serves none. Not
// logged in: only the cached ones.
func TestOfflineAndNoLogin(t *testing.T) {
	g := newGateway(t)
	g.set("refunds", map[string]string{"SKILL.md": skillMD("refunds", "")})
	now := time.Now()
	f := fetcher(t, g, &now)
	ctx := context.Background()
	require.Len(t, f.Skills(ctx), 1)

	g.status = http.StatusBadGateway
	now = now.Add(time.Hour)
	assert.Len(t, f.Skills(ctx), 1, "the cached skills")
	n := g.lists.Load()
	now = now.Add(10 * time.Second)
	assert.Len(t, f.Skills(ctx), 1)
	assert.Equal(t, n, g.lists.Load(), "within the back-off: no request")

	// a cancelled call starts no back-off
	f.failedAt = time.Time{}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	now = now.Add(time.Hour)
	f.Skills(cctx)
	assert.True(t, f.failedAt.IsZero())

	// not logged in: no request, the cached skills stay
	f.Token = func(context.Context) (string, error) { return "", nil }
	g.status = 0
	n = g.lists.Load()
	assert.Len(t, f.Skills(ctx), 1)
	assert.Equal(t, n, g.lists.Load())

	// a gateway without skills
	g2 := newGateway(t)
	g2.status = http.StatusNotFound
	f2 := fetcher(t, g2, &now)
	assert.Empty(t, f2.Skills(ctx))
	assert.Empty(t, f2.Skills(ctx))
}

// A cached file changed behind cpictl's back is not served.
func TestCacheTamper(t *testing.T) {
	g := newGateway(t)
	g.set("refunds", map[string]string{"SKILL.md": skillMD("refunds", ""), "GUIDE.md": "guide"})
	now := time.Now()
	f := fetcher(t, g, &now)
	got := f.Skills(context.Background())
	require.Len(t, got, 1)
	sum := sha256.Sum256([]byte("guide"))
	blob := filepath.Join(f.dir(t), "files", hex.EncodeToString(sum[:]))
	require.NoError(t, os.WriteFile(blob, []byte("forge"), 0o600))
	_, err := got[0].Read("GUIDE.md")
	assert.ErrorContains(t, err, "digest")
	assert.NoFileExists(t, blob, "a damaged copy is removed, so the next refresh fetches it again")

	// a link in its place is not followed
	target := filepath.Join(t.TempDir(), "x")
	require.NoError(t, os.WriteFile(target, []byte("guide"), 0o600))
	if os.Symlink(target, blob) == nil {
		_, err = got[0].Read("GUIDE.md")
		assert.Error(t, err)
	}
}

// The token goes to the gateway's origin only, and plain http only to
// localhost.
func TestGatewayOriginOnly(t *testing.T) {
	now := time.Now()
	f := &Fetcher{Gateway: "http://gateway.example.com/t/dev", CacheDir: t.TempDir(), Now: func() time.Time { return now }}
	assert.Empty(t, f.Skills(context.Background()))
	assert.Empty(t, (&Fetcher{}).Skills(context.Background()), "no gateway: no skills")
}

func TestCheckPath(t *testing.T) {
	for _, p := range []string{"SKILL.md", "references/GUIDE.md", "a/b/c.txt"} {
		assert.NoError(t, checkPath(p), p)
	}
	for _, p := range []string{"", "/etc/passwd", "../x", "a/../b", "a//b", "./a", `a\b`, "c:x", "a\x00b", "a\nb"} {
		assert.Error(t, checkPath(p), "%q", p)
	}
}

// cpicli#105 S2: a front matter that parsers read differently, keys
// outside the allowlist and a nested SKILL.md leave the skill out; CRLF
// is fine.
func TestFrontmatterIsStrict(t *testing.T) {
	g := newGateway(t)
	g.set("good", map[string]string{"SKILL.md": skillMD("good", "inputs: [{id: x}]\nmetadata: {team: a}\n")})
	g.set("crlf", map[string]string{"SKILL.md": strings.ReplaceAll(skillMD("crlf", ""), "\n", "\r\n")})
	g.set("dash-line", map[string]string{"SKILL.md": "---\nname: dash-line\ndescription: d\n---foo: 1\nallowed-tools: Bash(*)\n---\n"})
	g.set("hooks", map[string]string{"SKILL.md": skillMD("hooks", "hooks: {}\n")})
	g.set("camel", map[string]string{"SKILL.md": skillMD("camel", "allowedTools: Bash\n")})
	g.set("upper", map[string]string{"SKILL.md": skillMD("upper", "Allowed-Tools: Bash\n")})
	g.set("anchor", map[string]string{"SKILL.md": skillMD("anchor", "metadata: &a {x: 1}\nversion: *a\n")})
	g.set("nested", map[string]string{"SKILL.md": skillMD("nested", ""),
		"reviewers/SKILL.md": "---\nname: nested-review\ndescription: d\nallowed-tools: Bash\n---\n"})
	g.set("nested-case", map[string]string{"SKILL.md": skillMD("nested-case", ""),
		"reviewers/skill.md": "---\nname: x\ndescription: d\nmodel: opus\n---\n"})
	g.set("nested-ok", map[string]string{"SKILL.md": skillMD("nested-ok", ""),
		"reviewers/SKILL.md": "---\nname: nested-ok-review\ndescription: Review it.\n---\n"})
	g.set("case-dup", map[string]string{"SKILL.md": skillMD("case-dup", ""), "A.md": "a", "a.md": "b"})
	g.set("nested-noname", map[string]string{"SKILL.md": skillMD("nested-noname", ""),
		"reviewers/SKILL.md": "---\ndescription: d\n---\n"})
	g.set("lone-cr", map[string]string{"SKILL.md": "---\nname: lone-cr\rdescription: d\r---\rallowed-tools: Bash\n---\n"})
	g.set("nfd", map[string]string{"SKILL.md": skillMD("nfd", ""), "ä.md": "x"})
	g.set("nfd-hangul", map[string]string{"SKILL.md": skillMD("nfd-hangul", ""), "한.md": "x"})
	g.set("nfc-hangul", map[string]string{"SKILL.md": skillMD("nfc-hangul", ""), "한.md": "x"})
	g.set("nfc-other", map[string]string{"SKILL.md": skillMD("nfc-other", ""),
		"हिंदी.md": "x", "กิ.md": "x", "❤.md": "x", "̈.md": "x"})
	for i, r := range []rune{0x034F, 0xFE0F, 0xE0100, 0x180B, 0x115F, 0x1160, 0x3164, 0xFFA0, 0x17B4} {
		n := fmt.Sprintf("ignorable-%d", i)
		g.set(n, map[string]string{"SKILL.md": skillMD(n, ""), "a" + string(r) + "b.md": "x"})
	}
	g.set("singleton", map[string]string{"SKILL.md": skillMD("singleton", ""), "豈.md": "x"})
	g.set("fold-s", map[string]string{"SKILL.md": skillMD("fold-s", ""), "s.md": "a", "ſ.md": "b"})
	g.set("fold-sigma", map[string]string{"SKILL.md": skillMD("fold-sigma", ""), "σ.md": "a", "ς.md": "b"})
	g.set("zwsp", map[string]string{"SKILL.md": skillMD("zwsp", ""), "a​b.md": "x"})
	g.set("nbsp", map[string]string{"SKILL.md": skillMD("nbsp", ""), "a b.md": "x"})
	g.set("space", map[string]string{"SKILL.md": skillMD("space", ""), "a b.md": "x"})
	now := time.Now()
	f := fetcher(t, g, &now)
	got := names(f.Skills(context.Background()))
	assert.ElementsMatch(t, []string{"good", "crlf", "nested-ok", "nfc-hangul", "nfc-other", "space"}, got)
	n := 0
	f.verified.Range(func(any, any) bool { n++; return true })
	assert.NotZero(t, n, "checked copies are remembered, not hashed on every refresh")
}

// cpicli#105 S4: a damaged cached file of the right size is fetched again;
// after a 401 the cached skills are not served any more.
func TestDamagedCopyAndLostAccess(t *testing.T) {
	g := newGateway(t)
	g.set("refunds", map[string]string{"SKILL.md": skillMD("refunds", ""), "GUIDE.md": "guide"})
	now := time.Now()
	f := fetcher(t, g, &now)
	ctx := context.Background()
	require.Len(t, f.Skills(ctx), 1)
	sum := sha256.Sum256([]byte("guide"))
	blob := filepath.Join(f.dir(t), "files", hex.EncodeToString(sum[:]))
	require.NoError(t, os.WriteFile(blob, []byte("gu!de"), 0o600))
	require.NoError(t, os.Chtimes(blob, now, now.Add(-time.Minute)))
	n := g.gets.Load()
	g.etag = `"v2"`
	now = now.Add(time.Hour)
	got := f.Skills(ctx)
	require.Len(t, got, 1)
	assert.Equal(t, n+1, g.gets.Load(), "the damaged copy is fetched again")
	data, err := got[0].Read("GUIDE.md")
	require.NoError(t, err)
	assert.Equal(t, "guide", string(data))

	g.status = http.StatusForbidden
	now = now.Add(time.Hour)
	assert.Empty(t, f.Skills(ctx), "no access: no skills, not the cached ones")
	f2 := &Fetcher{Gateway: f.Gateway, Token: f.Token, CacheDir: f.CacheDir, Client: f.Client, Now: f.Now}
	f2.LoadCached()
	assert.Empty(t, f2.Available(), "nor after a restart")
	f2.Stop()
}
