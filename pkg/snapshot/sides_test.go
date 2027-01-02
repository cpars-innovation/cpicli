package snapshot

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cpars-innovation/cpicli/pkg/content"
)

const script, mf, params = "src/main/resources/script/a.groovy", "META-INF/MANIFEST.MF", "src/main/resources/parameters.prop"

func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCompareSides(t *testing.T) {
	manifest := func(v string) string { return "Manifest-Version: 1.0\nBundle-Version: " + v + "\n" }
	// as the tenant sends it, and as the snapshot wrote it
	tenant := map[string]string{mf: manifest("1.0.2"), script: "a\r\nb\r\n", params: "#Thu Oct 08 14:11:02 UTC 2026\nB=2\nA=1\n"}
	repo := map[string]string{mf: manifest("1.0.2"), script: "a\nb\n", params: "A=1\nB=2\n"}
	with := func(m map[string]string, name, text string) map[string]string {
		m = maps.Clone(m)
		m[name] = text
		return m
	}
	tree, err := content.TreeHash(folder(t, repo))
	if err != nil {
		t.Fatal(err)
	}
	last := &ArtifactState{Version: "1.0.2", FilesHash: tree}

	for name, c := range map[string]struct {
		tenant, repo map[string]string
		version      string
		last         *ArtifactState
		want         string
		files        []string
	}{
		"equal":                      {tenant, repo, "1.0.2", last, ChangedNone, nil},
		"equal without a state":      {tenant, repo, "1.0.2", nil, ChangedNone, nil},
		"CRLF in the repository":     {tenant, with(repo, script, "a\r\nb\r\n"), "1.0.2", last, ChangedNone, nil},
		"script on the tenant":       {with(tenant, script, "c"), repo, "1.0.3", last, ChangedTenant, []string{script}},
		"a draft on the tenant":      {with(tenant, script, "c"), repo, "Active", last, ChangedTenant, []string{script}},
		"a value on the tenant":      {with(tenant, params, "A=1\nB=3\n"), repo, "1.0.2", last, ChangedTenant, []string{params}},
		"only a new version":         {with(tenant, mf, manifest("1.0.3")), repo, "1.0.3", last, ChangedTenant, nil},
		"a file in the repository":   {tenant, with(repo, "src/main/resources/xsd/n.xsd", "<x/>"), "1.0.2", last, ChangedRepo, []string{"src/main/resources/xsd/n.xsd"}},
		"a higher version in Git":    {tenant, with(repo, mf, manifest("1.1.0")), "1.0.2", last, ChangedNone, nil},
		"a value in Git":             {tenant, with(repo, params, "A=1\nB=3\n"), "1.0.2", last, ChangedRepo, []string{params}},
		"values on both":             {with(tenant, params, "A=5\nB=2\n"), with(repo, params, "A=1\nB=3\n"), "1.0.2", last, ChangedBoth, []string{params}},
		"both":                       {with(tenant, script, "c"), with(repo, script, "d"), "1.0.3", last, ChangedBoth, []string{script}},
		"both, now the same":         {with(tenant, script, "c"), with(repo, script, "c"), "1.0.2", last, ChangedNone, nil},
		"different without a state":  {tenant, with(repo, script, "d"), "1.0.2", nil, ChangedUnknown, []string{script}},
		"state of an older snapshot": {tenant, with(repo, script, "d"), "1.0.2", &ArtifactState{Version: "1.0.2"}, ChangedUnknown, []string{script}},
	} {
		got, err := CompareSides(folder(t, c.tenant), folder(t, c.repo), c.version, c.last)
		if err != nil {
			t.Fatal(name, err)
		}
		if got.Changed != c.want || !slices.Equal(got.Files, c.files) {
			t.Errorf("%s: %s %v, want %s %v", name, got.Changed, got.Files, c.want, c.files)
		}
	}
}

func TestBlobID(t *testing.T) {
	// git hash-object of a file with "hello\n"
	if got := content.BlobID([]byte("hello\n")); got != "ce013625030ba8dba906f756967f9e9ca394464a" {
		t.Error(got)
	}
}
