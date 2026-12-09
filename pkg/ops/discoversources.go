package ops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/cpars-innovation/cpicli/internal/output"
)

// DirSource is a local content folder and the label its packages and flows
// carry as their source (discover with several --dir, cpicli#97).
type DirSource struct {
	Label string `json:"label"`
	Dir   string `json:"dir"`
}

var reSourceLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// ParseDirSources reads --dir values, each "label=dir" or "dir". A folder
// without a label is labelled with the folder name of the repository it is
// in (the nearest parent with .git), else its own name; a single folder
// without a label has none (its discovery has no sources).
func ParseDirSources(args []string) []DirSource {
	var out []DirSource
	for _, arg := range args {
		s := DirSource{Dir: arg}
		if label, dir, ok := strings.Cut(arg, "="); ok && reSourceLabel.MatchString(label) {
			if _, err := os.Stat(arg); err != nil { // not a folder whose name contains "="
				s = DirSource{Label: label, Dir: dir}
			}
		}
		out = append(out, s)
	}
	if len(out) > 1 {
		for i := range out {
			if out[i].Label == "" {
				out[i].Label = repositoryName(out[i].Dir)
			}
		}
	}
	return out
}

func repositoryName(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return filepath.Base(dir)
	}
	for p := abs; ; p = filepath.Dir(p) {
		if _, err := os.Stat(filepath.Join(p, ".git")); err == nil {
			return labelOf(filepath.Base(p))
		}
		if filepath.Dir(p) == p {
			return labelOf(filepath.Base(abs))
		}
	}
}

// labelOf makes a folder name a label: characters a label does not take
// become "_".
func labelOf(name string) string {
	b := []rune(name)
	for i, r := range b {
		if !(r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_.-", r))) {
			b[i] = '_'
		}
	}
	s := strings.TrimLeft(string(b), "_.-")
	if s == "" {
		s = "source"
	}
	return s[:min(len(s), 64)]
}

// DiscoverDirs inventories several local content folders into one
// discovery: each package, flow and script collection carries its folder's
// label as source, so a graph built from it links flows across folders. A
// package or flow ID found in more than one folder is an error unless
// allowDuplicates (the graph then qualifies those IDs with the source). A
// single folder without a label is DiscoverDir.
func DiscoverDirs(ctx context.Context, sources []DirSource, allowDuplicates bool) (*Discovery, error) {
	if len(sources) == 1 && sources[0].Label == "" {
		return DiscoverDir(ctx, sources[0].Dir)
	}
	d := &Discovery{GeneratedAt: time.Now().UTC().Truncate(time.Second), Packages: []DiscoveredPackage{}, IFlows: []IFlowFacts{}}
	var described []string
	labels := map[string]bool{}
	for _, s := range sources {
		if !reSourceLabel.MatchString(s.Label) {
			return nil, output.Usagef("source label %q: letters, digits, _ . - (at most 64, starting with a letter or digit)", s.Label)
		}
		if labels[s.Label] {
			return nil, output.Usagef("source label %s is given twice: name the folders (--dir a=<folder> --dir b=<folder>)", s.Label)
		}
		labels[s.Label] = true
		one, err := DiscoverDir(ctx, s.Dir)
		if err != nil {
			return nil, fmt.Errorf("%s (%s): %w", s.Label, s.Dir, err)
		}
		described = append(described, s.Label+"="+s.Dir)
		for _, p := range one.Packages {
			p.Source = s.Label
			d.Packages = append(d.Packages, p)
		}
		for _, f := range one.IFlows {
			f.Source = s.Label
			d.IFlows = append(d.IFlows, f)
		}
		for _, c := range one.ScriptCollections {
			c.Source = s.Label
			d.ScriptCollections = append(d.ScriptCollections, c)
		}
		d.SkippedTestTooling = append(d.SkippedTestTooling, one.SkippedTestTooling...)
		for _, e := range one.Errors {
			d.Errors = append(d.Errors, s.Label+": "+e)
		}
	}
	d.Source = strings.Join(described, ", ")
	if !allowDuplicates {
		dupPkg, dupFlow := duplicateIDs(d)
		if len(dupPkg)+len(dupFlow) > 0 {
			return nil, output.Usagef("found in several sources: %s; give each ID one owner, or keep both with --allow-duplicates "+
				"(the graph then names them <source>/<id>)", duplicateList(d, dupPkg, dupFlow))
		}
	}
	d.Summary = summarize(d)
	return d, nil
}

// duplicateIDs are the package and flow IDs that more than one source has.
func duplicateIDs(d *Discovery) (packages, flows map[string]bool) {
	count := func(ids map[string]map[string]bool) map[string]bool {
		dup := map[string]bool{}
		for id, srcs := range ids {
			if len(srcs) > 1 {
				dup[id] = true
			}
		}
		return dup
	}
	pk, fl := map[string]map[string]bool{}, map[string]map[string]bool{}
	add := func(m map[string]map[string]bool, id, source string) {
		if source == "" {
			return
		}
		if m[id] == nil {
			m[id] = map[string]bool{}
		}
		m[id][source] = true
	}
	for _, p := range d.Packages {
		add(pk, p.ID, p.Source)
	}
	for _, f := range d.IFlows {
		add(fl, f.ID, f.Source)
	}
	return count(pk), count(fl)
}

func duplicateList(d *Discovery, dupPkg, dupFlow map[string]bool) string {
	where := map[string][]string{}
	for _, p := range d.Packages {
		if dupPkg[p.ID] {
			where["package "+p.ID] = append(where["package "+p.ID], p.Source)
		}
	}
	for _, f := range d.IFlows {
		if dupFlow[f.ID] {
			where["iflow "+f.ID] = append(where["iflow "+f.ID], f.Source)
		}
	}
	keys := make([]string, 0, len(where))
	for k := range where {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys[:min(len(keys), 10)] {
		srcs := slices.Compact(slices.Sorted(slices.Values(where[k])))
		parts = append(parts, k+" ("+strings.Join(srcs, ", ")+")")
	}
	if len(keys) > 10 {
		parts = append(parts, fmt.Sprintf("and %d more", len(keys)-10))
	}
	return strings.Join(parts, ", ")
}
