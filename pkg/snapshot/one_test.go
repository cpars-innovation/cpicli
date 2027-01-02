package snapshot

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/cpars-innovation/cpicli/pkg/content"
	"github.com/cpars-innovation/cpicli/pkg/cpi"
)

// Artifact by artifact must give what Take gives.
func TestTakeArtifact(t *testing.T) {
	exe := demoTenant(t).Executer()
	whole, single := t.TempDir(), t.TempDir()
	if _, err := Take(context.Background(), exe, whole, Options{SkipPackageDetails: true}); err != nil {
		t.Fatal(err)
	}
	st := NewState()
	drafts := 0
	for _, pkg := range []string{"Orders", "Billing", "Partners"} {
		list, err := cpi.NewIntegrationPackage(exe).GetAllArtifacts(pkg)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range list {
			it, err := TakeArtifact(context.Background(), exe, single, pkg, a, Options{State: st, OverwriteLocal: true})
			if err != nil {
				t.Fatal(err)
			}
			if it.Status == StatusDraft {
				drafts++
			}
		}
	}
	if err := st.Save(filepath.Join(single, StateFile)); err != nil {
		t.Fatal(err)
	}
	if drafts == 0 {
		t.Error("the demo tenant has drafts")
	}
	diff, err := content.TreeDiff(whole, single, func(string) bool { return false })
	if err != nil || len(diff) > 0 {
		t.Error(diff, err)
	}
	a, _ := os.ReadFile(filepath.Join(whole, StateFile))
	b, _ := os.ReadFile(filepath.Join(single, StateFile))
	if !bytes.Equal(a, b) || len(a) == 0 {
		t.Errorf("states differ:\n%s\n%s", a, b)
	}
}
