package ops

import (
	"testing"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const pdStylesheet = `<xsl:stylesheet version="2.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"/>`

func TestPDEntries(t *testing.T) {
	mock, api := pdTenant(t)
	all, err := ListPDEntryNames(api, "")
	require.NoError(t, err)
	assert.Equal(t, []PDEntryName{{"ONE_OMS", "endpoint", "string", ""}, {"ONE_OMS", "now_email", "binary", "xsl"}, {"ONE_OMS", "old", "string", ""},
		{"ONE_OMS", "remote", "binary", "xml"}, {"OTHER", "k", "string", ""}}, all)
	some, err := ListPDEntryNames(api, "OTHER")
	require.NoError(t, err)
	assert.Len(t, some, 1)

	name := PDEntryName{"ONE_OMS", "now_email", "binary", ""}
	e, err := GetPDEntry(api, name.Pid, name.ID, name.Kind, PDInspectOptions{})
	require.NoError(t, err)
	assert.Equal(t, "<xsl:stylesheet/>", e.Inspection.Text)
	assert.NotNil(t, e.ModifiedAt)
	none, err := GetPDEntry(api, "ONE_OMS", "nope", "string", PDInspectOptions{})
	require.NoError(t, err)
	assert.Nil(t, none)

	// the content type stays, the value is read back
	after, err := SavePDEntry(api, PDEntryChange{PDEntryName: name, Text: pdStylesheet, Before: e.SHA256})
	require.NoError(t, err)
	assert.Equal(t, cpitest.PDBinary{ContentType: "xsl", Content: []byte(pdStylesheet)}, mock.PDBinaries["ONE_OMS/now_email"])
	assert.Equal(t, pdStylesheet, after.Inspection.Text)

	text, ok := after.Text()
	assert.True(t, ok)
	assert.Equal(t, pdStylesheet, text)
	mock.PDBinaries["ONE_OMS/latin"] = cpitest.PDBinary{ContentType: "xml", Content: []byte("<a>\xfc</a>")}
	mock.PDBinaries["ONE_OMS/packed"] = cpitest.PDBinary{ContentType: "gz", Content: []byte("x")}
	for _, id := range []string{"latin", "packed"} {
		x, err := GetPDEntry(api, "ONE_OMS", id, "binary", PDInspectOptions{})
		require.NoError(t, err)
		_, ok = x.Text()
		assert.False(t, ok, id)
	}

	// nothing is written over another value, or a masked one
	_, err = SavePDEntry(api, PDEntryChange{PDEntryName: name, Text: "<x/>", Before: e.SHA256})
	require.ErrorIs(t, err, ErrPDEntryChanged)
	_, err = SavePDEntry(api, PDEntryChange{PDEntryName: name, Text: "<x/>"})
	require.ErrorIs(t, err, ErrPDEntryChanged, "it exists already")
	_, err = SavePDEntry(api, PDEntryChange{PDEntryName: name, Text: "<x>••••</x>", Before: after.SHA256})
	require.ErrorContains(t, err, "masked")
	assert.Equal(t, pdStylesheet, string(mock.PDBinaries["ONE_OMS/now_email"].Content))

	// a new one, and away again
	fresh := PDEntryName{"NEW", "limit", "string", ""}
	made, err := SavePDEntry(api, PDEntryChange{PDEntryName: fresh, Text: "5"})
	require.NoError(t, err)
	assert.Equal(t, "5", mock.PDStrings["NEW/limit"])
	require.Error(t, DeletePDEntry(api, fresh, ""))
	require.ErrorIs(t, DeletePDEntry(api, fresh, "x"), ErrPDEntryChanged)
	require.NoError(t, DeletePDEntry(api, fresh, made.SHA256))
	assert.NotContains(t, mock.PDStrings, "NEW/limit")
	for _, ct := range []string{"", "gz", "crt"} {
		_, err = SavePDEntry(api, PDEntryChange{PDEntryName: PDEntryName{"NEW", "b", "binary", ct}, Text: "x"})
		require.Error(t, err, ct)
	}
}

func TestPDTextProblems(t *testing.T) {
	for _, c := range []struct{ ct, text, want string }{
		{"xsl; encoding=UTF-8", pdStylesheet, ""}, {"xsl", "<a/>", "Not a stylesheet"}, {"xml", "<a><b></a>", "Not well-formed"}, {"xml", " ", "no element"},
		{"xml", `<?xml version="1.0" encoding="ISO-8859-1"?><a/>`, ""}, {"json", "{", "Not valid JSON"}, {"json", "[1]", ""}, {"txt", "<", ""}, {"", "{", ""},
	} {
		got := PDTextProblems(c.ct, c.text)
		if c.want == "" {
			assert.Empty(t, got, c.text)
		} else if assert.Len(t, got, 1, c.text) {
			assert.Contains(t, got[0], c.want)
		}
	}
}
