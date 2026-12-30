// Package pkgexport reads designtime artifacts from the export of their
// integration package (GET IntegrationPackages('<id>')/$value). cpictl uses
// it when the tenant blocks the download of a single artifact (SAP Note
// 3869706).
package pkgexport

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
)

// Note is the SAP Note that describes the block and how to request access.
const Note = "3869706"

const (
	maxIndex    = 64 << 20  // resources.cnt
	maxArtifact = 512 << 20 // one artifact's archive
	maxKept     = 4         // package exports a Cache holds
	maxKeptSize = 128 << 20 // a larger export is used once and not kept
	maxDrafts   = 10        // names in a DraftError's message
	maxName     = 100       // runes of such a name
)

// keepFor is how long a Cache holds an export (memory; whether it is still
// current is checked on every use).
var keepFor = 2 * time.Minute

// Blocked reports whether an answer to an artifact download is SAP's block of
// the Integration Content download API.
func Blocked(status int, body []byte) bool {
	return status == http.StatusForbidden &&
		(bytes.Contains(body, []byte("SAP Note "+Note)) || bytes.Contains(body, []byte("content cannot be downloaded due to security restrictions")))
}

// IsBlocked reports whether err is (or wraps) an error that says so through
// DownloadBlocked() bool, as httpclnt.HTTPError does.
func IsBlocked(err error) bool {
	var b interface{ DownloadBlocked() bool }
	return errors.As(err, &b) && b.DownloadBlocked()
}

// BlockedError is returned when the download is blocked and the package
// export could not replace it. It wraps both errors, the block first.
type BlockedError struct{ Block, Export error }

func (e *BlockedError) Error() string {
	return fmt.Sprintf("SAP blocks the download of integration content on this tenant (SAP Note %s; temporary access: support case, component LOD-HCI-PI-OPS), "+
		"and the package export could not be used instead: %v", Note, e.Export)
}

func (e *BlockedError) Unwrap() []error { return []error{e.Block, e.Export} }

// Get reads a tenant API path (Accept: application/json, the tenant's
// default is XML) and returns the body of a 200 answer.
type Get func(ctx context.Context, path string) ([]byte, error)

// Cache reads artifacts from package exports and keeps the last exports, so
// that reading every artifact of a package exports it once. A kept export is
// used only for an artifact whose version and last change it matches. Use one
// per tenant and identity. The zero value is ready.
type Cache struct {
	mu      sync.Mutex
	entries map[string]*entry
	order   []string // oldest first
}

type entry struct {
	mu   sync.Mutex
	data []byte
	// draft is the tenant's refusal because of drafts, repeated until
	// draftUntil instead of asking again for every artifact of the package.
	draft      error
	draftUntil time.Time
}

// draftFor is short: a draft saved as a version must not stay an error.
var draftFor = 10 * time.Second

// DraftError is the tenant's refusal to export a package that contains
// drafts: none of its artifacts can be read then.
type DraftError struct {
	Package string
	Drafts  []string // names, as the tenant reports them
	Err     error
}

func (e *DraftError) Error() string {
	names := strings.Join(e.Drafts[:min(len(e.Drafts), maxDrafts)], ", ")
	if n := len(e.Drafts) - maxDrafts; n > 0 {
		names += fmt.Sprintf(" and %d more", n)
	}
	return fmt.Sprintf("SAP does not export package %s while it contains drafts (%s): save them as a version, then retry", plain(e.Package), names)
}

func (e *DraftError) Unwrap() error { return e.Err }

// plain makes a name from the tenant safe to print: no control characters,
// at most maxName runes.
func plain(s string) string {
	r := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s))
	if len(r) > maxName {
		return string(r[:maxName]) + "…"
	}
	return string(r)
}

var reDraft = regexp.MustCompile(`Name=([^}]*)\}`)

// draftError turns the tenant's draft refusal into a DraftError; nil for any
// other error. err reports the tenant's message through TenantMessage()
// string, as httpclnt.HTTPError does.
func draftError(pkg string, err error) error {
	var m interface{ TenantMessage() string }
	if !errors.As(err, &m) {
		return nil
	}
	head, list, ok := strings.Cut(m.TenantMessage(), "[")
	if !ok || !strings.HasPrefix(head, "Package export failed") || !strings.Contains(head, "in draft state") {
		return nil
	}
	d := &DraftError{Package: pkg, Err: err}
	for _, n := range reDraft.FindAllStringSubmatch(list, -1) {
		d.Drafts = append(d.Drafts, plain(n[1]))
	}
	return d
}

var errStale = errors.New("the package export does not hold the artifact's current state")

// Artifact returns the archive of an artifact's current version. version is
// "active" or that version: an export holds no other.
func (c *Cache) Artifact(ctx context.Context, get Get, artifactType, id, version string) ([]byte, error) {
	b, err := get(ctx, "/api/v1/"+artifactType+"DesigntimeArtifacts(Id="+key(id)+",Version='active')")
	if err != nil {
		return nil, err
	}
	var entity struct {
		D struct{ Version, PackageId, ModifiedAt string } `json:"d"`
	}
	if err := json.Unmarshal(b, &entity); err != nil {
		return nil, fmt.Errorf("designtime details of %s: %w", id, err)
	}
	want := wanted{artifactType: artifactType, id: id, version: entity.D.Version, modified: millis(entity.D.ModifiedAt)}
	if entity.D.PackageId == "" || want.version == "" {
		return nil, fmt.Errorf("the tenant does not report the package and version of %s", id)
	}
	if version != "" && version != "active" && version != want.version {
		return nil, fmt.Errorf("a package export holds only the current version of %s (%s), not %s", id, want.version, version)
	}

	e := c.entry(entity.D.PackageId)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.data != nil && want.modified != "" { // without a last change nothing tells whether it is current
		if out, err := extract(e.data, want); !errors.Is(err, errStale) {
			return out, err
		}
	}
	if e.draft != nil && time.Now().Before(e.draftUntil) {
		return nil, e.draft
	}
	data, err := get(ctx, "/api/v1/IntegrationPackages("+key(entity.D.PackageId)+")/$value")
	if err != nil {
		if d := draftError(entity.D.PackageId, err); d != nil {
			e.draft, e.draftUntil = d, time.Now().Add(draftFor)
			return nil, d
		}
		return nil, err
	}
	e.data, e.draft = nil, nil
	if len(data) <= maxKeptSize {
		e.data = data
	}
	return extract(data, want)
}

func (c *Cache) entry(pkg string) *entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.entries[pkg]; e != nil { // the latest used last
		i := slices.Index(c.order, pkg)
		c.order = append(slices.Delete(c.order, i, i+1), pkg)
		return e
	}
	if c.entries == nil {
		c.entries = map[string]*entry{}
	}
	if len(c.order) >= maxKept {
		delete(c.entries, c.order[0])
		c.order = c.order[1:]
	}
	e := &entry{}
	c.entries[pkg] = e
	c.order = append(c.order, pkg)
	time.AfterFunc(keepFor, func() { c.drop(pkg, e) })
	return e
}

// Clear forgets every kept export (after a write to the tenant).
func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries, c.order = nil, nil
}

func (c *Cache) drop(pkg string, e *entry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries[pkg] != e {
		return
	}
	delete(c.entries, pkg)
	for i, p := range c.order {
		if p == pkg {
			c.order = append(c.order[:i:i], c.order[i+1:]...)
			break
		}
	}
}

type wanted struct{ artifactType, id, version, modified string }

// resource is an entry of an export's index (resources.cnt).
type resource struct {
	ID              string      `json:"id"`
	UniqueID        string      `json:"uniqueId"`
	ResourceType    string      `json:"resourceType"`
	SemanticVersion string      `json:"semanticVersion"`
	ModifiedAt      json.Number `json:"modifiedAt"`
	PrivilegeState  string      `json:"privilegeState"`
	IsRestricted    bool        `json:"isRestricted"`
	Attributes      map[string]struct {
		Values []string `json:"attributeValues"`
	} `json:"additionalAttributes"`
}

// extract returns the archive of one artifact from a package export. An index
// that is ambiguous is an error, never a guess.
func extract(export []byte, want wanted) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(export), int64(len(export)))
	if err != nil {
		return nil, fmt.Errorf("package export: %w", err)
	}
	encoded, err := readEntry(zr, "resources.cnt", maxIndex)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil {
		return nil, fmt.Errorf("package export: resources.cnt: %w", err)
	}
	var index struct {
		Resources []resource `json:"resources"`
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		return nil, fmt.Errorf("package export: resources.cnt: %w", err)
	}
	var found *resource
	for i, r := range index.Resources {
		// a package may have the ID of one of its artifacts
		if r.UniqueID != want.id || r.ResourceType == "ContentPackage" {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("the package export lists %s more than once", want.id)
		}
		found = &index.Resources[i]
	}
	switch {
	case found == nil:
		return nil, fmt.Errorf("%w: %s is not in it", errStale, want.id)
	case !sameType(found.ResourceType, want.artifactType):
		return nil, fmt.Errorf("the package export lists %s as %s, not as %s", want.id, found.ResourceType, want.artifactType)
	case found.IsRestricted || found.PrivilegeState != "EDIT_ALLOWED":
		return nil, fmt.Errorf("%s is restricted content of its publisher (configure only)", want.id)
	case found.SemanticVersion != want.version || (want.modified != "" && found.ModifiedAt.String() != want.modified):
		return nil, fmt.Errorf("%w: %s has version %s in it, %s on the tenant (a draft, or changed meanwhile: save it as a version and retry)",
			errStale, want.id, found.SemanticVersion, want.version)
	}
	content, err := readEntry(zr, found.ID+"_content", maxArtifact)
	if err != nil {
		return nil, err
	}
	if want.artifactType == "ValueMapping" { // its download has no metainfo.prop
		return content, nil
	}
	return withDescription(content, strings.Join(found.Attributes["Description"].Values, ""))
}

// sameType compares an index's resource type with an artifact type. Only
// IFlow is confirmed on a tenant; a name cpictl does not know is accepted for
// the types other than Integration (the ID is unique).
func sameType(resource, artifact string) bool {
	switch resource {
	case "IFlow":
		return artifact == "Integration"
	case "ValueMapping", "MessageMapping", "ScriptCollection":
		return artifact == resource
	}
	return artifact != "Integration"
}

// readEntry reads the only entry of that name.
func readEntry(zr *zip.Reader, name string, limit int64) ([]byte, error) {
	var f *zip.File
	for _, e := range zr.File {
		if e.Name != name {
			continue
		}
		if f != nil {
			return nil, fmt.Errorf("package export: more than one %s", name)
		}
		f = e
	}
	if f == nil {
		return nil, fmt.Errorf("package export: no %s", name)
	}
	r, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("package export: %s: %w", name, err)
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("package export: %s: %w", name, err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("package export: %s is larger than %d bytes", name, limit)
	}
	return b, nil
}

// withDescription adds metainfo.prop, which holds the description in a
// single download and is missing in an export: without it every comparison
// with a local copy would differ.
func withDescription(archive []byte, description string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("package export: artifact archive: %w", err)
	}
	if description == "" {
		return archive, nil
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		if f.Name == "metainfo.prop" {
			return archive, nil
		}
		if strings.HasSuffix(f.Name, "/") { // SAP's have a payload, which Copy refuses
			continue
		}
		if err := zw.Copy(f); err != nil {
			return nil, err
		}
	}
	w, err := zw.Create("metainfo.prop")
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(w, "description="+escape(description)+"\n"); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// escape writes a properties value as java.util.Properties stores it.
func escape(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\f':
			b.WriteString(`\f`)
		case strings.ContainsRune(`\:=#!`, r), r == ' ' && i == 0:
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r > 0x7e:
			for _, u := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&b, `\u%04X`, u)
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// millis is an OData time as epoch milliseconds: the tenant sends them plain
// or as /Date(…)/, with or without an offset (which does not change the
// time). "" for anything else.
func millis(s string) string {
	if m := reDate.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	if _, err := strconv.ParseInt(s, 10, 64); err != nil {
		return ""
	}
	return s
}

var reDate = regexp.MustCompile(`^/Date\((-?\d+)(?:[+-]\d+)?\)/$`)

func key(s string) string {
	return "'" + url.PathEscape(strings.ReplaceAll(s, "'", "''")) + "'"
}
