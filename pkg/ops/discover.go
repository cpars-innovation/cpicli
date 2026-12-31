package ops

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/cpars-innovation/cpicli/pkg/cpi"
	"github.com/cpars-innovation/cpicli/pkg/httpclnt"
	"github.com/cpars-innovation/cpicli/pkg/testtools"

	"github.com/cpars-innovation/cpicli/pkg/statefile"
)

// Discovery is the inventory of a tenant or a local content repository: the
// facts from which conventions (naming, adapters, error handling, logging,
// scripts) are derived.
type Discovery struct {
	GeneratedAt time.Time           `json:"generatedAt"`
	Source      string              `json:"source"`
	Summary     DiscoverySummary    `json:"summary"`
	Packages    []DiscoveredPackage `json:"packages"`
	IFlows      []IFlowFacts        `json:"iflows"`
	// ScriptCollections are the script collections with what their scripts
	// say about themselves (summary, functions, doc comments).
	ScriptCollections []ScriptCollectionFacts `json:"scriptCollections,omitempty"`
	// SkippedTestTooling are cpictl's own test tooling flows
	// (CPICTL_Test_*): they say nothing about the tenant's conventions.
	SkippedTestTooling []string `json:"skippedTestTooling,omitempty"`
	Errors             []string `json:"errors,omitempty"`
}

// DiscoveredPackage is a package with its artifact counts per type.
type DiscoveredPackage struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	// ShortText and Description are what the package says it is for (local
	// discovery: from <package>/<package>.json, as sync and snapshot write it).
	// Source is the label of the content folder (discover with several
	// --dir), empty for a single folder or a tenant.
	Source      string         `json:"source,omitempty"`
	ShortText   string         `json:"shortText,omitempty"`
	Description string         `json:"description,omitempty"`
	Artifacts   map[string]int `json:"artifacts"`
}

// Count is a value and how often it occurs.
type Count struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// NamingStats describes how a set of identifiers is formed.
type NamingStats struct {
	// Separators counts identifiers per separator style (underscore, hyphen,
	// dot, space, camelCase, none).
	Separators map[string]int `json:"separators"`
	// Prefixes are the most frequent first segments (at least twice).
	Prefixes []Count  `json:"prefixes"`
	Examples []string `json:"examples"`
}

// SharedScript is a script with identical content in several flows.
type SharedScript struct {
	Name   string   `json:"name"`
	Hash   string   `json:"hash"`
	IFlows []string `json:"iflows"`
}

// DiscoverySummary aggregates the facts of all discovered flows.
type DiscoverySummary struct {
	Packages      int            `json:"packages"`
	IFlows        int            `json:"iflows"`
	ArtifactTypes map[string]int `json:"artifactTypes"`

	PackageNaming NamingStats `json:"packageNaming"`
	IFlowNaming   NamingStats `json:"iflowNaming"`
	IFlowNames    NamingStats `json:"iflowDisplayNames"`

	// Triggers counts how flows are started (sender adapters and Timer).
	Triggers         []Count `json:"triggers"`
	SenderAdapters   []Count `json:"senderAdapters"`
	ReceiverAdapters []Count `json:"receiverAdapters"`
	Steps            []Count `json:"steps"`
	// WithExceptionSubprocess is the number of flows with an exception subprocess.
	WithExceptionSubprocess int `json:"withExceptionSubprocess"`
	// EmptyExceptionSubprocess is the number of flows with an exception
	// subprocess that has no step (start straight to end: errors are
	// swallowed when it ends in a Message End).
	EmptyExceptionSubprocess int `json:"emptyExceptionSubprocess"`
	// ExceptionSubprocessEnds counts how exception subprocesses end.
	ExceptionSubprocessEnds []Count `json:"exceptionSubprocessEnds"`
	// ScriptSteps counts script steps by where the script is: local (in
	// the flow) or collection (a script collection).
	ScriptSteps map[string]int `json:"scriptSteps"`
	// CollectionScriptCalls counts the steps calling each collection script
	// ("Collection/script.groovy").
	CollectionScriptCalls []Count `json:"collectionScriptCalls"`
	// LogLevels are the log levels in the flow models. A value every flow
	// shares may be the default of the editor or the download, not a
	// decision.
	LogLevels               []Count `json:"logLevels"`
	ReturnExceptionToSender []Count `json:"returnExceptionToSender"`

	ScriptLanguages        []Count        `json:"scriptLanguages"`
	ScriptNames            []Count        `json:"scriptNames"`
	SharedScripts          []SharedScript `json:"sharedScripts"`
	CustomHeaderProperties []Count        `json:"customHeaderProperties"`
	HeadersSet             []Count        `json:"headersSet"`
	PropertiesSet          []Count        `json:"propertiesSet"`
	ParameterKeys          []Count        `json:"parameterKeys"`
	CredentialRefs         []Count        `json:"credentialRefs"`
	RuntimeStatuses        []Count        `json:"runtimeStatuses,omitempty"`
}

// DiscoverOptions limit a tenant discovery.
type DiscoverOptions struct {
	PackageIDs []string
	// MaxIFlows stops after this many integration flows (0: all).
	MaxIFlows int
	// Parallel downloads (default 4).
	Parallel int
	// Progress, when set, receives each phase (packages, runtime
	// artifacts, artifacts per package) and each analysed flow; Total is
	// known once the flows are listed.
	Progress ProgressFunc
	// OnArtifact, when set, receives the files of every flow and script
	// collection that was downloaded (the root holds META-INF), so that a
	// caller can look at them without a second download, e.g. with pkg/lint.
	// Calls come from several goroutines at once.
	OnArtifact func(packageID, artifactType, id string, files fs.FS)
}

// topN limits the aggregated lists.
const topN = 30

// DiscoverTenant inventories the packages and integration flows of a tenant.
// Integration flows are downloaded and analysed in memory; nothing is written
// to the tenant. Flows that cannot be read are reported in Errors.
func DiscoverTenant(ctx context.Context, exe *httpclnt.HTTPExecuter, source string, opts DiscoverOptions) (*Discovery, error) {
	exe = exe.WithContext(ctx)
	if opts.Parallel <= 0 {
		opts.Parallel = 4
	}
	d := &Discovery{GeneratedAt: time.Now().UTC().Truncate(time.Second), Source: source, Packages: []DiscoveredPackage{}, IFlows: []IFlowFacts{}}
	prog := newProgress(opts.Progress)
	prog.report(0, "listing packages")
	ip := cpi.NewIntegrationPackage(exe)
	pkgs, err := ip.GetPackagesData()
	if err != nil {
		return nil, err
	}
	prog.report(0, "listing runtime artifacts (%d packages)", len(pkgs))
	runtime := map[string]string{}
	if rts, err := cpi.NewContent(exe).RuntimeArtifacts(nil); err == nil {
		for _, rt := range rts {
			runtime[rt.Id] = rt.Status
		}
	} else if httpclnt.IsAuthError(err) {
		return nil, err
	} else {
		d.Errors = append(d.Errors, fmt.Sprintf("runtime artifacts: %v", err))
	}

	type job struct{ pkg, id, name, version string }
	var jobs, collections []job
	for _, p := range pkgs {
		if len(opts.PackageIDs) > 0 && !slices.Contains(opts.PackageIDs, p.Root.Id) {
			continue
		}
		prog.report(0, "listing artifacts of package %s", p.Root.Id)
		arts, err := ip.GetAllArtifacts(p.Root.Id)
		if err != nil {
			if httpclnt.IsAuthError(err) {
				return nil, err
			}
			d.Errors = append(d.Errors, fmt.Sprintf("package %s: %v", p.Root.Id, err))
			continue
		}
		dp := DiscoveredPackage{ID: p.Root.Id, Name: p.Root.Name, ShortText: p.Root.ShortText, Description: p.Root.Description, Artifacts: map[string]int{}}
		for _, a := range arts {
			dp.Artifacts[a.ArtifactType]++
			if a.ArtifactType == "Integration" && strings.HasPrefix(a.Id, testtools.IDPrefix) {
				d.SkippedTestTooling = append(d.SkippedTestTooling, a.Id)
				continue
			}
			if a.ArtifactType == "Integration" && (opts.MaxIFlows == 0 || len(jobs) < opts.MaxIFlows) {
				jobs = append(jobs, job{pkg: p.Root.Id, id: a.Id, name: a.Name, version: a.Version})
			}
			if a.ArtifactType == "ScriptCollection" {
				collections = append(collections, job{pkg: p.Root.Id, id: a.Id, name: a.Name, version: a.Version})
			}
		}
		d.Packages = append(d.Packages, dp)
	}
	for _, want := range opts.PackageIDs {
		if !slices.ContainsFunc(d.Packages, func(p DiscoveredPackage) bool { return p.ID == want }) {
			d.Errors = append(d.Errors, fmt.Sprintf("package %s not found", want))
		}
	}

	results := make([]IFlowFacts, len(jobs))
	listed := prog.steps()
	var analysed atomic.Int32
	sem := make(chan struct{}, opts.Parallel)
	var wg sync.WaitGroup
	for i, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			facts := &IFlowFacts{ID: j.id}
			zipped, err := cpi.DownloadArtifact(exe, "Integration", j.id, "active")
			if err == nil {
				var zr *zip.Reader
				if zr, err = zip.NewReader(bytes.NewReader(zipped), int64(len(zipped))); err == nil {
					var root fs.FS
					if root, err = archiveRoot(zr); err == nil {
						if opts.OnArtifact != nil {
							opts.OnArtifact(j.pkg, "Integration", j.id, root)
						}
						var analyzed *IFlowFacts
						analyzed, err = AnalyzeIFlow(root)
						if analyzed != nil {
							facts = analyzed
						}
					}
				}
			}
			facts.ID, facts.PackageID, facts.Version = j.id, j.pkg, j.version
			if facts.Name == "" || facts.Name == j.id {
				facts.Name = j.name
			}
			facts.RuntimeStatus = runtime[j.id]
			if err != nil {
				facts.Error = err.Error()
			}
			results[i] = *facts
			n := int(analysed.Add(1))
			prog.report(listed+len(jobs), "analysed integration flow %s (%d/%d)", j.id, n, len(jobs))
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, f := range results {
		if f.Error != "" {
			d.Errors = append(d.Errors, fmt.Sprintf("iflow %s: %s", f.ID, f.Error))
		}
	}
	d.IFlows = results
	for i, j := range collections {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		prog.report(0, "analysed script collection %s (%d/%d)", j.id, i+1, len(collections))
		facts := &ScriptCollectionFacts{}
		zipped, err := cpi.DownloadArtifact(exe, "ScriptCollection", j.id, "active")
		if err == nil {
			var zr *zip.Reader
			if zr, err = zip.NewReader(bytes.NewReader(zipped), int64(len(zipped))); err == nil {
				var root fs.FS
				if root, err = archiveRoot(zr); err == nil {
					if opts.OnArtifact != nil {
						opts.OnArtifact(j.pkg, "ScriptCollection", j.id, root)
					}
					facts, err = AnalyzeScriptCollection(root)
				}
			}
		}
		facts.ID, facts.PackageID, facts.Version = j.id, j.pkg, j.version
		facts.Name = cmp.Or(facts.Name, j.name)
		if err != nil {
			if httpclnt.IsAuthError(err) {
				return nil, err
			}
			facts.Error = err.Error()
			d.Errors = append(d.Errors, fmt.Sprintf("script collection %s: %v", j.id, err))
		}
		d.ScriptCollections = append(d.ScriptCollections, *facts)
	}
	d.Summary = summarize(d)
	return d, nil
}

// archiveRoot returns the directory of the archive that holds META-INF.
func archiveRoot(zr *zip.Reader) (fs.FS, error) {
	for _, f := range zr.File {
		if p, ok := strings.CutSuffix(f.Name, "META-INF/MANIFEST.MF"); ok {
			if p == "" {
				return zr, nil
			}
			return fs.Sub(zr, strings.TrimSuffix(p, "/"))
		}
	}
	return nil, fmt.Errorf("archive has no META-INF/MANIFEST.MF")
}

// DiscoverDir inventories the integration flows in a local directory tree
// (e.g. created by sync or snapshot): every directory with a
// META-INF/MANIFEST.MF of an integration flow. The package is taken from the
// parent directory when the flow is two levels below dir.
func DiscoverDir(ctx context.Context, dir string) (*Discovery, error) {
	return discoverDir(ctx, dir, nil)
}

// DiscoverDirWithin is DiscoverDir confined to root (the MCP server's
// --root, cpicli#101): a symbolic link, to a directory or to a file, is
// followed only when its target stays below root; one leading outside is
// reported in Errors and not read.
func DiscoverDirWithin(ctx context.Context, dir, root string) (*Discovery, error) {
	c, err := newConfinement(root)
	if err != nil {
		return nil, err
	}
	defer c.root.Close()
	return discoverDir(ctx, dir, c)
}

func discoverDir(ctx context.Context, dir string, c *confinement) (*Discovery, error) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, output.Usagef("%s is not a directory", dir)
	}
	d := &Discovery{GeneratedAt: time.Now().UTC().Truncate(time.Second), Source: dir, Packages: []DiscoveredPackage{}, IFlows: []IFlowFacts{}}
	packages := map[string]*DiscoveredPackage{}
	found := 0
	err = walkLocalArtifacts(ctx, dir, true, c, func(a LocalArtifact) {
		found++
		if a.PackageID != "" {
			if packages[a.PackageID] == nil {
				p := &DiscoveredPackage{ID: a.PackageID, Artifacts: map[string]int{}}
				pkgDir := filepath.Dir(a.Dir)
				var details cpi.PackageSingleData
				if data, err := c.readFile(filepath.Join(pkgDir, filepath.Base(pkgDir)+".json")); err == nil && json.Unmarshal(data, &details) == nil {
					p.Name, p.ShortText, p.Description = details.Root.Name, details.Root.ShortText, details.Root.Description
				}
				packages[a.PackageID] = p
			}
			packages[a.PackageID].Artifacts[a.Type]++
		}
		if a.Type == "Integration" && strings.HasPrefix(a.ID, testtools.IDPrefix) {
			d.SkippedTestTooling = append(d.SkippedTestTooling, a.ID)
			return
		}
		if a.Type == "Integration" {
			fsys, err := c.dirFS(a.Dir)
			var facts *IFlowFacts
			if err == nil {
				facts, err = AnalyzeIFlow(fsys)
			}
			if facts == nil {
				facts = &IFlowFacts{ID: path.Base(a.Rel)}
			}
			facts.PackageID, facts.Path = a.PackageID, a.Rel
			if err != nil {
				facts.Error = err.Error()
				d.Errors = append(d.Errors, fmt.Sprintf("iflow %s: %v", a.Rel, err))
			}
			d.IFlows = append(d.IFlows, *facts)
		}
		if a.Type == "ScriptCollection" {
			fsys, err := c.dirFS(a.Dir)
			facts := &ScriptCollectionFacts{}
			if err == nil {
				facts, err = AnalyzeScriptCollection(fsys)
			}
			facts.PackageID, facts.Path = a.PackageID, a.Rel
			if facts.ID == "" {
				facts.ID = path.Base(a.Rel)
			}
			if err != nil {
				facts.Error = err.Error()
				d.Errors = append(d.Errors, fmt.Sprintf("script collection %s: %v", a.Rel, err))
			}
			d.ScriptCollections = append(d.ScriptCollections, *facts)
		}
	}, func(err error) { d.Errors = append(d.Errors, err.Error()) })
	if err != nil {
		return nil, err
	}
	if found == 0 {
		// a run that finds nothing must not report success and overwrite
		// the discovery with an empty one (cpicli#98)
		if entries, _ := os.ReadDir(dir); len(entries) > 0 {
			return nil, output.Usagef("no artifact folder (with META-INF/MANIFEST.MF) found below %s: expected <package>/<artifact>/ as written by sync or snapshot%s",
				dir, map[bool]string{true: " (" + strings.Join(d.Errors, "; ") + ")", false: ""}[len(d.Errors) > 0])
		}
	}
	for _, id := range sortedMapKeys(packages) {
		d.Packages = append(d.Packages, *packages[id])
	}
	d.Summary = summarize(d)
	return d, nil
}

// LocalArtifact is an artifact directory (with META-INF/MANIFEST.MF) in a
// local content tree.
type LocalArtifact struct {
	// Dir is the directory, Rel its slash-separated path below the root.
	Dir, Rel string
	// ID is the Bundle-SymbolicName (the folder name if missing).
	ID string
	// PackageID is the parent folder when the artifact is two levels below
	// the root (layout <package>/<artifact>, as written by sync).
	PackageID string
	Type      string
}

// WalkLocalArtifacts calls fn for every artifact directory below dir (.git is
// skipped, artifact directories are not descended into). Unreadable entries
// are reported to onErr. Symbolic links are not followed (see
// WalkLocalArtifactsFollow).
func WalkLocalArtifacts(ctx context.Context, dir string, fn func(LocalArtifact), onErr func(error)) error {
	return walkLocalArtifacts(ctx, dir, false, nil, fn, onErr)
}

// WalkLocalArtifactsFollow is WalkLocalArtifacts that also follows symbolic
// links to directories (package and artifact folders linked in from several
// repositories, cpicli#98). A directory reached twice (a link loop, or two
// links to one folder) is walked once; Rel is the path through the link.
func WalkLocalArtifactsFollow(ctx context.Context, dir string, fn func(LocalArtifact), onErr func(error)) error {
	return walkLocalArtifacts(ctx, dir, true, nil, fn, onErr)
}

// confinement keeps a walk and its reads below a root: paths are resolved,
// checked against the resolved root and then read through os.Root, which
// refuses a link leading out of it (cpicli#101). A nil confinement reads
// the file system directly.
type confinement struct {
	root *os.Root
	real string
}

func newConfinement(root string) (*confinement, error) {
	real, err := filepath.EvalSymlinks(root)
	if err == nil {
		real, err = filepath.Abs(real)
	}
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(real)
	if err != nil {
		return nil, err
	}
	return &confinement{root: r, real: real}, nil
}

// rel is p's resolved path relative to the root, or an error when it leads
// outside.
func (c *confinement) rel(p string) (string, error) {
	real, err := filepath.EvalSymlinks(p)
	if err == nil {
		real, err = filepath.Abs(real)
	}
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(c.real, real)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", fmt.Errorf("%s leads outside the root %s: not followed", p, c.real)
	}
	return filepath.ToSlash(r), nil
}

func (c *confinement) readFile(p string) ([]byte, error) {
	if c == nil {
		return os.ReadFile(p)
	}
	r, err := c.rel(p)
	if err != nil {
		return nil, err
	}
	return fs.ReadFile(c.root.FS(), r)
}

func (c *confinement) dirFS(p string) (fs.FS, error) {
	if c == nil {
		return os.DirFS(p), nil
	}
	r, err := c.rel(p)
	if err != nil {
		return nil, err
	}
	return fs.Sub(c.root.FS(), r)
}

func (c *confinement) readDir(p string) ([]fs.DirEntry, error) {
	if c == nil {
		return os.ReadDir(p)
	}
	r, err := c.rel(p)
	if err != nil {
		return nil, err
	}
	return fs.ReadDir(c.root.FS(), r)
}

func (c *confinement) stat(p string) (fs.FileInfo, error) {
	if c == nil {
		return os.Stat(p)
	}
	r, err := c.rel(p)
	if err != nil {
		return nil, err
	}
	return fs.Stat(c.root.FS(), r)
}

func walkLocalArtifacts(ctx context.Context, root string, follow bool, c *confinement, fn func(LocalArtifact), onErr func(error)) error {
	seen := map[string]bool{}
	var walk func(p, rel string) error
	walk = func(p, rel string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if follow {
			real, err := filepath.EvalSymlinks(p)
			if err != nil {
				onErr(err)
				return nil
			}
			if seen[real] {
				return nil
			}
			seen[real] = true
		}
		if c != nil {
			if _, err := c.rel(p); err != nil {
				onErr(err)
				return nil
			}
		}
		if mf, err := c.readFile(filepath.Join(p, "META-INF", "MANIFEST.MF")); err == nil {
			if rel == "" {
				rel = "." // the root is an artifact
			}
			a := LocalArtifact{Dir: p, Rel: rel}
			if parts := strings.Split(rel, "/"); len(parts) == 2 {
				a.PackageID = parts[0]
			}
			h := parseManifest(mf)
			a.Type = artifactTypeOf(h["SAP-BundleType"])
			a.ID, _, _ = strings.Cut(h["Bundle-SymbolicName"], ";")
			if a.ID = strings.TrimSpace(a.ID); a.ID == "" {
				a.ID = path.Base(rel)
			}
			fn(a)
			return nil
		}
		entries, err := c.readDir(p)
		if err != nil {
			onErr(err)
			return nil
		}
		for _, e := range entries {
			if e.Name() == ".git" {
				continue
			}
			child := filepath.Join(p, e.Name())
			isDir := e.IsDir()
			if !isDir && follow && e.Type()&fs.ModeSymlink != 0 {
				st, err := c.stat(child)
				if err != nil {
					onErr(fmt.Errorf("%s: %w", child, err))
					continue
				}
				isDir = st.IsDir()
			}
			if !isDir {
				continue
			}
			if err := walk(child, path.Join(rel, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root, "")
}

func artifactTypeOf(bundleType string) string {
	switch bundleType {
	case "IntegrationFlow":
		return "Integration"
	case "":
		return "Unknown"
	}
	return bundleType
}

func summarize(d *Discovery) DiscoverySummary {
	s := DiscoverySummary{Packages: len(d.Packages), IFlows: len(d.IFlows), ArtifactTypes: map[string]int{}, ScriptSteps: map[string]int{}}
	var pkgIDs, flowIDs, flowNames []string
	for _, p := range d.Packages {
		pkgIDs = append(pkgIDs, p.ID)
		for t, n := range p.Artifacts {
			s.ArtifactTypes[t] += n
		}
	}
	counters := map[string]map[string]int{}
	add := func(list string, values ...string) {
		if counters[list] == nil {
			counters[list] = map[string]int{}
		}
		for _, v := range values {
			if v != "" {
				counters[list][v]++
			}
		}
	}
	scripts := map[string]*SharedScript{}
	for _, f := range d.IFlows {
		flowIDs = append(flowIDs, f.ID)
		if f.Name != "" {
			flowNames = append(flowNames, f.Name)
		}
		for _, tr := range f.Triggers {
			add("triggers", tr.Adapter)
		}
		add("sender", f.SenderAdapters...)
		add("receiver", f.ReceiverAdapters...)
		for step, n := range f.Steps {
			counters["steps"] = increment(counters["steps"], step, n)
		}
		if f.ExceptionSubprocess {
			s.WithExceptionSubprocess++
		}
		empty := false
		for _, es := range f.ExceptionSubprocesses {
			empty = empty || es.Steps == 0
			add("exceptionEnds", es.Ends...)
		}
		if empty {
			s.EmptyExceptionSubprocess++
		}
		s.ScriptSteps["collection"] += len(f.CollectionScripts)
		s.ScriptSteps["local"] += max(0, f.ScriptSteps-len(f.CollectionScripts))
		for _, c := range f.CollectionScripts {
			add("collectionCalls", c.Collection+"/"+c.Script)
		}
		add("log", f.LogLevel)
		add("returnException", f.ReturnExceptionToSender)
		add("params", f.Parameters...)
		add("creds", f.CredentialRefs...)
		add("headers", f.HeadersSet...)
		add("properties", f.PropertiesSet...)
		add("runtime", f.RuntimeStatus)
		for _, sc := range f.Scripts {
			add("lang", sc.Language)
			add("scriptNames", sc.Name)
			add("customHeaders", sc.CustomHeaders...)
			key := sc.Hash
			if scripts[key] == nil {
				scripts[key] = &SharedScript{Name: sc.Name, Hash: sc.Hash}
			}
			if !slices.Contains(scripts[key].IFlows, f.ID) {
				scripts[key].IFlows = append(scripts[key].IFlows, f.ID)
			}
		}
	}
	s.PackageNaming, s.IFlowNaming, s.IFlowNames = naming(pkgIDs), naming(flowIDs), naming(flowNames)
	s.Triggers = top(counters["triggers"], 1)
	s.SenderAdapters, s.ReceiverAdapters = top(counters["sender"], 1), top(counters["receiver"], 1)
	s.Steps, s.LogLevels, s.ReturnExceptionToSender = top(counters["steps"], 1), top(counters["log"], 1), top(counters["returnException"], 1)
	s.ScriptLanguages, s.ScriptNames = top(counters["lang"], 1), top(counters["scriptNames"], 2)
	s.CustomHeaderProperties = top(counters["customHeaders"], 1)
	s.HeadersSet, s.PropertiesSet = top(counters["headers"], 1), top(counters["properties"], 1)
	s.ParameterKeys, s.CredentialRefs = top(counters["params"], 1), top(counters["creds"], 1)
	s.RuntimeStatuses = top(counters["runtime"], 1)
	s.ExceptionSubprocessEnds, s.CollectionScriptCalls = top(counters["exceptionEnds"], 1), top(counters["collectionCalls"], 1)
	s.SharedScripts = []SharedScript{}
	for _, sc := range scripts {
		if len(sc.IFlows) > 1 {
			sort.Strings(sc.IFlows)
			s.SharedScripts = append(s.SharedScripts, *sc)
		}
	}
	sort.Slice(s.SharedScripts, func(i, j int) bool {
		a, b := s.SharedScripts[i], s.SharedScripts[j]
		if len(a.IFlows) != len(b.IFlows) {
			return len(a.IFlows) > len(b.IFlows)
		}
		return a.Name < b.Name
	})
	if len(s.SharedScripts) > topN {
		s.SharedScripts = s.SharedScripts[:topN]
	}
	return s
}

func increment(m map[string]int, k string, n int) map[string]int {
	if m == nil {
		m = map[string]int{}
	}
	m[k] += n
	return m
}

// top returns the most frequent values (at least min occurrences).
func top(m map[string]int, min int) []Count {
	out := []Count{}
	for v, n := range m {
		if n >= min {
			out = append(out, Count{Value: v, Count: n})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Value < out[j].Value
	})
	if len(out) > topN {
		out = out[:topN]
	}
	return out
}

var reSegment = regexp.MustCompile(`[_\-. ]`)

func naming(ids []string) NamingStats {
	st := NamingStats{Separators: map[string]int{}, Prefixes: []Count{}, Examples: []string{}}
	prefixes := map[string]int{}
	for _, id := range ids {
		style := "none"
		switch {
		case strings.Contains(id, "_"):
			style = "underscore"
		case strings.Contains(id, "-"):
			style = "hyphen"
		case strings.Contains(id, "."):
			style = "dot"
		case strings.Contains(id, " "):
			style = "space"
		case strings.ToLower(id) != id && strings.ToUpper(id) != id:
			style = "camelCase"
		}
		st.Separators[style]++
		if parts := reSegment.Split(id, 2); len(parts) == 2 && parts[0] != "" {
			prefixes[parts[0]]++
		}
	}
	st.Prefixes = top(prefixes, 2)
	if len(st.Prefixes) > 10 {
		st.Prefixes = st.Prefixes[:10]
	}
	sorted := slices.Clone(ids)
	sort.Strings(sorted)
	for i := 0; i < len(sorted) && i < 8; i++ {
		// spread the examples over the sorted list
		st.Examples = append(st.Examples, sorted[i*len(sorted)/min(8, len(sorted))])
	}
	return st
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// WriteDiscovery writes d as indented JSON to file, creating its directory.
func WriteDiscovery(d *Discovery, file string) error {
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return statefile.WriteFile(file, append(data, '\n'), 0o644)
}
