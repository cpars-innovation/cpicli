package ops

import (
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/cpars-innovation/cpicli/pkg/mask"
	"github.com/cpars-innovation/cpicli/pkg/odatatime"
)

// The kinds of a Partner Directory entry.
const (
	PDKindString = "string"
	PDKindBinary = "binary"
)

// PDEntryName names a Partner Directory parameter, without its value.
type PDEntryName struct {
	Pid         string `json:"pid"`
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	ContentType string `json:"contentType,omitempty"`
}

// ListPDEntryNames lists the parameters of a partner ID, or of all when pid is
// empty, sorted by partner, ID and kind. Values are not read.
func ListPDEntryNames(api *cpi.PartnerDirectory, pid string) ([]PDEntryName, error) {
	var strs []cpi.StringParameter
	var bins []cpi.BinaryParameter
	var err error
	if pid != "" {
		strs, bins, err = api.ListParametersSelect(pid, "Pid,Id", "Pid,Id,ContentType")
	} else if strs, err = api.GetStringParameters("Pid,Id"); err == nil {
		bins, err = api.GetBinaryParameters("Pid,Id,ContentType")
	}
	if err != nil {
		return nil, err
	}
	out := make([]PDEntryName, 0, len(strs)+len(bins))
	for _, s := range strs {
		out = append(out, PDEntryName{Pid: s.Pid, ID: s.ID, Kind: PDKindString})
	}
	for _, b := range bins {
		out = append(out, PDEntryName{Pid: b.Pid, ID: b.ID, Kind: PDKindBinary, ContentType: b.ContentType})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.Pid+"\x00"+a.ID+"\x00"+a.Kind < b.Pid+"\x00"+b.ID+"\x00"+b.Kind
	})
	return out, nil
}

// PDEntry is one Partner Directory parameter with its value.
type PDEntry struct {
	PDEntryName
	// Value is the value of a string parameter.
	Value string `json:"value,omitempty"`
	// Inspection is what a binary parameter holds.
	Inspection *PDInspection `json:"inspection,omitempty"`
	// Size and SHA256 are of the value as stored.
	Size       int        `json:"size"`
	SHA256     string     `json:"sha256"`
	ModifiedBy string     `json:"modifiedBy,omitempty"`
	ModifiedAt *time.Time `json:"modifiedAt,omitempty"`

	raw []byte
}

// GetPDEntry reads one parameter; nil when the tenant has none of that name
// and kind.
func GetPDEntry(api *cpi.PartnerDirectory, pid, id, kind string, opts PDInspectOptions) (*PDEntry, error) {
	e := &PDEntry{PDEntryName: PDEntryName{Pid: pid, ID: id, Kind: kind}}
	changed := ""
	switch kind {
	case PDKindString:
		p, err := api.GetStringParameter(pid, id)
		if err != nil || p == nil {
			return nil, err
		}
		e.Value, e.raw, e.ModifiedBy, changed = p.Value, []byte(p.Value), p.LastModifiedBy, p.LastModifiedTime
	case PDKindBinary:
		p, err := api.GetBinaryParameter(pid, id)
		if err != nil || p == nil {
			return nil, err
		}
		if e.raw, err = base64.StdEncoding.DecodeString(p.Value); err != nil {
			return nil, fmt.Errorf("binary parameter %s/%s: invalid base64 value: %w", pid, id, err)
		}
		e.ContentType, e.ModifiedBy, changed = p.ContentType, p.LastModifiedBy, p.LastModifiedTime
		e.Inspection, _ = InspectPDBinary(e.raw, p.ContentType, opts)
	default:
		return nil, output.Usagef("kind must be %s or %s", PDKindString, PDKindBinary)
	}
	e.Size, e.SHA256 = len(e.raw), sha256Hex(e.raw)
	if t, err := odatatime.Parse(changed); err == nil && !t.IsZero() {
		e.ModifiedAt = &t
	}
	return e, nil
}

// Text is the whole value as it can be changed and written back with
// SavePDEntry; false when that is not possible: compressed, another encoding
// than UTF-8 or no text at all.
func (e *PDEntry) Text() (string, bool) {
	if e.Kind == PDKindBinary && (!textContentType(e.ContentType) || e.Inspection == nil || e.Inspection.Text == "" && len(e.raw) > 0) {
		return "", false
	}
	return string(e.raw), utf8.Valid(e.raw)
}

// textContentType: whether SavePDEntry may write this type.
func textContentType(ct string) bool {
	switch baseContentType(ct) {
	case "gz", "gzip", "zlib", "zip", "crt":
		return false
	}
	return true
}

// PDEntryChange is a new value of one parameter, as text.
type PDEntryChange struct {
	PDEntryName
	Text string `json:"text"`
	// Before is the SHA256 of the value the change was made from; empty for
	// a new parameter.
	Before string `json:"before,omitempty"`
}

// ErrPDEntryChanged: the parameter is not as it was when the change was made.
var ErrPDEntryChanged = errors.New("the parameter was changed on the tenant in the meantime")

// SavePDEntry writes one parameter, which takes effect at once: flows read it
// without a deployment. It refuses to replace a value other than the one in
// Before, and a masked view of a value. It returns the parameter read back.
func SavePDEntry(api *cpi.PartnerDirectory, c PDEntryChange) (*PDEntry, error) {
	now, err := checkedPDEntry(api, c.PDEntryName, c.Before)
	if err != nil {
		return nil, err
	}
	if strings.Contains(c.Text, mask.Dots) {
		return nil, output.Usagef("%s/%s holds the masked value %s: a masked view cannot be written", c.Pid, c.ID, mask.Dots)
	}
	if c.Kind == PDKindString {
		p := cpi.StringParameter{Pid: c.Pid, ID: c.ID, Value: c.Text}
		if now == nil {
			err = api.CreateStringParameter(p)
		} else {
			err = api.UpdateStringParameter(p)
		}
	} else {
		if c.ContentType == "" && now != nil {
			c.ContentType = now.ContentType
		}
		if c.ContentType == "" {
			return nil, output.Usagef("%s/%s: a binary parameter needs a content type", c.Pid, c.ID)
		}
		if !textContentType(c.ContentType) {
			return nil, output.Usagef("%s/%s is %s, only text can be written", c.Pid, c.ID, c.ContentType)
		}
		p := cpi.BinaryParameter{Pid: c.Pid, ID: c.ID, ContentType: c.ContentType, Value: base64.StdEncoding.EncodeToString([]byte(c.Text))}
		if now == nil {
			err = api.CreateBinaryParameter(p)
		} else {
			err = api.UpdateBinaryParameter(p)
		}
	}
	if err != nil {
		return nil, err
	}
	after, err := GetPDEntry(api, c.Pid, c.ID, c.Kind, PDInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("%s/%s was written, but could not be read back: %w", c.Pid, c.ID, err)
	}
	if after == nil || after.SHA256 != sha256Hex([]byte(c.Text)) {
		return after, fmt.Errorf("%s/%s was written, but the tenant holds another value than the one sent", c.Pid, c.ID)
	}
	return after, nil
}

// DeletePDEntry deletes one parameter whose value is still the one of before.
func DeletePDEntry(api *cpi.PartnerDirectory, name PDEntryName, before string) error {
	if before == "" {
		return output.Usagef("the checksum of the value to delete is required")
	}
	if _, err := checkedPDEntry(api, name, before); err != nil {
		return err
	}
	if name.Kind == PDKindString {
		return api.DeleteStringParameter(name.Pid, name.ID)
	}
	return api.DeleteBinaryParameter(name.Pid, name.ID)
}

// checkedPDEntry reads the parameter and fails unless it is as in before.
func checkedPDEntry(api *cpi.PartnerDirectory, name PDEntryName, before string) (*PDEntry, error) {
	if name.Pid == "" || name.ID == "" {
		return nil, output.Usagef("the partner ID and the parameter ID are required")
	}
	now, err := GetPDEntry(api, name.Pid, name.ID, name.Kind, PDInspectOptions{})
	if err != nil {
		return nil, err
	}
	is := ""
	if now != nil {
		is = now.SHA256
	}
	if is != before {
		return nil, fmt.Errorf("%s/%s: %w", name.Pid, name.ID, ErrPDEntryChanged)
	}
	return now, nil
}

// PDTextProblems says what is wrong with a text for a content type: XML that is
// not well-formed, JSON that is not valid, a stylesheet or schema without its
// root element. Empty when nothing is, or when the type says nothing.
func PDTextProblems(contentType, text string) []string {
	if !utf8.ValidString(text) {
		return []string{"The text is not valid UTF-8."}
	}
	switch t := baseContentType(contentType); t {
	case "json":
		var v any
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			return []string{"Not valid JSON: " + err.Error() + "."}
		}
	case "xml", "xsl", "xsd":
		d, root := xml.NewDecoder(strings.NewReader(text)), false
		// another encoding in the prolog: only the structure counts here
		d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
		for {
			tok, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return []string{"Not well-formed XML: " + err.Error() + "."}
			}
			if _, ok := tok.(xml.StartElement); ok {
				root = true
			}
		}
		if !root {
			return []string{"Not well-formed XML: there is no element."}
		}
		if t != "xml" && xmlKind([]byte(text)) != t {
			return []string{map[string]string{"xsl": "Not a stylesheet: the root element is not xsl:stylesheet or xsl:transform.", "xsd": "Not a schema: the root element is not xs:schema."}[t]}
		}
	}
	return nil
}
