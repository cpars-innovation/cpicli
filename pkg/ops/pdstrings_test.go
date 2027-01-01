package ops

import (
	"testing"

	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPDStringEdits(t *testing.T) {
	// a trailing space is lost in the file, which alone is no change
	before := PDStringsText([]cpi.StringParameter{{ID: "b", Value: "2 "}, {ID: "a", Value: "1"}, {ID: "Api_Token", Value: "t0ken"}, {ID: "gone", Value: "x=y"}})
	assert.Equal(t, "Api_Token=••••\na=1\nb=2 \ngone=x=y\n", before)
	same, err := PDStringEdits(before, before)
	require.NoError(t, err)
	assert.Empty(t, same)

	got, err := PDStringEdits(before, "# note\nApi_Token=••••\nb=2\na=C:\\\\new\n\nz=\n")
	require.NoError(t, err)
	assert.Equal(t, []PDStringEdit{{ID: "a", Value: `C:\new`}, {ID: "z", New: true}, {ID: "gone", Remove: true}}, got)

	for text, want := range map[string]string{"a=1\nb": "line 2", "a =1": "line 1", "=1": "line 1", "a=1\na=2": "twice", "a=••••": "masked"} {
		_, err := PDStringEdits(before, text)
		require.ErrorContains(t, err, want)
	}
}
