package snapshot

import (
	"context"
	"path/filepath"

	"github.com/cpars-innovation/cpicli/pkg/atomicfile"
	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/cpars-innovation/cpicli/pkg/httpclnt"
)

// TakeArtifact snapshots one artifact into dir, as Take does for a whole
// package, and updates o.State (required; nothing else is read or saved). Of o
// only State, DryRun, OverwriteLocal and KeepOrphanParameters count. A draft
// is skipped.
func TakeArtifact(ctx context.Context, exe *httpclnt.HTTPExecuter, dir, packageID string, a *cpi.ArtifactDetails, o Options) (Item, error) {
	o.DraftHandling, o.Derived, o.Progress, o.Incremental = "SKIP", nil, nil, false
	if o.State == nil {
		o.State = NewState()
	}
	workDir, err := newWorkDir(o.WorkDir)
	if err != nil {
		return Item{}, err
	}
	defer atomicfile.RemoveTemp(workDir)
	r := &run{ctx: ctx, exe: exe, o: &o, state: o.State, slots: make(chan struct{}, 1), paths: map[string]bool{}}
	if err := r.snapshotArtifact(packageID, workDir, filepath.Join(dir, packageID), a); err != nil {
		return Item{}, err
	}
	return r.items[0], nil
}
