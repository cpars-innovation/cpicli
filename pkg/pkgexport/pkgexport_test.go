package pkgexport

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"testing"

	"github.com/cpars-innovation/cpicli/internal/depcheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type file struct{ name, content string }

func zipped(t *testing.T, files ...file) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, f := range files {
		w, err := zw.Create(f.name)
		require.NoError(t, err)
		_, _ = w.Write([]byte(f.content))
	}
	require.NoError(t, zw.Close())
	return b.Bytes()
}

func index(t *testing.T, rs ...map[string]any) file {
	t.Helper()
	b, err := json.Marshal(map[string]any{"resources": rs})
	require.NoError(t, err)
	return file{"resources.cnt", base64.StdEncoding.EncodeToString(b)}
}

func flow(change map[string]any) map[string]any {
	r := map[string]any{"id": "r1", "uniqueId": "F", "resourceType": "IFlow", "semanticVersion": "1.0.1", "modifiedAt": 1792142911975,
		"privilegeState": "EDIT_ALLOWED", "isRestricted": false,
		"additionalAttributes": map[string]any{"Description": map[string]any{"attributeValues": []string{" a: ä \\ 😀\nb"}}}}
	for k, v := range change {
		r[k] = v
	}
	return r
}

func TestBlocked(t *testing.T) {
	sap := []byte(`{"error":{"code":"Forbidden","message":{"lang":"en","value":"The integration content cannot be downloaded due to security restrictions. For more information and instructions on how to request temporary access, see SAP Note 3869706."}}}`)
	assert.True(t, Blocked(http.StatusForbidden, sap))
	assert.False(t, Blocked(http.StatusBadRequest, sap))
	assert.False(t, Blocked(http.StatusForbidden, []byte(`{"error":{"code":"scope","message":{"value":"refused"}}}`)), "a missing role or a scope refusal is no block")
	assert.False(t, IsBlocked(errors.New("x")))
}

func TestExtract(t *testing.T) {
	content := file{"r1_content", string(zipped(t, file{"META-INF/MANIFEST.MF", "M"}))}
	want := wanted{"Integration", "F", "1.0.1", "1792142911975"}
	pkg := map[string]any{"id": "p", "uniqueId": "F", "resourceType": "ContentPackage"}

	out, err := extract(zipped(t, index(t, pkg, flow(nil)), content), want)
	require.NoError(t, err, "a package with the ID of its flow")
	zr, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	require.NoError(t, err)
	b, err := fs.ReadFile(zr, "META-INF/MANIFEST.MF")
	require.NoError(t, err)
	assert.Equal(t, "M", string(b))
	b, err = fs.ReadFile(zr, "metainfo.prop")
	require.NoError(t, err)
	assert.Equal(t, `description=\ a\: \u00E4 \\ \uD83D\uDE00\nb`+"\n", string(b))

	for name, c := range map[string]struct {
		export []byte
		stale  bool
		msg    string
	}{
		"not a zip":        {[]byte("x"), false, "package export"},
		"no index":         {zipped(t, content), false, "no resources.cnt"},
		"two indexes":      {zipped(t, index(t, flow(nil)), index(t, flow(nil)), content), false, "more than one resources.cnt"},
		"two contents":     {zipped(t, index(t, flow(nil)), content, content), false, "more than one r1_content"},
		"listed twice":     {zipped(t, index(t, flow(nil), flow(map[string]any{"id": "r2"})), content), false, "more than once"},
		"missing":          {zipped(t, index(t, pkg), content), true, "not in it"},
		"other type":       {zipped(t, index(t, flow(map[string]any{"resourceType": "ScriptCollection"})), content), false, "as ScriptCollection"},
		"restricted":       {zipped(t, index(t, flow(map[string]any{"isRestricted": true})), content), false, "restricted"},
		"configure only":   {zipped(t, index(t, flow(map[string]any{"privilegeState": "CONFIGURE_ONLY"})), content), false, "restricted"},
		"other version":    {zipped(t, index(t, flow(map[string]any{"semanticVersion": "1.0.0"})), content), true, "current state"},
		"changed since":    {zipped(t, index(t, flow(map[string]any{"modifiedAt": 1792142911974})), content), true, "current state"},
		"no content entry": {zipped(t, index(t, flow(nil))), false, "no r1_content"},
	} {
		_, err := extract(c.export, want)
		require.ErrorContains(t, err, c.msg, name)
		assert.Equal(t, c.stale, errors.Is(err, errStale), name)
	}
}

// The tenant writes folder entries with a (deflated, empty) payload, which
// zip.Writer refuses to copy.
func TestFolderEntries(t *testing.T) {
	archive := bytes.ReplaceAll(zipped(t, file{"dir_", ""}, file{"a", "A"}), []byte("dir_"), []byte("dir/"))
	out, err := withDescription(archive, "d")
	require.NoError(t, err)
	zr, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	require.NoError(t, err)
	assert.Len(t, zr.File, 2)
	b, err := fs.ReadFile(zr, "a")
	require.NoError(t, err)
	assert.Equal(t, "A", string(b))
}

type tenantError string

func (e tenantError) Error() string         { return "HTTP 500" }
func (e tenantError) TenantMessage() string { return string(e) }

func TestDraftError(t *testing.T) {
	const head = "Package export failed. It contains the following artifacts are in draft state: [ "
	assert.NoError(t, draftError("P", tenantError("a flow in draft state [ {Name=x} ]")))
	assert.NoError(t, draftError("P", errors.New("x")))
	assert.EqualError(t, draftError("P", tenantError(head+"{Type=IFlow, Name=A\x1b[31m\nb}, {Type=IFlow, Name=C} ]")),
		"SAP does not export package P while it contains drafts (A[31mb, C): save them as a version, then retry")
	many := draftError("P", tenantError(head+strings.Repeat("{Name="+strings.Repeat("n", 500)+"}", 1000)+" ]"))
	assert.ErrorContains(t, many, "and 990 more")
	assert.Less(t, len(many.Error()), 1500)
}

func TestMillis(t *testing.T) {
	for in, want := range map[string]string{"1792142911975": "1792142911975", "/Date(1792142911975)/": "1792142911975",
		"/Date(1792142911975+0000)/": "1792142911975", "": "", "2026-12-01": ""} {
		assert.Equal(t, want, millis(in), in)
	}
}

func TestCache(t *testing.T) {
	modified, version, exports := "1", "1.0.0", 0
	get := func(_ context.Context, path string) ([]byte, error) {
		if strings.HasSuffix(path, "/$value") {
			exports++
			assert.Equal(t, "/api/v1/IntegrationPackages('P%20%27%27x')/$value", path)
			return zipped(t, index(t, flow(map[string]any{"modifiedAt": json.Number(modified), "semanticVersion": version})),
				file{"r1_content", string(zipped(t, file{"v", modified}))}), nil
		}
		return []byte(`{"d":{"Version":"` + version + `","PackageId":"P 'x","ModifiedAt":"` + modified + `"}}`), nil
	}
	c := &Cache{}
	read := func() string {
		b, err := c.Artifact(context.Background(), get, "Integration", "F", "active")
		require.NoError(t, err)
		zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		require.NoError(t, err)
		v, err := fs.ReadFile(zr, "v")
		require.NoError(t, err)
		return string(v)
	}
	assert.Equal(t, "1", read())
	assert.Equal(t, "1", read())
	assert.Equal(t, 1, exports, "kept")
	modified = "2"
	assert.Equal(t, "2", read(), "changed without a new version: exported again")
	assert.Equal(t, 2, exports)

	c.Clear()
	assert.Equal(t, "2", read())
	assert.Equal(t, 3, exports, "a write to the tenant clears it")

	_, err := c.Artifact(context.Background(), get, "Integration", "F", "0.9.0")
	require.ErrorContains(t, err, "only the current version")

	for i := range maxKept + 2 {
		c.entry(string(rune('a' + i)))
	}
	assert.Len(t, c.entries, maxKept)
	assert.Len(t, c.order, maxKept)
	c.drop(c.order[0], c.entries[c.order[0]])
	assert.Len(t, c.entries, maxKept-1)
	assert.Len(t, c.order, maxKept-1)
}

// The access scope depends on this package: the standard library only.
func TestDependencies(t *testing.T) {
	depcheck.Allow(t, ".", "github.com/cpars-innovation/cpicli/pkg/pkgexport")
}
