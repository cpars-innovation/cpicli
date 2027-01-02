package lint

import (
	"cmp"
	"context"
	"path"
	"slices"
	"strings"

	"github.com/cpars-innovation/cpicli/pkg/ops"
)

// The kinds of a SourceFile.
const (
	SourceScript     = "script"     // a script of a flow that one of its steps uses
	SourceMapping    = "mapping"    // a message mapping or stylesheet of a flow
	SourceCollection = "collection" // a script of a script collection
)

// SourceFile is a script or mapping of an artifact. Files with the same Hash
// are identical for the duplicate-script and duplicate-mapping rules.
type SourceFile struct {
	Package  string `json:"package"`
	Artifact string `json:"artifact"`
	File     string `json:"file"`
	Kind     string `json:"kind"`
	Hash     string `json:"hash"`
}

// SourceFiles lists the scripts and mappings below dir (<package>/<artifact>).
// A caller that never has the whole tenant on disk keeps them per package and
// compares them with AcrossPackages; lint.Run compares the flows of one tree.
func SourceFiles(ctx context.Context, dir string) ([]SourceFile, error) {
	lc := &lintContext{cfg: DefaultConfig(), byID: map[string]*lintArtifact{}}
	var failed error
	err := ops.WalkLocalArtifacts(ctx, dir, func(la ops.LocalArtifact) {
		a, err := loadLintArtifact(la)
		if err != nil {
			failed = cmp.Or(failed, err)
			return
		}
		lc.artifacts = append(lc.artifacts, a)
	}, func(err error) { failed = cmp.Or(failed, err) })
	if err = cmp.Or(err, failed); err != nil {
		return nil, err
	}
	out := []SourceFile{}
	for hash, uses := range localScriptGroups(lc, func(d []byte) string { return hashOf(normalizeScript(d)) }) {
		for _, u := range uses {
			out = append(out, SourceFile{u.a.PackageID, u.a.ID, u.file, SourceScript, hash})
		}
	}
	for _, a := range lc.artifacts {
		switch a.Type {
		case "ScriptCollection":
			for file, data := range a.Scripts {
				if strings.TrimSpace(string(data)) != "" {
					out = append(out, SourceFile{a.PackageID, a.ID, file, SourceCollection, hashOf(normalizeScript(data))})
				}
			}
		case "Integration":
			for _, f := range a.Files {
				if !mappingExt[strings.ToLower(path.Ext(f))] {
					continue
				}
				if data, err := readArtifactFile(a, f); err == nil && strings.TrimSpace(string(data)) != "" {
					out = append(out, SourceFile{a.PackageID, a.ID, f, SourceMapping, hashOf(normalizeScript(data))})
				}
			}
		}
	}
	slices.SortFunc(out, bySource)
	return out, nil
}

func bySource(a, b SourceFile) int {
	return cmp.Or(cmp.Compare(a.Package, b.Package), cmp.Compare(a.Artifact, b.Artifact), cmp.Compare(a.File, b.File))
}

// AcrossPackages returns the groups of identical files found in more than one
// package, those in the most artifacts first. Copies within one package are
// what the duplicate rules report; a group of collections only is none either.
func AcrossPackages(files []SourceFile) [][]SourceFile {
	type key struct {
		mapping bool
		hash    string
	}
	groups := map[key][]SourceFile{}
	for _, f := range files {
		k := key{f.Kind == SourceMapping, f.Hash}
		groups[k] = append(groups[k], f)
	}
	out := [][]SourceFile{}
	for _, g := range groups {
		slices.SortFunc(g, bySource)
		inFlow := slices.ContainsFunc(g, func(f SourceFile) bool { return f.Kind != SourceCollection })
		if inFlow && g[0].Package != g[len(g)-1].Package {
			out = append(out, g)
		}
	}
	slices.SortFunc(out, func(a, b []SourceFile) int {
		return cmp.Or(cmp.Compare(artifactsOf(b), artifactsOf(a)), bySource(a[0], b[0]))
	})
	return out
}

func artifactsOf(files []SourceFile) int {
	ids := map[string]bool{}
	for _, f := range files {
		ids[f.Artifact] = true
	}
	return len(ids)
}
