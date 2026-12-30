package ops

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/cpars-innovation/cpicli/internal/cpitest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A draft in a package keeps SAP from exporting it: unchanged artifacts come
// from the previous backup, the draft and changed ones stay missing.
func TestBackupPrevious(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	art := func(id string) *cpitest.Artifact {
		return &cpitest.Artifact{Type: "Integration", Package: "P", DesignVersion: "1.0.0", ModifiedAt: at, Parameters: map[string]string{"Host": "a"},
			Zip: zipOf(t, map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\nBundle-SymbolicName: " + id + "\n"})}
	}
	m := cpitest.NewTenant(t, map[string]*cpitest.Artifact{"Same": art("Same"), "Changed": art("Changed"), "Param": art("Param"), "Draft": art("Draft")})
	m.Packages = []cpitest.Package{{ID: "P", Name: "P", Version: "1.0.0", ShortText: "p"}}
	m.DownloadBlocked = true
	backup := func(name, host, previous string) (*BackupResult, map[string]BackupArtifact, error) {
		file := filepath.Join(t.TempDir(), name)
		res, err := CreateBackup(context.Background(), m.Executer(), host, BackupOptions{Output: file, Previous: previous})
		if err != nil {
			return nil, nil, err
		}
		_, idx, err := ReadBackup(file)
		require.NoError(t, err)
		byID := map[string]BackupArtifact{}
		for _, a := range idx.Packages[0].Artifacts {
			byID[a.ID] = a
		}
		return res, byID, nil
	}
	first, before, err := backup("1.tar.gz", "mytenant", "")
	require.NoError(t, err)
	require.True(t, first.Manifest.Complete, "%v", first.Manifest.Warnings)

	m.Artifacts["Draft"].DesignVersion = "Active"
	m.Artifacts["Changed"].ModifiedAt = at.Add(time.Millisecond)
	m.Artifacts["Param"].Parameters["Host"] = "b"
	none, _, err := backup("none.tar.gz", "mytenant", "")
	require.NoError(t, err)
	assert.Len(t, none.Manifest.Warnings, 4)

	second, after, err := backup("2.tar.gz", "mytenant", first.File)
	require.NoError(t, err)
	assert.Equal(t, before["Same"].SHA256, after["Same"].SHA256)
	require.NotNil(t, after["Same"].ReusedFrom)
	assert.True(t, first.Manifest.CreatedAt.Equal(*after["Same"].ReusedFrom))
	for _, id := range []string{"Changed", "Param", "Draft"} {
		assert.Empty(t, after[id].File, id)
	}
	assert.Len(t, second.Manifest.Warnings, 3)
	assert.False(t, second.Manifest.Complete)
	assert.Equal(t, 1, second.Manifest.Counts["reusedArtifacts"])

	// carried on through any number of backups, with the original time
	third, again, err := backup("3.tar.gz", "mytenant", second.File)
	require.NoError(t, err)
	require.NotNil(t, again["Same"].ReusedFrom)
	assert.True(t, first.Manifest.CreatedAt.Equal(*again["Same"].ReusedFrom))
	v, err := VerifyBackup(third.File)
	require.NoError(t, err)
	assert.Len(t, v.Problems, 1, "only that it is incomplete: %v", v.Problems)

	_, _, err = backup("x.tar.gz", "othertenant", first.File)
	assert.ErrorContains(t, err, "is of tenant mytenant")
}
