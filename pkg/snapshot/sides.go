package snapshot

import (
	"os"
	"slices"

	"github.com/cpars-innovation/cpicli/pkg/content"
	"github.com/cpars-innovation/cpicli/pkg/manifest"
	"github.com/cpars-innovation/cpicli/pkg/versioning"
)

// Which side changed since both were the same, see Sides.Changed.
const (
	ChangedNone    = "none"    // equal now, whatever happened before
	ChangedTenant  = "tenant"  // only the tenant: a snapshot takes it over
	ChangedRepo    = "repo"    // only the repository: an upload takes it over
	ChangedBoth    = "both"    // both: somebody has to decide
	ChangedUnknown = "unknown" // they differ, and the state does not say since when
)

// Sides is an artifact on the tenant compared with its folder in the repository.
type Sides struct {
	Changed string `json:"changed"`
	// Files differ or are missing on one side. A MANIFEST.MF that differs
	// only in its version is not listed.
	Files         []string `json:"files"`
	TenantVersion string   `json:"tenantVersion"`
	RepoVersion   string   `json:"repoVersion"`
}

// CompareSides compares an unpacked download of an artifact with its folder in
// the repository. Both are brought into the form a snapshot writes, in place:
// pass copies. version is the tenant's ("Active" or "" for a draft), last the
// entry of the state file the repository has, nil without one.
func CompareSides(tenantDir, repoDir, version string, last *ArtifactState) (*Sides, error) {
	out := &Sides{Files: []string{}, TenantVersion: version}
	repoHash, err := content.TreeHash(repoDir)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{tenantDir, repoDir} {
		if err := content.NormalizeTree(dir); err != nil {
			return nil, err
		}
	}
	if _, err := content.DropOrphanParameters(tenantDir, false); err != nil {
		return nil, err
	}
	if out.RepoVersion, err = manifest.Version(repoDir); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if out.RepoVersion != "" {
		if err := manifest.SetVersion(tenantDir, out.RepoVersion); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	files, err := content.TreeDiff(tenantDir, repoDir, func(rel string) bool {
		return slices.Contains([]string{".DS_Store", "Thumbs.db"}, rel)
	})
	if err != nil {
		return nil, err
	}
	out.Files = append(out.Files, files...)

	newer := numericVersion(version) && versioning.Max(version, out.RepoVersion) != out.RepoVersion
	if len(files) == 0 && !newer {
		out.Changed = ChangedNone
		return out, nil
	}
	if last == nil || last.FilesHash == "" {
		out.Changed = ChangedUnknown
		return out, nil
	}
	repo, tenant := last.FilesHash != repoHash, true
	if repo && (version == last.Version || !numericVersion(version)) {
		// the tenant is unchanged when a snapshot would write what it wrote then
		for _, v := range []string{last.Version, out.RepoVersion} {
			if numericVersion(v) {
				if err := manifest.SetVersion(tenantDir, v); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
			}
			h, err := content.TreeHash(tenantDir)
			if err != nil {
				return nil, err
			}
			tenant = tenant && h != last.FilesHash
		}
	}
	switch {
	case tenant && repo:
		out.Changed = ChangedBoth
	case tenant:
		out.Changed = ChangedTenant
	default:
		out.Changed = ChangedRepo
	}
	return out, nil
}
