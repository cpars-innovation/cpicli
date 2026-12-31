package ops

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/rs/zerolog/log"
)

// previousBackup is an earlier backup whose unchanged artifacts may stand in
// for content the tenant refuses now.
type previousBackup struct {
	file      string
	createdAt time.Time
	artifacts map[string]BackupArtifact // "<package>/<artifact>"
}

func openPrevious(file, tenant string) (*previousBackup, error) {
	man, idx, err := ReadBackup(file)
	if err != nil {
		return nil, fmt.Errorf("previous backup: %w", err)
	}
	if man.Tenant != tenant {
		return nil, fmt.Errorf("previous backup %s is of tenant %s, not %s", file, man.Tenant, tenant)
	}
	p := &previousBackup{file: file, createdAt: man.CreatedAt, artifacts: map[string]BackupArtifact{}}
	for _, pkg := range idx.Packages {
		for _, a := range pkg.Artifacts {
			p.artifacts[pkg.ID+"/"+a.ID] = a
		}
	}
	return p, nil
}

// unchanged returns the earlier artifact when a is still the same: type,
// version, last change (reported both times) and configured parameters. A
// draft never is: its content can change without a new version.
func (p *previousBackup) unchanged(pkg string, a BackupArtifact) (BackupArtifact, bool) {
	if p == nil {
		return BackupArtifact{}, false
	}
	old, ok := p.artifacts[pkg+"/"+a.ID]
	return old, ok && old.File != "" && old.SHA256 != "" && !old.Draft && !a.Draft && old.Type == a.Type && old.Version == a.Version &&
		old.ModifiedAt != nil && a.ModifiedAt != nil && old.ModifiedAt.Equal(*a.ModifiedAt) &&
		old.Parameters == a.Parameters && old.ParametersSHA256 == a.ParametersSHA256
}

// reusePrevious settles the artifacts whose content the tenant refused:
// from the previous backup when unchanged since, else a warning.
func (b *backupBuilder) reusePrevious(p *previousBackup) {
	type target struct {
		pkg string
		a   *BackupArtifact
		old BackupArtifact
	}
	wanted := map[string]target{} // by the file in the previous backup
	for i := range b.idx.Packages {
		pkg := &b.idx.Packages[i]
		for k := range pkg.Artifacts {
			a := &pkg.Artifacts[k]
			if a.blocked == nil {
				continue
			}
			if old, ok := p.unchanged(pkg.ID, *a); ok {
				wanted[old.File] = target{pkg.ID, a, old}
			}
		}
	}
	if len(wanted) > 0 {
		err := readBackupEntries(p.file, func(name string, r io.Reader) error {
			t, ok := wanted[name]
			if !ok || t.a.File != "" {
				return nil
			}
			data, err := io.ReadAll(r)
			if err != nil {
				return err
			}
			if h := sha256.Sum256(data); hex.EncodeToString(h[:]) != t.old.SHA256 {
				return nil // damaged: stays a warning
			}
			rel := "packages/" + safeName(t.pkg) + "/" + safeName(t.a.ID) + ".zip"
			if err := b.write(rel, data); err != nil {
				return err
			}
			// the backup that downloaded it, through any number of reuses
			from := p.createdAt
			if t.old.ReusedFrom != nil {
				from = *t.old.ReusedFrom
			}
			t.a.File, t.a.SHA256, t.a.ReusedFrom, t.a.blocked = rel, t.old.SHA256, &from, nil
			t.a.ContentSHA256 = zipContentHash(filepath.Join(b.dir, filepath.FromSlash(rel)))
			log.Info().Msgf("%s/%s: unchanged, taken from the backup of %s", t.pkg, t.a.ID, from.Format(time.RFC3339))
			return nil
		})
		if err != nil {
			b.warn("previous backup: %v", err)
		}
	}
	for _, pkg := range b.idx.Packages {
		for _, a := range pkg.Artifacts {
			if a.blocked == nil {
				continue
			}
			note := ""
			if p != nil {
				note = " (new or changed since the previous backup)"
			}
			b.warn("artifact %s of package %s could not be downloaded%s: %v", a.ID, pkg.ID, note, a.blocked)
		}
	}
}
