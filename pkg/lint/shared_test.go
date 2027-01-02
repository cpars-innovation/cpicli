package lint

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAcrossPackages(t *testing.T) {
	root := lintRepo(t)
	tFlow{pkg: "P2", id: "FlowE", steps: []tStep{tScript("S1", "Common", "Mine.groovy")}, scripts: map[string]string{"Mine.groovy": "def x = 1\r\n"},
		files: map[string]string{"mapping/New.xsl": "<xsl:stylesheet/>\n"}}.write(t, root)
	files, err := SourceFiles(context.Background(), root)
	require.NoError(t, err)
	groups := AcrossPackages(files)
	got := [][]string{}
	for _, g := range groups {
		ids := []string{}
		for _, f := range g {
			ids = append(ids, f.Kind+" "+f.Package+"/"+f.Artifact)
		}
		got = append(got, ids)
	}
	assert.Equal(t, [][]string{
		{"script P1/FlowA", "script P1/FlowB", "script P1/FlowC", "script P2/FlowD"},
		{"script P1/FlowB", "collection P1/P1_Existing", "script P2/FlowE"},
		{"mapping P1/FlowA", "mapping P2/FlowE"},
	}, got)

	one := []SourceFile{}
	for _, f := range files {
		if f.Package == "P1" {
			one = append(one, f)
		}
	}
	assert.Empty(t, AcrossPackages(one), "copies in one package are the rules' findings")
	assert.Empty(t, AcrossPackages([]SourceFile{{"A", "C1", "a", SourceCollection, "h"}, {"B", "C2", "a", SourceCollection, "h"}}))

	_, err = SourceFiles(context.Background(), root+"/none")
	assert.Error(t, err)
}
