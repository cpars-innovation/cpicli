package scope

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cpars-innovation/cpicli/internal/exitcode"
	"github.com/cpars-innovation/cpicli/pkg/httpclnt"
	"github.com/cpars-innovation/cpicli/pkg/odatatime"
	"github.com/cpars-innovation/cpicli/pkg/testtools"
)

// Refusal is the error for an operation outside the scope (exit code 9,
// errorCategory "scope"). It names the resource only as the caller gave it,
// so a refusal looks the same whether the resource exists or not.
type Refusal struct {
	Resource Resource
	Action   string
	Reason   string // when the request could not be classified
	// Audit says what really decided, e.g. which other flow owns a URL,
	// where Reason must stay generic. It is for logs the caller cannot read
	// (a gateway's), never part of Error() (cpicli#63).
	Audit string
}

func (r *Refusal) Error() string {
	if r.Reason != "" {
		return "scope: " + r.Reason
	}
	return fmt.Sprintf("scope: %s of %s is not granted", r.Action, r.Resource)
}

// ExitCode implements output.ExitCoder.
func (r *Refusal) ExitCode() int { return exitcode.Scope }

// ToolingPrefix starts the IDs of cpictl's own test tooling flows. Only the
// three of them with their exact IDs (harness, receiver stub, XSLT test
// flow) are tooling: a scope that grants "test" may read and call them
// wherever they are installed, but never change them. Their messages are
// decided by the flow they tested (toolingTarget). Their Partner Directory
// partners (stub answers, stylesheets under test) may be written with "test".
// Any other flow with the prefix (a copy of the harness, a generated script
// test flow) is decided by its package like any flow, and its endpoints,
// except a script test flow's, are refused (cpicli#65): a copy of the harness
// reaches any ProcessDirect address without the harness check.
const ToolingPrefix = testtools.IDPrefix

func toolingFlow(id string) bool {
	return id == testtools.HarnessID || id == testtools.StubID || id == testtools.XSLTID
}

// toolingCopy: a flow named like the tooling that is not one of it, nor a
// generated script test flow.
func toolingCopy(id string) bool {
	return strings.HasPrefix(id, ToolingPrefix) && !toolingFlow(id) && !strings.HasPrefix(id, testtools.ScriptIDPrefix)
}

func toolingPartner(pid string) bool { return pid == testtools.XSLTPID || pid == testtools.StubPID }

// Guard enforces a scope on every tenant request of the process (see
// httpclnt.SetGuard): writes outside the scope are refused before they are
// sent, lists are filtered, single reads of out-of-scope resources refused.
type Guard struct {
	Scope *Scope
	// Fetch reads a tenant path for the guard's own lookups (artifact to
	// package, message to flow). It runs through the guarded executer; the
	// guard recognises its own requests by their context.
	Fetch func(ctx context.Context, path string) ([]byte, error)
	// Endpoints, when set, is the tenant's endpoint list shared with other
	// guards of the same tenant; nil: the guard reads its own with Fetch.
	Endpoints *EndpointCache
	// OnRefuse is called for every refusal (events, audit); may be nil.
	OnRefuse func(*Refusal)
	// Refresh is the minimum time between two rebuilds of the artifact map
	// on an unknown artifact (default 30 s).
	Refresh time.Duration
	// ProcessDirectAddresses returns the ProcessDirect sender addresses of
	// a flow (ops.ProcessDirectAddresses). Without it, calls through the
	// test harness are refused: the harness reaches any address.
	ProcessDirectAddresses func(ctx context.Context, artifactID string) ([]string, error)
	// Addresses, when set, holds the ProcessDirect addresses of the
	// tenant's deployed flows, shared with the other guards of the same
	// tenant (the cpictl gateway); it enables the test harness like
	// ProcessDirectAddresses. nil: the guard keeps its own, read with
	// ProcessDirectAddresses.
	Addresses *AddressCache

	mu           sync.Mutex
	artifacts    map[string]string    // artifact ID -> package (allowed packages only)
	builtAt      time.Time            // last successful build of artifacts
	failedAt     time.Time            // last failed build (zero after a success)
	building     chan struct{}        // closed when the running build ends
	messages     map[string]string    // message GUID -> flow, for messages seen in allowed answers (a tooling message: the flow it tested)
	children     map[string]string    // IDs of runs, steps, traces, attachments, store entries -> flow of their message
	tooling      map[string]bool      // message GUIDs and child IDs of tooling messages: decided with "test" on the flow tested
	targets      map[string]string    // correlation ID -> allowed flow outside the tooling that shares it
	noTarget     map[string]time.Time // correlation ID -> until when "no allowed flow" holds
	correlations map[string]string    // tooling message GUID -> correlation ID ("": not looked up)
	ownEndpoints *EndpointCache       // when Endpoints is nil
	ownAddresses *AddressCache        // when Addresses is nil
	tenant       string               // scheme://host:port of the tenant API
}

type internalKey struct{}

// internal marks the guard's own lookups.
func internal(ctx context.Context) context.Context {
	return context.WithValue(ctx, internalKey{}, true)
}

func isInternal(ctx context.Context) bool {
	v, _ := ctx.Value(internalKey{}).(bool)
	return ctx != nil && v
}

// decision is what a request needs, and how its answer is filtered.
type decision struct {
	need   []need
	filter func(g *Guard, body []byte) ([]byte, error)
	record func(g *Guard, r *httpclnt.GuardRequest, body []byte) // remember IDs from an allowed answer
	allow  bool                                                  // no check needed (metadata, CSRF token)
	// paged: a filtered answer may carry the guard's __next (nextPage): the
	// request selects nothing but pages (no $filter or other selection, or
	// on a Partner Directory list $filter=Pid eq a partner the scope reads)
	paged bool
}

type need struct {
	res    Resource
	action string
	// toolingWrite: a write the test tooling's own partners may take with
	// "test" (stub answers, stylesheets under test); not set for deletes of
	// whole partners
	toolingWrite bool
	// param is the Partner Directory parameter ID a request names; for the
	// tooling's partners it decides whose the parameter is (toolingParamOwned)
	param string
	// entity: the partner itself, without its parameters
	entity bool
}

func (g *Guard) refuse(r *Refusal) error {
	if g.OnRefuse != nil {
		g.OnRefuse(r)
	}
	return r
}

// Before implements httpclnt.Guard.
func (g *Guard) Before(r *httpclnt.GuardRequest) error {
	_, err := g.Check(r)
	return err
}

// Access is one permission a request needed.
type Access struct {
	Resource Resource
	Action   string
}

// Checked describes a request Check allowed.
type Checked struct {
	// Accesses are the permissions the request needed (for an audit
	// record); empty for lists, which are filtered after the answer, and for
	// requests that need none ($metadata, CSRF token).
	Accesses []Access
	// ReadsAnswer: After filters the answer or remembers IDs from it, so a
	// proxy must pass the whole answer through After. Otherwise the answer
	// may be streamed to the caller unchanged.
	ReadsAnswer bool
}

// Check decides r like Before and reports what the request touches.
func (g *Guard) Check(r *httpclnt.GuardRequest) (Checked, error) {
	if isInternal(r.Ctx) && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		return Checked{}, nil
	}
	d, err := g.classify(r)
	if err != nil {
		return Checked{}, err
	}
	c := Checked{ReadsAnswer: d.filter != nil || d.record != nil}
	for _, n := range d.need {
		if err := g.check(r.Ctx, n); err != nil {
			return Checked{}, err
		}
		c.Accesses = append(c.Accesses, Access{Resource: n.res, Action: n.action})
	}
	return c, nil
}

// After implements httpclnt.Guard.
func (g *Guard) After(r *httpclnt.GuardRequest, status int, _ http.Header, body []byte) ([]byte, error) {
	if isInternal(r.Ctx) || status < 200 || status > 299 {
		return body, nil
	}
	d, err := g.classify(r)
	if err != nil {
		return nil, err
	}
	if d.filter != nil {
		next := ""
		if d.paged {
			next = nextPage(r.Path, body)
		}
		if body, err = d.filter(g, body); err != nil {
			return nil, err
		}
		if next != "" {
			body = withNext(body, next)
		}
	}
	if d.record != nil {
		d.record(g, r, body)
	}
	return body, nil
}

// check decides one need, resolving an artifact's package when required.
func (g *Guard) check(ctx context.Context, n need) error {
	res := n.res
	switch res.Kind {
	case KindArtifact:
		if !ValidID(res.ID) {
			return g.refuse(&Refusal{Resource: Resource{Kind: res.Kind, ID: res.ID}, Action: n.action})
		}
		if toolingFlow(res.ID) && (n.action == ActionRead || n.action == ActionTest) && g.Scope.Grants(ActionTest) {
			return nil
		}
		// the tooling is trusted by every team's tests: a scope may not
		// create, change, deploy or delete a flow of it, nor one named like
		// it, so that installing it needs an unscoped run (cpicli#65)
		if (toolingFlow(res.ID) || toolingCopy(res.ID)) && n.action != ActionRead && n.action != ActionTest && n.action != ActionDownload {
			return g.refuse(&Refusal{Resource: Resource{Kind: KindArtifact, ID: n.res.ID, Package: n.res.Package}, Action: n.action,
				Reason: "cpictl's test tooling (" + ToolingPrefix + "*) is installed and changed without a scope (cpictl test tools install)"})
		}
		if res.Package == "" {
			res.Package = g.packageOf(ctx, res.ID)
		}
		if !g.Scope.Allows(res, n.action) {
			// name the artifact only as given: no package for artifacts outside
			return g.refuse(&Refusal{Resource: Resource{Kind: KindArtifact, ID: n.res.ID, Package: n.res.Package}, Action: n.action})
		}
	case KindPackage, KindPartner:
		if !ValidID(res.ID) || !g.Scope.Allows(res, n.action) {
			if res.Kind == KindPartner && toolingPartner(res.ID) && g.Scope.Grants(ActionTest) && (n.action == ActionRead || n.toolingWrite) {
				if n.entity && n.action == ActionRead || g.toolingParamOwned(ctx, n.param) {
					return nil
				}
				if n.param != "" {
					return g.refuse(&Refusal{Resource: res, Action: n.action, Reason: fmt.Sprintf(
						"under a scope, a stub rule or stylesheet under test needs an ID that starts with a flow or partner of the scope and a dot, e.g. <flowId>.%s (not %q)", n.param, n.param)})
				}
			}
			return g.refuse(&Refusal{Resource: res, Action: n.action})
		}
	default:
		allowed := g.Scope.Allows(res, n.action)
		if fn := checkKind[res.Kind]; fn != nil {
			allowed = fn(g, ctx, n)
		}
		if !allowed {
			return g.refuse(&Refusal{Resource: res, Action: n.action})
		}
	}
	return nil
}

// --- artifact to package --------------------------------------------------

var designtimeTypes = []string{"Integration", "ValueMapping", "MessageMapping", "ScriptCollection"}

// packageOf returns the package of an artifact in an allowed package, or "".
// It lists the artifacts of the allowed packages (a few calls) instead of
// every package; the map is rebuilt when it is older than Refresh.
//
// One rebuild runs at a time, detached from the caller's context, so a
// cancelled request does not fail it for everyone. While it runs, callers
// answer from the last good map if it is at most mapMaxStale old (a team's
// map of 200 packages takes a minute to list, longer than a client waits);
// only without such a map they wait for the rebuild. A failed rebuild keeps
// the last good map, retried after mapRetry; that map is trusted at most
// mapMaxStale after it was built, then lookups are refused until a rebuild
// succeeds.
func (g *Guard) packageOf(ctx context.Context, id string) string {
	for {
		g.mu.Lock()
		pkg := g.artifacts[id]
		age := time.Since(g.builtAt)
		fresh := g.artifacts != nil && age <= cmpDuration(g.Refresh, 30*time.Second)
		// a known artifact is trusted only while the map is fresh: an
		// artifact that moved to another package (or was deleted and
		// created again elsewhere) must not keep the access its old
		// package gave
		if fresh || g.Fetch == nil {
			g.mu.Unlock()
			return pkg
		}
		usable := g.artifacts != nil && age <= max(mapMaxStale, g.Refresh)
		if !g.failedAt.IsZero() && time.Since(g.failedAt) < mapRetry {
			g.mu.Unlock()
			if usable {
				return pkg
			}
			return ""
		}
		if ch := g.building; ch != nil {
			g.mu.Unlock()
			if usable {
				return pkg
			}
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				return ""
			}
		}
		ch := make(chan struct{})
		g.building = ch
		g.mu.Unlock()
		if usable {
			go g.rebuildArtifactMap(ctx, ch)
			return pkg
		}
		g.rebuildArtifactMap(ctx, ch)
	}
}

// rebuildArtifactMap builds the artifact map detached from ctx and closes ch
// when it is done.
func (g *Guard) rebuildArtifactMap(ctx context.Context, ch chan struct{}) {
	m, err := func() (m map[string]string, err error) {
		// a panic while listing the packages must not leave g.building set
		// (every caller would wait) or end the process (the rebuild may run
		// in its own goroutine); a panic in a per-package listing still does,
		// as before
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("listing the artifacts failed: %v", p)
			}
		}()
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mapBuildTimeout)
		defer cancel()
		return g.buildArtifactMap(bctx)
	}()
	g.mu.Lock()
	if err == nil {
		g.artifacts, g.builtAt, g.failedAt = m, time.Now(), time.Time{}
	} else {
		g.failedAt = time.Now()
	}
	g.building = nil
	g.mu.Unlock()
	close(ch)
}

const (
	// mapRetry is the pause after a failed rebuild of the artifact map.
	mapRetry = 5 * time.Second
	// mapMaxStale is how long the last good artifact map is used while a
	// rebuild runs or after rebuilds failed.
	mapMaxStale = 5 * time.Minute
	// mapBuildTimeout limits one rebuild.
	mapBuildTimeout = 2 * time.Minute
	// mapParallel is how many packages a rebuild lists at once.
	mapParallel = 8
)

// maxDiscardedReads is how many of its own reads an endpoint lookup lets
// Invalidate discard before it refuses.
const maxDiscardedReads = 3

// pdClockSkew allows for the tenant's clock being behind the guard's when
// ModifiedAt is compared with the address map's build time.
const pdClockSkew = time.Minute

func cmpDuration(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// buildArtifactMap lists the artifacts of every allowed package. Any failed
// call fails the whole map: a partial map would drop artifacts.
func (g *Guard) buildArtifactMap(ctx context.Context) (map[string]string, error) {
	ctx = internal(ctx)
	// the package list takes no $select on a tenant ("$select is not supported")
	body, err := g.Fetch(ctx, "/api/v1/IntegrationPackages")
	if err != nil {
		return nil, err
	}
	var pkgs []string
	for _, p := range results(body) {
		if pkg, _ := p["Id"].(string); g.Scope.SeesPackage(pkg) {
			pkgs = append(pkgs, pkg)
		}
	}
	var (
		mu    sync.Mutex
		m     = map[string]string{}
		first error
		wg    sync.WaitGroup
		slots = make(chan struct{}, mapParallel)
	)
	for _, pkg := range pkgs {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			for _, t := range designtimeTypes {
				b, err := g.Fetch(ctx, "/api/v1/IntegrationPackages("+httpKey(pkg)+")/"+t+"DesigntimeArtifacts?$select=Id")
				mu.Lock()
				if err != nil {
					first = cmp.Or(first, err)
					mu.Unlock()
					return
				}
				for _, a := range results(b) {
					if id, _ := a["Id"].(string); id != "" {
						m[id] = pkg
					}
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if first != nil {
		return nil, first
	}
	return m, nil
}

func httpKey(s string) string { return "'" + url.PathEscape(strings.ReplaceAll(s, "'", "''")) + "'" }

// --- answers --------------------------------------------------------------

// results returns the entries of an OData v2 collection answer.
func results(body []byte) []map[string]any {
	var v struct {
		D struct {
			Results []map[string]any `json:"results"`
		} `json:"d"`
	}
	if json.Unmarshal(body, &v) != nil {
		return nil
	}
	return v.D.Results
}

// filterResults keeps the collection entries keep accepts; a single entity
// passes only if keep accepts it.
// nextPage is the link to the page after a list answer while the tenant
// has more entries (by its __count) and sent no __next of its own. The
// filter removes the count, and the entries it hides make a page shorter:
// without the link a client stepping by what it received would read
// entries again or stop in front of a page of hidden ones (cpicli#82). It
// says only that more entries follow, and how many the tenant put in this
// page; the total stays hidden.
func nextPage(path string, body []byte) string {
	var v struct {
		D struct {
			Results []json.RawMessage `json:"results"`
			Count   string            `json:"__count"`
			Next    string            `json:"__next"`
		} `json:"d"`
	}
	if json.Unmarshal(body, &v) != nil || v.D.Next != "" || len(v.D.Results) == 0 {
		return ""
	}
	u, err := url.Parse(path)
	if err != nil {
		return ""
	}
	q := u.Query()
	skip, _ := strconv.Atoi(q.Get("$skip"))
	total, err := strconv.Atoi(v.D.Count)
	if err != nil || skip < 0 || skip+len(v.D.Results) >= total {
		return ""
	}
	q.Set("$skip", strconv.Itoa(skip+len(v.D.Results)))
	u.RawQuery = strings.ReplaceAll(q.Encode(), "%24", "$")
	return u.String()
}

// pageOnly are the query options that page or shape a list without
// selecting entries: the guard's __next on such a list says only how many
// entries a page held, never whether entries matching a condition exist.
var pageOnly = []string{"$top", "$skip", "$inlinecount", "$select", "$orderby", "$format"}

// pdFields are the plain properties of the Partner Directory entities a
// scope's $select may name (no navigation into other entities).
var pdFields = []string{"Pid", "Id", "Value", "ContentType", "CreatedBy", "CreatedTime", "LastModifiedBy", "LastModifiedTime",
	"Agency", "Scheme", "Hexagency", "Hexscheme", "Hexid", "User"}

// pdPageOnly are pageOnly without $orderby, which a Partner Directory list
// never takes under a scope (cpicli#83).
var pdPageOnly = []string{"$top", "$skip", "$inlinecount", "$format"}

// reFilterPid is the one $filter a Partner Directory list takes under a
// scope, as cpictl sends it.
var reFilterPid = regexp.MustCompile(`^Pid eq '((?:[^']|'')*)'$`)

// pdListQuery decides the query of a Partner Directory list: a $filter
// only as Pid eq '<partner>' for a partner the scope reads (or a tooling
// partner, with test). Any other filter could ask the tenant about hidden
// partners and values (startswith(Pid,…), Value eq …): the filtered answer
// hides the rows, but a page link or the answer's timing would still tell
// (cpicli#82). paged reports whether the answer may carry __next.
func (g *Guard) pdListQuery(q url.Values) (paged bool, reason string) {
	// the filter first, whatever else the query holds (round 3: an extra key
	// skipped it); then only paging and shaping options
	paged = true
	if f, ok := q["$filter"]; ok {
		m := reFilterPid.FindStringSubmatch(f[0])
		if len(f) != 1 || m == nil {
			return false, "under a scope, a Partner Directory list takes only $filter=Pid eq '<partner>'"
		}
		pid := strings.ReplaceAll(m[1], "''", "'")
		switch {
		case toolingPartner(pid) && g.Scope.Grants(ActionTest):
			paged = false // shared by teams: rows of others stay hidden, without a page link
		case !g.allowsPartner(pid, ActionRead):
			return false, "under a scope, a Partner Directory list takes only $filter=Pid eq '<partner>' for a partner of the scope"
		}
	}
	for k := range q {
		switch {
		case k == "$orderby":
			// the order of hidden rows among visible ones (by Value: next to
			// a value the caller wrote) would tell about hidden values
			return false, "under a scope, a Partner Directory list takes no $orderby"
		case k == "$select":
			fields := strings.Split(q.Get(k), ",")
			for i := range fields {
				fields[i] = strings.TrimSpace(fields[i])
				if !slices.Contains(pdFields, fields[i]) {
					return false, "under a scope, a Partner Directory list selects only " + strings.Join(pdFields, ", ")
				}
			}
			if !slices.Contains(fields, "Pid") {
				// the rows are decided by Pid: without it every row is hidden
				return false, "under a scope, a Partner Directory list's $select must include Pid"
			}
		case k == "$filter" || slices.Contains(pdPageOnly, k):
		case k == "$skiptoken": // the tenant's own __next
			paged = false
		default:
			return false, "under a scope, a Partner Directory list takes only $filter=Pid eq '<partner>' and paging options, not " + k
		}
	}
	return paged, ""
}

// withNext sets d.__next of a filtered list answer.
func withNext(body []byte, next string) []byte {
	var v map[string]any
	if json.Unmarshal(body, &v) != nil {
		return body
	}
	d, _ := v["d"].(map[string]any)
	if d == nil {
		return body
	}
	if _, list := d["results"].([]any); !list {
		return body
	}
	d["__next"] = next
	out, err := json.Marshal(v)
	if err != nil {
		return body
	}
	return out
}

func filterResults(body []byte, keep func(map[string]any) bool) ([]byte, error) {
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, &Refusal{Reason: "unreadable answer withheld"}
	}
	d, _ := v["d"].(map[string]any)
	if d == nil {
		return nil, &Refusal{Reason: "unexpected answer withheld"}
	}
	list, ok := d["results"].([]any)
	if !ok { // a single entity
		if keep(d) {
			return body, nil
		}
		return nil, &Refusal{Reason: "answer outside the scope withheld"}
	}
	kept := make([]any, 0, len(list))
	for _, e := range list {
		if m, ok := e.(map[string]any); ok && keep(m) {
			kept = append(kept, e)
		}
	}
	d["results"] = kept
	delete(d, "__count") // the total would reveal hidden entries
	return json.Marshal(v)
}

func str(m map[string]any, path ...string) string {
	var cur any = m
	for _, k := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = mm[k]
	}
	s, _ := cur.(string)
	return s
}

// collectIDs gathers the values of ID fields anywhere in an answer.
func collectIDs(v any, into map[string]bool) {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if s, ok := x.(string); ok && (k == "Id" || k == "TraceId" || k == "RunId" || k == "StepId" || k == "MessageGuid") {
				into[s] = true
			}
			collectIDs(x, into)
		}
	case []any:
		for _, x := range t {
			collectIDs(x, into)
		}
	}
}

// --- classification -------------------------------------------------------

var (
	reKey = `'((?:[^']|'')*)'`
	// the designtime types the guard knows (designtimeTypes): another type
	// is an unknown URL
	reTypes         = `(Integration|ValueMapping|MessageMapping|ScriptCollection)`
	rePackage       = regexp.MustCompile(`^IntegrationPackages\(` + reKey + `\)(?:/` + reTypes + `DesigntimeArtifacts)?$`)
	reArtifact      = regexp.MustCompile(`^` + reTypes + `DesigntimeArtifacts\(Id=` + reKey + `,Version=` + reKey + `\)(/.*)?$`)
	reSaveAsVersion = regexp.MustCompile(`^` + reTypes + `DesigntimeArtifactSaveAsVersion$`)
	reRuntime       = regexp.MustCompile(`^IntegrationRuntimeArtifacts\(` + reKey + `\)(/.*)?$`)
	reMessage       = regexp.MustCompile(`^MessageProcessingLogs\(` + reKey + `\)(/.*)?$`)
	reChild         = regexp.MustCompile(`^(MessageProcessingLogAttachments|MessageStoreEntries|MessageProcessingLogRuns|MessageProcessingLogRunSteps|TraceMessages)\(` + `([^)]*)` + `\)(/.*)?$`)
	rePDParam       = regexp.MustCompile(`^(String|Binary)Parameters\(Pid=` + reKey + `,Id=` + reKey + `\)(/.*)?$`)
	rePartner       = regexp.MustCompile(`^Partners\(` + reKey + `\)(/.*)?$`)
)

// key decodes an OData key literal taken from an escaped path.
// childKey is the ID a child entity is recorded under: its key, or for the
// compound key of a run step (RunId='…',ChildCount=n) its run, which the
// run list recorded as a child of the message's flow.
func childKey(raw string) string {
	k := key(raw)
	if !strings.Contains(k, "=") {
		return strings.Trim(k, "'")
	}
	for part := range strings.SplitSeq(k, ",") {
		if name, v, ok := strings.Cut(part, "="); ok && strings.TrimSpace(name) == "RunId" {
			return strings.Trim(strings.TrimSpace(v), "'")
		}
	}
	return k // an unknown compound key: matches nothing recorded
}

func key(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		s = u
	}
	return strings.ReplaceAll(s, "''", "'")
}

func queryParam(q url.Values, name string) string {
	v := q.Get(name)
	return strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(v, "'"), "'"), "''", "'")
}

func write(method string) bool { return method != http.MethodGet && method != http.MethodHead }

// tenantAreas maps the first path segment of tenant-wide collections to their
// scope area.
var tenantAreas = map[string]string{
	"KeystoreEntries": "keystore", "HistoryKeystoreEntries": "keystore", "CertificateResources": "keystore",
	"CertificateChainResources": "keystore", "KeyPairGenerationRequests": "keystore", "SSHKeyGenerationRequests": "keystore",
	"PgpKeyEntries": "keystore", "PgpPublicKeyrings": "keystore", "PgpSecretKeyrings": "keystore", "PgpKeyringPublicResources": "keystore",
	"UserCredentials": "credentials", "OAuth2ClientCredentials": "credentials", "SecureParameters": "credentials", "OAuth2AuthorizationCodes": "credentials",
	"Queues": "jms", "MessagingQueues": "jms", "MessagingMessages": "jms", "JmsBrokers": "jms", "RetryMessagingMessages": "jms",
	"MoveMessagingMessages": "jms", "activateQueue": "jms", "deactivateQueue": "jms",
	"Variables": "variables", "NumberRanges": "numberranges", "DataStores": "datastores", "DataStoreEntries": "datastores",
	"AccessPolicies": "accesspolicies", "ArtifactReferences": "accesspolicies",
	"LogFiles": "logfiles", "LogFileArchives": "logfiles",
	"activateExternalLogging": "settings", "deactivateExternalLogging": "settings", "ExternalLoggingActivationStatus": "settings",
	"ArchivingConfigurations": "settings", "activateArchivingConfiguration": "settings", "ArchivingKeyPerformanceIndicators": "settings",
	"IntegrationConnections": "settings", "AuditLogs": "auditlog", "IdMapFromIds": "idmappings", "IdMapToIds": "idmappings",
	"IdempotentRepositoryEntries": "idempotency", "IntegrationDesigntimeLocks": "locks",
}

const (
	apiPrefix = "/api/v1/"
	opsPrefix = "/Operations/"
)

func (g *Guard) classify(r *httpclnt.GuardRequest) (decision, error) {
	p, rawQuery, _ := strings.Cut(r.Path, "?")
	api := strings.HasPrefix(p, apiPrefix) || p+"/" == apiPrefix || strings.HasPrefix(p, opsPrefix)
	if reason := unsafeRequest(p, r.Header, api); reason != "" {
		return decision{}, g.refuse(&Refusal{Reason: reason})
	}
	q, err := url.ParseQuery(rawQuery)
	if api {
		if reason := unsafeQuery(q, err); reason != "" {
			return decision{}, g.refuse(&Refusal{Reason: reason})
		}
	}
	switch {
	case strings.HasPrefix(p, apiPrefix) || p+"/" == apiPrefix:
		g.mu.Lock()
		if g.tenant == "" {
			g.tenant = r.Base
		}
		g.mu.Unlock()
		return g.classifyAPI(r, strings.TrimPrefix(p, strings.TrimSuffix(apiPrefix, "/")), q)
	case strings.HasPrefix(p, opsPrefix):
		return g.classifyOperations(r, strings.TrimPrefix(p, opsPrefix))
	case strings.HasPrefix(p, "/apiportal/"):
		return decision{}, g.refuse(&Refusal{Reason: "API Management is not available under a scope"})
	}
	return g.classifyEndpoint(r)
}

// unsafeRequest refuses what a server could read differently from the
// guard, which decides on the literal path: dot segments (also encoded, or
// with a path parameter as Tomcat reads "..;"), encoded slashes,
// backslashes and percent signs, empty segments, control characters, and
// in API paths any ";" (no ID contains one). Also method overrides, which
// make a checked POST a DELETE, and compressed bodies the guard cannot read.
func unsafeRequest(path string, header map[string]string, api bool) string {
	for k, v := range header {
		switch strings.ToLower(k) {
		case "x-http-method", "x-http-method-override", "x-method-override":
			return "method override headers are not available under a scope"
		case "content-encoding":
			if v != "" && !strings.EqualFold(v, "identity") {
				return "compressed request bodies are not available under a scope"
			}
		}
	}
	if !strings.HasPrefix(path, "/") {
		return "the request path is not accepted under a scope"
	}
	segs := strings.Split(path[1:], "/")
	for i, seg := range segs {
		dec, err := url.PathUnescape(seg)
		bad := err != nil || strings.ContainsAny(dec, "/\\%") || strings.ContainsFunc(dec, func(r rune) bool { return r < 0x20 || r == 0x7f }) ||
			(seg == "" && i < len(segs)-1) || (api && strings.Contains(dec, ";"))
		if name, _, _ := strings.Cut(dec, ";"); name == "." || name == ".." {
			bad = true
		}
		if bad {
			return "the request path is not accepted under a scope"
		}
	}
	return ""
}

// unsafeQuery refuses query strings the guard and the tenant could read
// differently: unparsable ones and repeated parameters (also differing in
// case), where the guard reads the first and the tenant may take the last.
func unsafeQuery(q url.Values, parseErr error) string {
	if parseErr != nil {
		return "the query is not accepted under a scope"
	}
	seen := map[string]bool{}
	for k, v := range q {
		lk := strings.ToLower(k)
		if len(v) > 1 || seen[lk] {
			return "repeated query parameter " + k + " is not accepted under a scope"
		}
		seen[lk] = true
		// system query options only as cpictl writes them: the guard checks
		// $expand by name, and a tenant that read $EXPAND or an option the
		// guard does not know would get past that check (cpicli#77); so would
		// one with blanks around it, a look-alike dollar or an encoded one
		if strings.ContainsAny(k, "$\uff04\ufe69") || strings.Contains(strings.ToLower(k), "%24") || strings.TrimSpace(k) != k {
			if !slices.Contains(systemQueryOptions, k) {
				return "query option " + k + " is not accepted under a scope"
			}
		}
	}
	return ""
}

// systemQueryOptions are the OData system query options a request may carry
// under a scope, in this spelling only.
var systemQueryOptions = []string{"$expand", "$filter", "$select", "$top", "$skip", "$skiptoken", "$inlinecount",
	"$format", "$orderby", "$count"}

// messageSubPaths and runtimeSubPaths are the sub-paths of a message and a
// runtime artifact a scope allows: the lists cpictl reads. Anything below
// them could navigate to content checked only as a read.
var (
	messageSubPaths = []string{"", "/ErrorInformation", "/ErrorInformation/$value", "/Attachments", "/MessageStoreEntries",
		"/Runs", "/CustomHeaderProperties", "/AdapterAttributes"}
	runtimeSubPaths = []string{"", "/ErrorInformation", "/ErrorInformation/$value"}
)

// expandAllowed lists the $expand values a request may carry, by collection:
// an expansion can return related entities the scope does not grant (the
// artifacts of a package past the artifact patterns).
var expandAllowed = map[string][]string{
	"ServiceEndpoints":                           {"EntryPoints"},
	"MessageProcessingLogCustomHeaderProperties": {"Log"},
}

func (g *Guard) classifyAPI(r *httpclnt.GuardRequest, p string, q url.Values) (decision, error) {
	p = strings.TrimPrefix(p, "/")
	first, _, _ := strings.Cut(p, "(")
	first, _, _ = strings.Cut(first, "/")
	if exp := q.Get("$expand"); exp != "" {
		_, tenantWide := tenantAreas[first]
		ok := tenantWide || slices.Contains(expandAllowed[p], exp) ||
			(strings.Contains(p, "/RunSteps") && exp == "RunStepProperties") ||
			(strings.Contains(p, "/DesignGuidelineExecutionResults(") && exp == "DesignGuidelines")
		if !ok {
			return decision{}, g.refuse(&Refusal{Reason: "$expand=" + exp + " on " + first + " is not available under a scope"})
		}
	}
	d, err := g.classifyAPIPath(r, p, q)
	if err == nil && d.filter != nil && write(r.Method) {
		// a list the guard filters is read-only: no create, update or delete
		// through it unless modelled explicitly
		return decision{}, g.refuse(&Refusal{Reason: r.Method + " on " + first + " is not available under a scope"})
	}
	return d, err
}

func (g *Guard) classifyAPIPath(r *httpclnt.GuardRequest, p string, q url.Values) (decision, error) {
	m := r.Method
	art := func(id, action string) decision {
		return decision{need: []need{{res: Resource{Kind: KindArtifact, ID: id}, action: action}}}
	}
	switch {
	case p == "" || p == "$metadata":
		return decision{allow: true}, nil

	case p == "$batch":
		ops, err := batchOperations(r.Header, r.Body)
		if err != nil {
			return decision{}, g.refuse(&Refusal{Reason: "$batch: " + err.Error()})
		}
		var needs []need
		for _, op := range ops {
			d, err := g.classify(&httpclnt.GuardRequest{Ctx: r.Ctx, Method: op.method, Base: r.Base, Path: op.path, Header: op.header, Body: op.body})
			if err != nil {
				return decision{}, err
			}
			if d.filter != nil || d.record != nil {
				return decision{}, g.refuse(&Refusal{Reason: "list and message reads in a $batch are not available under a scope"})
			}
			needs = append(needs, d.need...)
		}
		return decision{need: needs}, nil

	case p == "IntegrationPackages":
		if m == http.MethodPost {
			if err := g.writeBody(r.Body, ""); err != nil {
				return decision{}, err
			}
			return decision{need: []need{{res: Resource{Kind: KindPackage, ID: bodyField(r.Body, "Id")}, action: ActionUpload}}}, nil
		}
		return decision{filter: func(g *Guard, b []byte) ([]byte, error) {
			return filterResults(b, func(e map[string]any) bool { return g.Scope.SeesPackage(str(e, "Id")) })
		}}, nil

	case rePackage.MatchString(p):
		mm := rePackage.FindStringSubmatch(p)
		pkg := key(mm[1])
		res := Resource{Kind: KindPackage, ID: pkg}
		if mm[2] != "" { // artifacts of the package
			if write(m) {
				// creating through the navigation: the artifact lands in this
				// package, whatever the body says
				if m != http.MethodPost {
					return decision{}, g.refuse(&Refusal{Reason: m + " on the artifacts of a package is not available under a scope"})
				}
				if err := g.writeBody(r.Body, ""); err != nil {
					return decision{}, err
				}
				if bp := bodyField(r.Body, "PackageId"); bp != "" && bp != pkg {
					return decision{}, g.refuse(&Refusal{Reason: "the artifact's package does not match the request"})
				}
				return decision{need: []need{{res: Resource{Kind: KindArtifact, ID: bodyField(r.Body, "Id"), Package: pkg}, action: ActionUpload}}}, nil
			}
			return decision{need: []need{{res: res, action: ActionRead}}, filter: func(g *Guard, b []byte) ([]byte, error) {
				return filterResults(b, func(e map[string]any) bool {
					return g.Scope.Allows(Resource{Kind: KindArtifact, ID: str(e, "Id"), Package: pkg}, ActionRead)
				})
			}}, nil
		}
		switch m {
		case http.MethodDelete:
			return decision{need: []need{{res: res, action: ActionDelete}}}, nil
		case http.MethodGet, http.MethodHead:
			return decision{need: []need{{res: res, action: ActionRead}}}, nil
		}
		if err := g.writeBody(r.Body, pkg); err != nil {
			return decision{}, err
		}
		return decision{need: []need{{res: res, action: ActionUpload}}}, nil

	case slices.Contains([]string{"IntegrationDesigntimeArtifacts", "ValueMappingDesigntimeArtifacts", "MessageMappingDesigntimeArtifacts", "ScriptCollectionDesigntimeArtifacts"}, p):
		if m != http.MethodPost {
			return decision{}, g.refuse(&Refusal{Reason: "listing all artifacts of the tenant is not available under a scope"})
		}
		if err := g.writeBody(r.Body, ""); err != nil {
			return decision{}, err
		}
		return decision{need: []need{{res: Resource{Kind: KindArtifact, ID: bodyField(r.Body, "Id"), Package: bodyField(r.Body, "PackageId")}, action: ActionUpload}}}, nil

	case reArtifact.MatchString(p):
		mm := reArtifact.FindStringSubmatch(p)
		id, sub := key(mm[2]), mm[4]
		if !ValidID(key(mm[3])) { // "active" or "1.0.3"
			return decision{}, g.refuse(&Refusal{Reason: "the artifact version is not accepted under a scope"})
		}
		switch {
		case m == http.MethodDelete && sub == "":
			return art(id, ActionDelete), nil
		case write(m) && strings.HasPrefix(sub, "/$links/Configurations"):
			return art(id, ActionConfigure), nil
		case write(m):
			if sub == "" {
				if err := g.writeBody(r.Body, id); err != nil {
					return decision{}, err
				}
			}
			return art(id, ActionUpload), nil
		case strings.Contains(sub, "$value"): // the artifact, or one of its resources
			return art(id, ActionDownload), nil
		}
		return art(id, ActionRead), nil

	case strings.HasPrefix(p, "Deploy") && strings.HasSuffix(p, "DesigntimeArtifact"):
		return art(queryParam(q, "Id"), ActionDeploy), nil
	case p == "ValidateIntegrationDesigntimeArtifact" || p == "ExecuteIntegrationDesigntimeArtifactsGuidelines":
		return art(queryParam(q, "Id"), ActionRead), nil
	case p == "UpsertValMaps":
		return art(queryParam(q, "Id"), ActionUpload), nil
	case reSaveAsVersion.MatchString(p):
		// the version label of an artifact: the same need as changing it
		// (PUT …DesigntimeArtifacts(Id=…,Version='active')), cpicli#95; only
		// as cpictl sends it: POST, no body, Id and SaveAsVersion only
		if m != http.MethodPost || len(bytes.TrimSpace(r.Body)) != 0 {
			return decision{}, g.refuse(&Refusal{Reason: m + " /api/v1/" + p + " is accepted under a scope only as a POST without a body"})
		}
		for k := range q {
			if k != "Id" && k != "SaveAsVersion" {
				return decision{}, g.refuse(&Refusal{Reason: "query parameter " + k + " of " + p + " is not accepted under a scope"})
			}
		}
		if v := queryParam(q, "SaveAsVersion"); !ValidID(v) {
			return decision{}, g.refuse(&Refusal{Reason: "the artifact version is not accepted under a scope"})
		}
		return art(queryParam(q, "Id"), ActionUpload), nil

	case p == "IntegrationRuntimeArtifacts":
		return decision{filter: func(g *Guard, b []byte) ([]byte, error) {
			return filterResults(b, func(e map[string]any) bool { return g.allowsArtifact(r.Ctx, str(e, "Id"), ActionRead) })
		}}, nil
	case reRuntime.MatchString(p):
		mm := reRuntime.FindStringSubmatch(p)
		if !slices.Contains(runtimeSubPaths, mm[2]) {
			return decision{}, g.refuse(&Refusal{Reason: m + " /api/v1/IntegrationRuntimeArtifacts(…)" + mm[2] + " is not available under a scope"})
		}
		if m == http.MethodDelete {
			return art(key(mm[1]), ActionDeploy), nil
		}
		return art(key(mm[1]), ActionRead), nil
	case strings.HasPrefix(p, "BuildAndDeployStatus("):
		return decision{allow: true}, nil

	case p == "ServiceEndpoints":
		return decision{filter: func(g *Guard, b []byte) ([]byte, error) {
			return filterResults(b, func(e map[string]any) bool { return g.allowsArtifact(r.Ctx, str(e, "Name"), ActionRead) })
		}}, nil

	case p == "MessageProcessingLogs":
		return decision{filter: func(g *Guard, b []byte) ([]byte, error) {
			hidden := g.prefetchTooling(r.Ctx, results(b))
			return filterResults(b, func(e map[string]any) bool { return !hidden[str(e, "MessageGuid")] && g.allowsLog(r.Ctx, e) })
		}, record: (*Guard).recordMessages}, nil
	case reMessage.MatchString(p):
		mm := reMessage.FindStringSubmatch(p)
		// the tenant navigates into children (Attachments('…')/$value is the
		// attachment's content): only the lists cpictl reads, whose
		// contents are then read through their own IDs (download)
		if !slices.Contains(messageSubPaths, mm[2]) || write(m) {
			return decision{}, g.refuse(&Refusal{Reason: m + " /api/v1/MessageProcessingLogs(…)" + mm[2] + " is not available under a scope"})
		}
		guid := key(mm[1])
		// the message and its lists; contents are read through their own IDs (download)
		return decision{need: []need{{res: Resource{Kind: "message", ID: guid}, action: ActionRead}}, record: (*Guard).recordChildren}, nil
	case reChild.MatchString(p):
		mm := reChild.FindStringSubmatch(p)
		action := ActionRead
		if strings.Contains(mm[3], "$value") || strings.Contains(mm[3], "TraceMessages") || mm[1] == "TraceMessages" {
			action = ActionDownload
		}
		d := decision{need: []need{{res: Resource{Kind: "child", ID: childKey(mm[2])}, action: action}}}
		// IDs are recorded from SAP's lists only: a $value answer is the
		// payload the flow wrote, and IDs in it must not become children of
		// the flow (#52); the payload is then streamed, not buffered
		if !strings.Contains(mm[3], "$value") {
			d.record = (*Guard).recordChildren
		}
		return d, nil
	case p == "MessageProcessingLogCustomHeaderProperties":
		return decision{filter: func(g *Guard, b []byte) ([]byte, error) {
			var logs []map[string]any
			for _, e := range results(b) {
				if l, _ := e["Log"].(map[string]any); l != nil {
					logs = append(logs, l)
				}
			}
			hidden := g.prefetchTooling(r.Ctx, logs)
			return filterResults(b, func(e map[string]any) bool {
				l, _ := e["Log"].(map[string]any)
				return l != nil && !hidden[str(l, "MessageGuid")] && g.allowsLog(r.Ctx, l)
			})
		}}, nil

	case p == "StringParameters" || p == "BinaryParameters" || p == "Partners" || p == "AlternativePartners" || p == "AuthorizedUsers":
		if write(m) {
			param := p == "StringParameters" || p == "BinaryParameters"
			return decision{need: []need{{res: Resource{Kind: KindPartner, ID: bodyField(r.Body, "Pid")}, action: ActionPDWrite, toolingWrite: param && m == http.MethodPost,
				param: bodyField(r.Body, "Id")}}}, nil
		}
		paged, reason := g.pdListQuery(q)
		if reason != "" {
			return decision{}, g.refuse(&Refusal{Reason: reason})
		}
		return decision{paged: paged, filter: func(g *Guard, b []byte) ([]byte, error) {
			return filterResults(b, func(e map[string]any) bool {
				if pid := str(e, "Pid"); toolingPartner(pid) && p != "Partners" {
					return g.Scope.Grants(ActionTest) && g.toolingParamOwned(r.Ctx, str(e, "Id"))
				}
				return g.allowsPartner(str(e, "Pid"), ActionRead)
			})
		}}, nil
	case rePDParam.MatchString(p):
		mm := rePDParam.FindStringSubmatch(p)
		action := ActionRead
		if write(m) {
			action = ActionPDWrite
		}
		return decision{need: []need{{res: Resource{Kind: KindPartner, ID: key(mm[2])}, action: action, toolingWrite: true, param: key(mm[3])}}}, nil
	case rePartner.MatchString(p):
		mm := rePartner.FindStringSubmatch(p)
		action := ActionRead
		if mm[2] != "" {
			// nothing below a partner: its parameters there (also by a key
			// naming another partner, Partners('X')/StringParameters(Pid='Y',…))
			// are not decided by the partner in the URL, and the answers are
			// not filtered. cpictl reads and writes parameters by their own
			// URLs (cpicli#82)
			return decision{}, g.refuse(&Refusal{Reason: "below a partner (" + p + ") is not available under a scope: use the parameter's own URL"})
		}
		if write(m) {
			action = ActionPDWrite
		}
		// the partner itself; below it (its parameters) only for partners
		// in the scope: the tooling's are read one parameter at a time
		return decision{need: []need{{res: Resource{Kind: KindPartner, ID: key(mm[1])}, action: action, entity: mm[2] == ""}}}, nil
	case strings.HasPrefix(p, "AlternativePartners(") || strings.HasPrefix(p, "AuthorizedUsers("):
		// keys without the partner ID: changes need the entry's partner
		if !write(m) {
			return decision{filter: func(g *Guard, b []byte) ([]byte, error) {
				return filterResults(b, func(e map[string]any) bool { return g.allowsPartner(str(e, "Pid"), ActionRead) })
			}}, nil
		}
		pid := g.lookupField(r.Ctx, apiPrefix+p, "Pid")
		return decision{need: []need{{res: Resource{Kind: KindPartner, ID: pid}, action: ActionPDWrite}}}, nil
	}

	first, _, _ := strings.Cut(p, "(")
	first, _, _ = strings.Cut(first, "/")
	if area, ok := tenantAreas[first]; ok {
		action := ActionRead
		if write(r.Method) {
			action = "write"
		}
		return decision{need: []need{{res: Resource{Kind: KindTenant, ID: area}, action: action}}}, nil
	}
	return decision{}, g.refuse(&Refusal{Reason: fmt.Sprintf("%s %s is not available under a scope", r.Method, "/api/v1/"+p)})
}

func (g *Guard) classifyOperations(r *httpclnt.GuardRequest, cmd string) (decision, error) {
	name, _, _ := strings.Cut(cmd, "?")
	switch name {
	case "com.sap.it.op.srv.web.cf.RuntimeLocationListCommand":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return decision{}, g.refuse(&Refusal{Reason: r.Method + " of the runtime locations is not available under a scope"})
		}
		// tenant-wide on purpose, the one tenant-wide read a scope allows
		// (cpicli#49): the names of the runtimes (cloudintegration, an
		// integration cell), no content and no credentials. Deploy status,
		// the runtime listing and the log level per runtime need it, also
		// for read-only scopes. TestGuardRuntimeLocationsAreTenantWide pins
		// it.
		return decision{allow: true}, nil
	case "com.sap.it.op.tmn.commands.dashboard.webui.IntegrationComponentsListCommand":
		return decision{filter: func(g *Guard, b []byte) ([]byte, error) { return g.filterComponents(r.Ctx, b), nil }}, nil
	case "com.sap.it.op.tmn.commands.dashboard.webui.IntegrationComponentSetMplLogLevelCommand":
		return decision{need: []need{{res: Resource{Kind: KindArtifact, ID: bodyField(r.Body, "artifactSymbolicName")}, action: ActionLogLevel}}}, nil
	}
	return decision{}, g.refuse(&Refusal{Reason: "/Operations/" + name + " is not available under a scope"})
}

// classifyEndpoint decides a request to a flow's runtime endpoint: allowed
// with "test" on the flow whose entry point covers it most specifically,
// among the entry points of every flow of the tenant. A call through the test harness must name a ProcessDirect address
// of an allowed flow.
func (g *Guard) classifyEndpoint(r *httpclnt.GuardRequest) (decision, error) {
	if !g.Scope.Grants(ActionTest) {
		return decision{}, g.refuse(&Refusal{Reason: "sending messages needs the test action"})
	}
	// The tenant continues a correlation ID the caller sends. The test
	// tooling's messages are decided by their correlation group (#48), so a
	// caller who chose one could join another team's test run and read it.
	for k := range r.Header {
		if strings.EqualFold(k, "SAP_MplCorrelationId") || strings.EqualFold(k, "SAP_MessageProcessingLogID") {
			return decision{}, g.refuse(&Refusal{Reason: "a test message may not set " + k + " under a scope (it would join another message's correlation group)"})
		}
	}
	written, _, _ := strings.Cut(withoutDefaultPort(r.Base)+r.Path, "?")
	target, ok := parseEndpoint(written, false)
	if !ok {
		return decision{}, g.refuse(&Refusal{Reason: "the endpoint " + written + " " + notAnEntryPoint})
	}
	flow, why, audit := g.endpointOwner(r.Ctx, target)
	if flow == "" {
		return decision{}, g.refuse(&Refusal{Reason: "the endpoint " + written + " " + why, Audit: audit})
	}
	if flow == testtools.HarnessID {
		addr := ""
		for k, v := range r.Header {
			if strings.EqualFold(k, testtools.HarnessAddressHeader) {
				addr = v
			}
		}
		c := g.addressCache()
		if c == nil {
			return decision{}, g.refuse(&Refusal{Reason: "the test harness (ProcessDirect tests) is off under this scope"})
		}
		to, read := g.processDirectFlow(r.Ctx, c, addr)
		if to == "" {
			return decision{}, g.refuse(&Refusal{Reason: fmt.Sprintf("the test harness may only call ProcessDirect addresses of flows in the scope (%q is not one)", addr)})
		}
		why, modified := g.runsAsRead(r.Ctx, to)
		if why != "" {
			return decision{}, g.refuse(&Refusal{Reason: fmt.Sprintf("the test harness may only call %q while flow %s runs the content the address was read from: %s", addr, to, why)})
		}
		// the addresses are read from designtime content: when the flow
		// changed after they were read (allowing for clock skew), read it
		// again now, so a new address of the flow is not decided by its old
		// one (cpicli#65). read is when the addresses that named the flow
		// were read; the cache keys them by deployment, so this only
		// happens when the flow changed and was deployed during the lookup.
		if modified.After(read.Add(-pdClockSkew)) {
			if !c.listensNow(internal(r.Ctx), to, addr) {
				return decision{}, g.refuse(&Refusal{Reason: fmt.Sprintf("the test harness may only call ProcessDirect addresses of flows in the scope (%q is not one)", addr),
					Audit: "flow " + to + " changed since its addresses were read and no longer listens on it"})
			}
		}
		return decision{need: []need{{res: Resource{Kind: KindArtifact, ID: to}, action: ActionTest}}}, nil
	}
	if toolingCopy(flow) {
		return decision{}, g.refuse(&Refusal{Reason: "the endpoint " + written + " " + notAnEntryPoint,
			Audit: "the URL belongs to flow " + flow + ", named like cpictl's test tooling but not one of its flows (" +
				testtools.HarnessID + ", " + testtools.StubID + ", " + testtools.XSLTID + ")"})
	}
	// another team's endpoint is refused like one that does not exist: the
	// refusal must not tell which addresses exist and whose flows they reach
	// (cpicli#54). With grants, read on a package does not mean test on it.
	// A flow the scope may read is named (the caller sees it anyway).
	if !g.mayTest(r.Ctx, flow) && !g.mayRead(r.Ctx, flow) {
		return decision{}, g.refuse(&Refusal{Reason: "the endpoint " + written + " " + notAnEntryPoint,
			Audit: "the URL belongs to flow " + flow + ", which the scope may neither read nor test"})
	}
	return decision{need: []need{{res: Resource{Kind: KindArtifact, ID: flow}, action: ActionTest}}}, nil
}

const notAnEntryPoint = "is not an entry point of a flow in the scope"

// mayTest and mayRead report whether the scope grants test or read on a
// flow, as check decides it, without a refusal.
func (g *Guard) mayTest(ctx context.Context, id string) bool { return g.mayOnFlow(ctx, id, ActionTest) }
func (g *Guard) mayRead(ctx context.Context, id string) bool { return g.mayOnFlow(ctx, id, ActionRead) }

func (g *Guard) mayOnFlow(ctx context.Context, id, action string) bool {
	switch {
	case !ValidID(id):
		return false
	case toolingFlow(id):
		return g.Scope.Grants(ActionTest)
	}
	return g.Scope.Allows(Resource{Kind: KindArtifact, ID: id, Package: g.packageOf(ctx, id)}, action)
}

// endpointOwner returns the flow a runtime URL reaches: the flow of the most
// specific entry point that covers it, among the entry points of every flow
// of the tenant (an exact entry point before a longer prefix before a
// shorter one). The caller's need on that flow decides. Two flows equally
// specific (also two flows listing the same URL), an entry point that could
// not be read, or none: "" with the reason for the caller (generic) and what
// decided, for the audit.
func (g *Guard) endpointOwner(ctx context.Context, target endpointPath) (flow, reason, audit string) {
	// the reason stays generic: the error would show the caller the
	// tenant's API path and answer
	entries, err := g.endpointCache().get(ctx)
	if err != nil {
		return "", "cannot be checked: the tenant's entry points could not be read", "reading ServiceEndpoints: " + err.Error()
	}
	// only the tenant-wide list decides: entry points seen in earlier
	// answers may belong to a flow that has moved since (cpicli#55)
	best, owners, variant, variantOf := -1, map[string]bool{}, -1, ""
	var bestURLs []string
	for _, e := range entries {
		n, differs := e.path.covers(target)
		switch {
		case n < 0:
		case differs:
			// a segment of the same name with parameters the runtime may
			// read as the entry point's (";V=2", ";v=02"): this entry point
			// makes what it is as specific as ambiguous
			if n > variant {
				variant, variantOf = n, cmp.Or(e.flow, "(unreadable)")+" "+e.url
			}
		case n > best:
			best, owners, bestURLs = n, map[string]bool{e.flow: true}, []string{e.url}
		case n == best:
			owners[e.flow] = true
			bestURLs = append(bestURLs, e.url)
		}
	}
	// two flows equally specific, or an entry point the guard could not
	// read (flow ""): refused, with the text of an unknown endpoint (the
	// caller learns nothing about the other flow)
	switch {
	case best < 0 && variant < 0:
		return "", notAnEntryPoint, "no entry point covers the URL"
	case variant >= best:
		return "", notAnEntryPoint, "the entry point " + variantOf + " may cover the URL with other parameters"
	case owners[""]:
		return "", notAnEntryPoint, "an entry point the guard cannot read covers the URL: " + strings.Join(bestURLs, ", ")
	case len(owners) > 1:
		return "", notAnEntryPoint, fmt.Sprintf("flows %s cover the URL equally (%s)",
			strings.Join(slices.Sorted(maps.Keys(owners)), ", "), strings.Join(bestURLs, ", "))
	}
	for f := range owners {
		return f, "", ""
	}
	return "", notAnEntryPoint, ""
}

// endpointCache is Endpoints, or the guard's own cache read with Fetch.
func (g *Guard) endpointCache() *EndpointCache {
	if g.Endpoints != nil {
		return g.Endpoints
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ownEndpoints == nil {
		g.ownEndpoints = &EndpointCache{Refresh: g.Refresh, Fetch: func(ctx context.Context, path string) ([]byte, error) {
			if g.Fetch == nil {
				return nil, errors.New("the guard has no Fetch")
			}
			return g.Fetch(ctx, path)
		}}
	}
	return g.ownEndpoints
}

// EndpointCache holds the entry points of every flow of one tenant, which
// decide whose flow a runtime URL reaches. It reads them with Fetch
// (ServiceEndpoints) at most every Refresh (default 30 seconds): one read at
// a time, and after a failed read not again for 5 seconds (refusing in
// between). Guards of the same tenant can share one through Guard.Endpoints,
// so that N users mean one read per Refresh, not N (cpicli#63). Without it,
// each guard keeps its own. Fetch must read the tenant directly (not through
// a guard). Share a cache only among guards whose Fetch uses the same API
// key: the list must be the tenant's whole list as that key sees it, never a
// union or a part of other keys' lists.
type EndpointCache struct {
	Fetch   func(ctx context.Context, path string) ([]byte, error)
	Refresh time.Duration

	mu       sync.Mutex
	entries  []endpointEntry
	builtAt  time.Time
	building chan struct{} // closed when the running read ends
	err      error         // the last read's error
	failedAt time.Time     // the last failed read (zero after a success)
	gen      uint64        // raised by Invalidate: an older read is not stored
}

// Invalidate makes the next decision read the list anew (after a deploy, for
// example).
//
// A read that is running when Invalidate is called may carry the list from
// before the change: it is not stored, and its callers read again
// (cpicli#65).
func (c *EndpointCache) Invalidate() {
	c.mu.Lock()
	c.builtAt, c.failedAt, c.err = time.Time{}, time.Time{}, nil
	c.gen++
	c.mu.Unlock()
}

// get returns the current entry points. An error leaves no decision: without
// every flow's entry points, an allowed one could cover another team's.
func (c *EndpointCache) get(ctx context.Context) ([]endpointEntry, error) {
	fresh := func() bool {
		return !c.builtAt.IsZero() && time.Since(c.builtAt) < cmpDuration(c.Refresh, 30*time.Second)
	}
	discarded := 0 // own reads thrown away by Invalidate
	for {
		c.mu.Lock()
		ch, lastErr := c.building, c.err
		switch {
		case fresh():
			entries := c.entries
			c.mu.Unlock()
			return entries, nil
		case ch == nil && lastErr != nil && time.Since(c.failedAt) < mapRetry:
			// a failed read is not repeated for every message in an outage
			c.mu.Unlock()
			return nil, lastErr
		case c.Fetch == nil:
			c.mu.Unlock()
			return nil, errors.New("the endpoint cache has no Fetch")
		case ch != nil:
			c.mu.Unlock()
			select {
			case <-ch:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			c.mu.Lock()
			ok, err, entries := fresh(), c.err, c.entries
			c.mu.Unlock()
			switch {
			case ok:
				return entries, nil
			case err != nil:
				return nil, err
			}
			continue
		}
		ch = make(chan struct{})
		c.building = ch
		gen := c.gen
		c.mu.Unlock()

		stale := false
		err := func() (err error) {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("reading the entry points failed: %v", p)
				}
			}()
			bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mapBuildTimeout)
			defer cancel()
			body, err := c.Fetch(internal(bctx), "/api/v1/ServiceEndpoints?$expand=EntryPoints")
			if err != nil {
				return err
			}
			eps := mergeEndpoints(body)
			c.mu.Lock()
			if c.gen == gen {
				c.entries, c.builtAt = eps, time.Now()
			} else {
				stale = true // invalidated while it ran
			}
			c.mu.Unlock()
			return nil
		}()
		c.mu.Lock()
		c.building, c.err, c.failedAt = nil, err, time.Time{}
		if err != nil {
			c.failedAt = time.Now()
		}
		entries := c.entries
		c.mu.Unlock()
		close(ch)
		switch {
		case err != nil:
			return nil, err
		case stale:
			// a list that keeps changing while it is read is refused
			// after a few tries, not read for ever
			if discarded++; discarded >= maxDiscardedReads {
				return nil, errors.New("the endpoint list changed during each read")
			}
			continue
		}
		return entries, nil
	}
}

// endpointEntry is one entry point of a flow; flow "" marks an entry point
// the guard could not read, which makes every URL it might cover ambiguous.
type endpointEntry struct {
	path endpointPath
	flow string
	url  string // as listed, for the audit
}

// mergeEndpoints lists the entry points of an endpoint list.
func mergeEndpoints(body []byte) []endpointEntry {
	var out []endpointEntry
	for _, e := range results(body) {
		eps, _ := e["EntryPoints"].(map[string]any)
		list, _ := eps["results"].([]any)
		for _, x := range list {
			if ep, ok := x.(map[string]any); ok {
				if u := str(ep, "Url"); u != "" {
					p, ok := parseEndpoint(withoutDefaultPort(u), true)
					if !ok {
						out = append(out, endpointEntry{path: rawEndpoint(withoutDefaultPort(u)), url: u})
						continue
					}
					out = append(out, endpointEntry{path: p, flow: str(e, "Name"), url: u})
				}
			}
		}
	}
	return out
}

// endpointPath is a runtime URL or an entry point the way the runtime routes
// it: per path segment the decoded name and its decoded parameters (";…").
// Matching URLs as written would let "/http/shared/bill%69ng" pass as below
// "/http/shared" while the tenant delivers it to "/http/shared/billing"
// (cpicli#55).
type endpointPath struct {
	origin string // scheme://host
	segs   []endpointSeg
	// wild: an entry point ending in "*"; the last segment's name is a prefix
	wild bool
}

type endpointSeg struct {
	name, params string
	// encoded: the parameters were percent-encoded as written; a runtime
	// may or may not decode them, so they prove nothing (cpicli#65)
	encoded bool
}

// parseEndpoint reads a runtime URL (entry false) or an entry point. A
// segment that cannot be decoded, or decodes to a separator, gives false.
func parseEndpoint(u string, entry bool) (endpointPath, bool) {
	var p endpointPath
	rest := u
	if i := strings.Index(u, "://"); i >= 0 {
		host, path, _ := strings.Cut(u[i+3:], "/")
		// host names are not case-sensitive
		p.origin, rest = strings.ToLower(u[:i+3]+host), "/"+path
		if path == "" && !strings.HasSuffix(u, "/") {
			rest = ""
		}
	}
	if entry {
		// an entry point the runtime would not list (no scheme, a query):
		// unreadable, so ambiguous (rawEndpoint)
		if p.origin == "" || strings.ContainsAny(rest, "?#") {
			return p, false
		}
		rest = strings.TrimSuffix(rest, "/")
		if r, ok := strings.CutSuffix(rest, "*"); ok {
			p.wild, rest = true, r
		}
	}
	if rest == "" {
		if p.wild {
			p.segs = []endpointSeg{{}}
		}
		return p, true
	}
	if !strings.HasPrefix(rest, "/") {
		return p, false
	}
	raws := strings.Split(rest[1:], "/")
	for i, raw := range raws {
		name, params, _ := strings.Cut(raw, ";")
		// in an entry point, a dot segment or an empty one (other than the
		// prefix of a closing "*") is unreadable too
		if entry && (name == "." || name == ".." || (raw == "" && !(p.wild && i == len(raws)-1))) {
			return p, false
		}
		n, err1 := url.PathUnescape(name)
		ps, err2 := url.PathUnescape(params)
		if err1 != nil || err2 != nil || strings.ContainsAny(n, "/\\;*") || strings.ContainsAny(ps, "/\\*") ||
			strings.Count(ps, ";") != strings.Count(params, ";") {
			return p, false
		}
		p.segs = append(p.segs, endpointSeg{name: n, params: ps, encoded: strings.Contains(params, "%")})
	}
	if p.wild && p.segs[len(p.segs)-1].params != "" {
		return p, false // "…;v=1*": what it covers is unclear
	}
	return p, true
}

// rawEndpoint is an entry point the guard cannot read, as a runtime might
// read it: the whole path decoded, dot segments resolved, the query dropped.
// If even that fails: its readable segments, then any segment. It owns
// nothing (flow ""), so wherever it covers a URL as specifically as an
// owner, the URL is refused.
func rawEndpoint(u string) endpointPath {
	u, _, _ = strings.Cut(u, "?")
	u, _, _ = strings.Cut(u, "#")
	origin, rest := u, ""
	if i := strings.Index(u, "://"); i >= 0 {
		host, path, _ := strings.Cut(u[i+3:], "/")
		origin, rest = strings.ToLower(u[:i+3]+host), "/"+path
	}
	if dec, err := url.PathUnescape(rest); err == nil && strings.HasPrefix(dec, "/") {
		p := endpointPath{origin: origin}
		p.wild = strings.HasSuffix(dec, "*")
		clean := path.Clean(strings.TrimSuffix(dec, "*"))
		if p.wild && strings.HasSuffix(strings.TrimSuffix(dec, "*"), "/") && clean != "/" {
			clean += "/"
		}
		for raw := range strings.SplitSeq(strings.TrimPrefix(clean, "/"), "/") {
			name, params, _ := strings.Cut(raw, ";")
			// decoded as a whole, its parameters prove nothing either
			p.segs = append(p.segs, endpointSeg{name: name, params: params, encoded: strings.Contains(rest, "%")})
		}
		return p
	}
	p, _ := parseEndpoint(u, true) // the readable segments
	p.segs = append(p.segs, endpointSeg{})
	for i := range p.segs {
		p.segs[i].params = ""
	}
	p.wild = true
	return p
}

// covers returns how specifically the entry point e covers the URL t, or -1:
// an exact entry point the highest, then by the length of what it fixes. A
// segment matches by its name, and by its parameters when the entry point's
// segment has some: ";v=1" and ";v=2" are different OData services
// (cpicli#56), while "billing;x" is "billing" to a servlet container.
//
// differs reports a covering by name only: some segment of the entry point
// has parameters the URL's segment does not have exactly, but may be read as
// having (paramsMayMatch). Such an entry point does not own the URL, but
// nothing as specific or less may decide it either (cpicli#57, #58).
func (e endpointPath) covers(t endpointPath) (n int, differs bool) {
	if e.origin != t.origin || len(t.segs) < len(e.segs) {
		return -1, false
	}
	for i, es := range e.segs {
		ts := t.segs[i]
		last := i == len(e.segs)-1
		switch {
		case last && e.wild:
			if !strings.HasPrefix(ts.name, es.name) {
				return -1, false
			}
		case es.name != ts.name:
			return -1, false
		case es.params == "":
		case es.encoded || ts.encoded:
			// as written, the parameters may read either way: never a
			// certain match, never a proven difference
			differs = true
		case es.params == ts.params:
		case paramsMayMatch(es.params, ts.params):
			differs = true
		default:
			return -1, false
		}
		n += 1 + len(es.name)
		if es.params != "" {
			n += 1 + len(es.params)
		}
	}
	switch {
	case e.wild:
		return n, differs
	case len(t.segs) == len(e.segs):
		return 1 << 20, differs
	}
	return n + 1, differs
}

// paramsMayMatch reports whether a runtime may read the URL segment's
// parameters as the entry point's. Only a difference the guard can prove
// rules that out: the entry point has a parameter k with a canonical integer
// value (0 or no leading zero, ASCII digits only), and the URL has k, spelled
// exactly so, only with other canonical integers. ";v=1" never matches
// ";v=2"; anything else may (";V=2", ";v=02", ";v=+2", ";v=2.0", ";v=",
// no ";v=" at all, full-width digits), because a runtime might read it as
// the entry point's version (cpicli#57, #65).
func paramsMayMatch(entry, url string) bool {
	return !paramsDiffer(entry, url)
}

func paramsDiffer(entry, url string) bool {
	canonical := func(v string) bool {
		if v == "" || (len(v) > 1 && v[0] == '0') {
			return false
		}
		for i := 0; i < len(v); i++ {
			if v[i] < '0' || v[i] > '9' {
				return false
			}
		}
		return true
	}
	split := func(s string) [][2]string {
		var out [][2]string
		for p := range strings.SplitSeq(s, ";") {
			k, v, _ := strings.Cut(p, "=")
			out = append(out, [2]string{k, v})
		}
		return out
	}
	urlParams := split(url)
	for _, e := range split(entry) {
		if e[0] == "" || !canonical(e[1]) {
			continue
		}
		found, differ := false, true
		for _, u := range urlParams {
			switch {
			case u[0] == e[0]:
				found = true
				if !canonical(u[1]) || u[1] == e[1] {
					differ = false
				}
			case strings.EqualFold(strings.TrimSpace(u[0]), e[0]):
				// another spelling of the key: a runtime may read it as k
				differ = false
			}
		}
		if found && differ {
			return true
		}
	}
	return false
}

// AddressCache holds the ProcessDirect sender addresses of a tenant's
// deployed integration flows, read from their active designtime content and
// keyed by the deployment (runtime version and DeployedOn): a flow is read
// again only after it was deployed again. A designtime change without a
// deployment keeps the old entry; runsAsRead refuses such a flow anyway.
// Guards of the same tenant may share one (the cpictl gateway): the entries
// do not depend on the caller, each guard looks up only its allowed flows.
type AddressCache struct {
	// Read returns the ProcessDirect sender addresses of a flow's active
	// designtime content (pdaddress.Reader); an error leaves the flow
	// without an address.
	Read func(ctx context.Context, artifactID string) ([]string, error)

	mu sync.Mutex
	// ponytail: never evicted; bounded by the flow IDs ever deployed on the tenant (one small entry each)
	flows map[string]pdEntry
}

type pdEntry struct {
	version, deployedOn string
	addrs               []string
	read                time.Time // when the read began
}

// deployedFlow is a row of the tenant's runtime artifact list.
type deployedFlow struct{ id, version, deployedOn string }

func (g *Guard) addressCache() *AddressCache {
	if g.Addresses != nil {
		return g.Addresses
	}
	if g.ProcessDirectAddresses == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ownAddresses == nil {
		g.ownAddresses = &AddressCache{Read: g.ProcessDirectAddresses}
	}
	return g.ownAddresses
}

// processDirectFlow returns the allowed, deployed flow whose ProcessDirect
// sender listens on addr, or "", and when the addresses that named it were
// read. The tenant's runtime list says which flows are deployed and how;
// only cached addresses of that deployment count, the others are read.
func (g *Guard) processDirectFlow(ctx context.Context, c *AddressCache, addr string) (string, time.Time) {
	if addr == "" || g.Fetch == nil {
		return "", time.Time{}
	}
	ictx := internal(ctx)
	g.packageOf(ictx, "") // make sure the artifact map exists
	body, err := g.Fetch(ictx, "/api/v1/IntegrationRuntimeArtifacts")
	if err != nil {
		return "", time.Time{}
	}
	g.mu.Lock()
	var flows []deployedFlow
	for _, a := range results(body) {
		f := deployedFlow{id: str(a, "Id"), version: str(a, "Version"), deployedOn: str(a, "DeployedOn")}
		// only integration flows have senders; an artifact outside the
		// allowed packages is never looked at
		if _, ok := g.artifacts[f.id]; ok && str(a, "Type") == "INTEGRATION_FLOW" && f.version != "" && f.deployedOn != "" {
			flows = append(flows, f)
		}
	}
	g.mu.Unlock()
	return c.find(ictx, flows, addr)
}

// find returns the flow of flows that listens on addr and when its addresses
// were read; flows without a cached entry for their deployment are read
// first, in parallel and detached from the caller (a client that gives up
// must not stop the reads: what is read is kept for the next call).
func (c *AddressCache) find(ctx context.Context, flows []deployedFlow, addr string) (string, time.Time) {
	var missing []deployedFlow
	c.mu.Lock()
	for _, f := range flows {
		e, ok := c.flows[f.id]
		if !ok || e.version != f.version || e.deployedOn != f.deployedOn {
			missing = append(missing, f)
		} else if slices.Contains(e.addrs, addr) {
			c.mu.Unlock()
			return f.id, e.read
		}
	}
	c.mu.Unlock()
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mapBuildTimeout)
	defer cancel()
	var (
		wg    sync.WaitGroup
		slots = make(chan struct{}, mapParallel)
		found string
		at    time.Time
	)
	for _, f := range missing {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			// a panic while reading a tenant archive must not end the
			// process: the flow gets no address, as on an error
			defer func() { _ = recover() }()
			start := time.Now()
			addrs, err := c.Read(bctx, f.id)
			if err != nil {
				return // an ambiguous archive or a failed read: no address
			}
			// ponytail: errors are not cached; an ambiguous archive is read on every lookup that misses (cache them per deployment if that costs)
			// ponytail: no single-flight; concurrent lookups after a start may read the same missing flows
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.flows == nil {
				c.flows = map[string]pdEntry{}
			}
			// keep the later of two concurrent reads of one deployment (safety
			// does not depend on it: the cpicli#65 check uses the read time of
			// the entry that answers)
			if e, ok := c.flows[f.id]; !ok || e.version != f.version || e.deployedOn != f.deployedOn || !start.Before(e.read) {
				c.flows[f.id] = pdEntry{version: f.version, deployedOn: f.deployedOn, addrs: addrs, read: start}
			}
			if slices.Contains(addrs, addr) {
				found, at = f.id, start
			}
		}()
	}
	wg.Wait()
	return found, at
}

// listensNow reads the addresses of flow anew and reports whether it listens
// on addr (the cpicli#65 re-read). The cache is not changed: its entry is
// keyed by the deployment the runtime list reported, which this read may
// not belong to.
func (c *AddressCache) listensNow(ctx context.Context, flow, addr string) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mapBuildTimeout)
	defer cancel()
	addrs, err := c.Read(bctx, flow)
	return err == nil && slices.Contains(addrs, addr)
}

// runsAsRead returns "" when flow runs the content its ProcessDirect
// addresses were read from (the active designtime version): started, the
// same version, and not changed after its deployment. Otherwise, or when
// the tenant's answers leave it open, the reason. The address map comes
// from designtime content; a flow that is not deployed, or runs an older
// version, may not listen on the address at all, and another team's flow
// might.
func (g *Guard) runsAsRead(ctx context.Context, flow string) (string, time.Time) {
	if g.Fetch == nil {
		return "the guard has no Fetch to read it", time.Time{}
	}
	ictx := internal(ctx)
	entity := func(path string) map[string]any {
		b, err := g.Fetch(ictx, path)
		if err != nil {
			return nil
		}
		var v struct {
			D map[string]any `json:"d"`
		}
		if json.Unmarshal(b, &v) != nil {
			return nil
		}
		return v.D
	}
	rt := entity("/api/v1/IntegrationRuntimeArtifacts(" + httpKey(flow) + ")")
	if rt == nil || str(rt, "Id") != flow {
		return "it is not deployed", time.Time{}
	}
	if st := str(rt, "Status"); st != "STARTED" {
		return "it is not running (status " + cmp.Or(st, "unknown") + ")", time.Time{}
	}
	dt := entity("/api/v1/IntegrationDesigntimeArtifacts(Id=" + httpKey(flow) + ",Version='active')")
	if dt == nil {
		return "its designtime artifact could not be read", time.Time{}
	}
	if rv, dv := str(rt, "Version"), str(dt, "Version"); rv == "" || rv != dv {
		return fmt.Sprintf("it runs version %q, the designtime artifact is version %q; deploy it first", rv, dv), time.Time{}
	}
	deployed, err1 := odatatime.Parse(str(rt, "DeployedOn"))
	modified, err2 := odatatime.Parse(str(dt, "ModifiedAt"))
	switch {
	case err1 != nil || err2 != nil || deployed.IsZero() || modified.IsZero():
		return "the tenant does not report when it was deployed and last changed", time.Time{}
	case modified.After(deployed):
		return "it was changed after its deployment; deploy it first", time.Time{}
	}
	return "", modified
}

// withoutDefaultPort drops :443 from https and :80 from http URLs: the
// executer writes the port, the tenant's entry points do not.
func withoutDefaultPort(u string) string {
	for _, d := range []struct{ scheme, port string }{{"https://", ":443"}, {"http://", ":80"}} {
		if after, ok := strings.CutPrefix(u, d.scheme); ok {
			host, rest, _ := strings.Cut(after, "/")
			host = strings.TrimSuffix(host, d.port)
			if rest != "" || strings.HasSuffix(u, "/") {
				return d.scheme + host + "/" + rest
			}
			return d.scheme + host
		}
	}
	return u
}

// --- helpers for decisions -------------------------------------------------

// bodyObject reads a write body: one JSON object, or the verbose form
// {"d":{...}} (the sole key "d" around an object, unwrapped once). Its keys
// must not repeat (also differing in case), be invalid UTF-8 or hold a NUL;
// no data may follow. With flat, every value must be plain (no object or
// array: an OData deep insert of other entities, cpicli#65). Otherwise ok is
// false: which key or value the tenant takes would be its choice.
func bodyObject(body []byte, flat bool) (fields map[string]any, ok bool) {
	if !utf8.Valid(body) {
		return nil, false
	}
	// a flat body nests two levels at most ({"d":{…}}): anything deeper is
	// refused by one linear scan before any of it is parsed (cpicli#75)
	if flat && jsonDepth(body) > 2 {
		return nil, false
	}
	// outer: the body's own object, where the first key may be the "d"
	// wrapper; with flat any other object or array value is refused before
	// it is read (a large nested value would cost seconds, cpicli#75)
	walk := func(b []byte, outer bool) (map[string]json.RawMessage, []string, bool) {
		dec := json.NewDecoder(bytes.NewReader(b))
		if t, err := dec.Token(); err != nil || t != json.Delim('{') {
			return nil, nil, false
		}
		raw, seen := map[string]json.RawMessage{}, map[string]bool{}
		var keys []string
		for dec.More() {
			t, err := dec.Token()
			if err != nil {
				return nil, nil, false
			}
			k, _ := t.(string)
			if seen[strings.ToLower(k)] || strings.ContainsRune(k, 0) || strings.ContainsRune(k, utf8.RuneError) {
				return nil, nil, false
			}
			seen[strings.ToLower(k)] = true
			if flat {
				rest := bytes.TrimLeft(b[dec.InputOffset():], " \t\r\n:")
				wrapper := outer && len(keys) == 0 && k == "d" && len(rest) > 0 && rest[0] == '{'
				if !wrapper && len(rest) > 0 && (rest[0] == '{' || rest[0] == '[') {
					return nil, nil, false
				}
				// "d" holds the wrapped object or nothing: any other value is
				// refused before it is read (a 51 MB string costs seconds)
				if strings.EqualFold(k, "d") && !wrapper {
					return nil, nil, false
				}
			}
			var v json.RawMessage
			if err := dec.Decode(&v); err != nil || replacementText(v) {
				return nil, nil, false
			}
			raw[k] = v
			// a cap before the rest is decoded: a body with a million keys
			// costs seconds of CPU (cpicli#66)
			if keys = append(keys, k); len(keys) > maxBodyKeys {
				return nil, nil, false
			}
		}
		if t, err := dec.Token(); err != nil || t != json.Delim('}') {
			return nil, nil, false
		}
		if _, err := dec.Token(); err != io.EOF {
			return nil, nil, false // trailing data
		}
		return raw, keys, true
	}
	raw, keys, ok := walk(body, true)
	if !ok {
		return nil, false
	}
	if len(keys) == 1 && keys[0] == "d" && bytes.HasPrefix(bytes.TrimSpace(raw["d"]), []byte("{")) {
		if raw, keys, ok = walk(raw["d"], false); !ok {
			return nil, false
		}
	}
	fields = map[string]any{}
	for _, k := range keys {
		var v any
		if err := json.Unmarshal(raw[k], &v); err != nil {
			return nil, false
		}
		switch v.(type) {
		case map[string]any, []any:
			if flat {
				return nil, false
			}
		}
		fields[k] = v
	}
	return fields, true
}

// jsonDepth is the deepest nesting of objects and arrays in a JSON text,
// outside strings (a linear scan; the text need not be valid JSON).
func jsonDepth(b []byte) int {
	depth, deepest, inString, escaped := 0, 0, false, false
	for _, c := range b {
		switch {
		case inString:
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
		case c == '"':
			inString = true
		case c == '{' || c == '[':
			if depth++; depth > deepest {
				deepest = depth
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	return deepest
}

// maxBodyKeys is the most keys a write body's object may have under a
// scope; cpictl's own bodies have fewer than 20.
const maxBodyKeys = 256

// replacementText reports whether a JSON value holds U+FFFD or an escaped
// surrogate (\ud800-\udfff): a lone surrogate decodes to U+FFFD, and the
// tenant may read either differently (cpicli#66). A valid escaped
// surrogate pair (an emoji written as \ud83d\ude00) is refused too: that
// fails closed, and cpictl's own bodies have none.
func replacementText(v []byte) bool {
	if bytes.ContainsRune(v, utf8.RuneError) {
		return true
	}
	lower := bytes.ToLower(v)
	for i := bytes.Index(lower, []byte(`\u`)); i >= 0; {
		if j := i + 2; j+2 <= len(lower) && (lower[j] == 'd' && lower[j+1] >= '8' && lower[j+1] <= 'f' || string(lower[j:j+min(4, len(lower)-j)]) == "fffd") {
			return true
		}
		next := bytes.Index(lower[i+2:], []byte(`\u`))
		if next < 0 {
			break
		}
		i += 2 + next
	}
	return false
}

// bodyField reads a top-level string field (in the exact case) of a JSON
// body, as bodyObject reads it. An unreadable body gives "": every decision
// that reads a body needs a valid ID from it, so an empty one is refused.
func bodyField(body []byte, field string) string {
	fields, ok := bodyObject(body, false)
	if !ok {
		return ""
	}
	v, _ := fields[field].(string)
	return v
}

// writeBody refuses a write body that is not flat (bodyObject; an empty body
// is), or whose Id (any case) names another entity than the URL (want "":
// a create, whose Id the caller reads with bodyField). __metadata, an
// object, is refused too: cpictl never sends it.
func (g *Guard) writeBody(body []byte, want string) error {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	fields, ok := bodyObject(body, true)
	if !ok {
		return g.refuse(&Refusal{Reason: "a write body with nested objects or arrays, repeated keys or other than one JSON object is not accepted under a scope"})
	}
	if want == "" {
		return nil
	}
	for k, v := range fields {
		if strings.EqualFold(k, "Id") {
			if id, _ := v.(string); id != want {
				return g.refuse(&Refusal{Reason: "the body's Id does not match the request"})
			}
		}
	}
	return nil
}

func (g *Guard) lookupField(ctx context.Context, path, field string) string {
	if g.Fetch == nil {
		return ""
	}
	b, err := g.Fetch(internal(ctx), path)
	if err != nil {
		return ""
	}
	var v struct {
		D map[string]any `json:"d"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	return str(v.D, field)
}

func (g *Guard) allowsArtifact(ctx context.Context, id, action string) bool {
	return g.check(ctx, need{res: Resource{Kind: KindArtifact, ID: id}, action: action}) == nil
}

func (g *Guard) allowsPartner(pid, action string) bool {
	if toolingPartner(pid) && action == ActionRead && g.Scope.Grants(ActionTest) {
		return true
	}
	return ValidID(pid) && g.Scope.Allows(Resource{Kind: KindPartner, ID: pid}, action)
}

// allowsLog decides a message processing log entry by its flow and package;
// a message of the test tooling by the flow it tested.
func (g *Guard) allowsLog(ctx context.Context, e map[string]any) bool {
	id, pkg := str(e, "IntegrationArtifact", "Id"), str(e, "IntegrationArtifact", "PackageId")
	if id == "" {
		return false
	}
	if toolingFlow(id) {
		return g.Scope.Grants(ActionTest) && g.toolingTarget(ctx, str(e, "MessageGuid"), str(e, "CorrelationId")) != ""
	}
	return g.Scope.Allows(Resource{Kind: KindArtifact, ID: id, Package: pkg}, ActionRead)
}

// reCorrelation is the form of a correlation ID (and a message GUID).
var reCorrelation = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// toolingTarget returns the flow a message of the test tooling tested, if
// the scope grants "test" on it, else "". The tooling's messages share
// their correlation ID with the flow they reach: harness -> flow under test
// -> receiver stub (verified on a tenant). Teams on one tenant share the
// tooling; without this, "test" anywhere read every team's test payloads
// (#48). A tooling message with no other flow in its group (an XSLT or
// script test run) is refused: nothing says whose it was.
func (g *Guard) toolingTarget(ctx context.Context, guid, correlation string) string {
	if g.Fetch == nil {
		return ""
	}
	if correlation == "" {
		correlation = g.correlationOf(ctx, guid)
	}
	if !reCorrelation.MatchString(correlation) {
		return ""
	}
	target := g.groupTarget(ctx, correlation)
	if target != "" {
		g.markTooling(guid, target)
	}
	return target
}

// noTargetTTL is how long "no allowed flow in this correlation group" is
// kept: the tested flow's log may be written a moment after the tooling's
// (a waiting test run sees it then), but a list of other teams' runs must
// not cost two SAP calls per row on every request (#51).
const noTargetTTL = 10 * time.Second

// maxToolingLookups caps the message lookups and the group lookups one
// answer may cause (each); rows beyond it are hidden in that answer (fail
// closed). Filter the list by flow to see them.
const maxToolingLookups = 100

// correlationOf returns a message's correlation ID (the list may have left
// the field out with $select), cached.
func (g *Guard) correlationOf(ctx context.Context, guid string) string {
	if !reCorrelation.MatchString(guid) {
		return ""
	}
	g.mu.Lock()
	c, ok := g.correlations[guid]
	g.mu.Unlock()
	if ok {
		return c
	}
	b, err := g.Fetch(internal(ctx), "/api/v1/MessageProcessingLogs("+httpKey(guid)+")?$select=CorrelationId")
	if err != nil {
		return ""
	}
	var v struct {
		D map[string]any `json:"d"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	c = str(v.D, "CorrelationId")
	g.mu.Lock()
	if g.correlations == nil {
		g.correlations = map[string]string{}
	}
	g.correlations[guid] = c
	g.mu.Unlock()
	return c
}

// groupTarget returns the allowed flow outside the tooling in a correlation
// group, or "", cached both ways ("" for noTargetTTL).
func (g *Guard) groupTarget(ctx context.Context, correlation string) string {
	g.mu.Lock()
	target := g.targets[correlation]
	until, refused := g.noTarget[correlation]
	g.mu.Unlock()
	if target != "" {
		return target
	}
	if refused && time.Now().Before(until) {
		return ""
	}
	b, err := g.Fetch(internal(ctx), "/api/v1/MessageProcessingLogs?$filter="+url.QueryEscape("CorrelationId eq '"+correlation+"'")+
		"&$select=MessageGuid,IntegrationArtifact&$top=50")
	if err != nil {
		return ""
	}
	for _, e := range results(b) {
		id := str(e, "IntegrationArtifact", "Id")
		if id == "" || toolingFlow(id) || !ValidID(id) {
			continue
		}
		// decided without a refusal event: the other flows of the group
		// are not what was asked for
		pkg := str(e, "IntegrationArtifact", "PackageId")
		if pkg == "" {
			pkg = g.packageOf(ctx, id)
		}
		if g.Scope.Allows(Resource{Kind: KindArtifact, ID: id, Package: pkg}, ActionTest) {
			target = id
			break
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if target != "" {
		if g.targets == nil {
			g.targets = map[string]string{}
		}
		g.targets[correlation] = target
		delete(g.noTarget, correlation)
	} else {
		if g.noTarget == nil {
			g.noTarget = map[string]time.Time{}
		}
		g.noTarget[correlation] = time.Now().Add(noTargetTTL)
	}
	return target
}

// prefetchTooling resolves the tooling rows of one answer before it is
// filtered: each correlation ID once, 8 lookups at a time, at most
// maxToolingLookups. It returns the message GUIDs beyond that, which this
// answer hides (a narrower list shows them).
func (g *Guard) prefetchTooling(ctx context.Context, rows []map[string]any) map[string]bool {
	hidden := map[string]bool{}
	if g.Fetch == nil || !g.Scope.Grants(ActionTest) {
		return hidden
	}
	var guids []string
	seenGUID := map[string]bool{}
	for _, e := range rows {
		if !toolingFlow(str(e, "IntegrationArtifact", "Id")) || str(e, "CorrelationId") != "" {
			continue
		}
		guid := str(e, "MessageGuid")
		g.mu.Lock()
		_, known := g.correlations[guid]
		g.mu.Unlock()
		if !known && reCorrelation.MatchString(guid) && !seenGUID[guid] {
			seenGUID[guid] = true
			guids = append(guids, guid)
		}
	}
	budget := maxToolingLookups
	if len(guids) > budget {
		for _, guid := range guids[budget:] {
			hidden[guid] = true
		}
		guids = guids[:budget]
	}
	parallel(guids, func(guid string) { g.correlationOf(ctx, guid) })
	budget = maxToolingLookups // groups: their own budget

	var groups []string
	seen := map[string]bool{}
	byGroup := map[string][]string{}
	for _, e := range rows {
		if !toolingFlow(str(e, "IntegrationArtifact", "Id")) || hidden[str(e, "MessageGuid")] {
			continue
		}
		c := str(e, "CorrelationId")
		if c == "" {
			g.mu.Lock()
			c = g.correlations[str(e, "MessageGuid")]
			g.mu.Unlock()
		}
		if !reCorrelation.MatchString(c) {
			continue
		}
		byGroup[c] = append(byGroup[c], str(e, "MessageGuid"))
		if seen[c] {
			continue
		}
		seen[c] = true
		g.mu.Lock()
		_, found := g.targets[c]
		until, refused := g.noTarget[c]
		g.mu.Unlock()
		if !found && !(refused && time.Now().Before(until)) {
			groups = append(groups, c)
		}
	}
	if len(groups) > budget {
		for _, c := range groups[max(budget, 0):] {
			for _, guid := range byGroup[c] {
				hidden[guid] = true
			}
		}
		groups = groups[:max(budget, 0)]
	}
	parallel(groups, func(c string) { g.groupTarget(ctx, c) })
	return hidden
}

// parallel runs fn for each item, 8 at a time.
func parallel(items []string, fn func(string)) {
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, it := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			fn(it)
		}()
	}
	wg.Wait()
}

// toolingParamOwned reports whether a parameter of the tooling's partners
// (a stub rule, a stylesheet under test) belongs to the scope: under a
// scope its ID starts with "<owner>." where the owner is a flow the scope
// grants "test" on (stub rules) or a partner it may read (stylesheets,
// testrun.OnlineXSLTID). Teams share the tooling's partners; without this
// one team read and overwrote another's stub answers (#48).
func (g *Guard) toolingParamOwned(ctx context.Context, id string) bool {
	for i := 1; i < len(id); i++ {
		if id[i] != '.' {
			continue
		}
		owner := id[:i]
		if !ValidID(owner) {
			continue
		}
		if g.Scope.Allows(Resource{Kind: KindPartner, ID: owner}, ActionRead) || g.allowsFlowQuietly(ctx, owner, ActionTest) {
			return true
		}
	}
	return false
}

// allowsFlowQuietly decides a flow without a refusal event: for lookups
// that are not what the caller asked for.
func (g *Guard) allowsFlowQuietly(ctx context.Context, id, action string) bool {
	if !ValidID(id) || toolingFlow(id) {
		return false
	}
	return g.Scope.Allows(Resource{Kind: KindArtifact, ID: id, Package: g.packageOf(ctx, id)}, action)
}

// markTooling remembers a tooling message as belonging to the flow it tested.
func (g *Guard) markTooling(guid, target string) {
	if guid == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.messages == nil {
		g.messages = map[string]string{}
	}
	if g.tooling == nil {
		g.tooling = map[string]bool{}
	}
	g.messages[guid], g.tooling[guid] = target, true
}

func (g *Guard) recordMessages(_ *httpclnt.GuardRequest, body []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.messages == nil {
		g.messages = map[string]string{}
	}
	for _, e := range results(body) {
		if guid := str(e, "MessageGuid"); guid != "" && !g.tooling[guid] {
			// a tooling message passed the filter as the flow it tested
			// (markTooling); keep that
			g.messages[guid] = str(e, "IntegrationArtifact", "Id")
		}
	}
}

// recordChildren remembers the IDs in an answer about a message (or one of
// its children) as belonging to that message's flow.
func (g *Guard) recordChildren(r *httpclnt.GuardRequest, body []byte) {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return
	}
	p, _, _ := strings.Cut(r.Path, "?")
	p = strings.TrimPrefix(p, apiPrefix)
	g.mu.Lock()
	defer g.mu.Unlock()
	flow, of := "", ""
	if mm := reMessage.FindStringSubmatch(p); mm != nil {
		of = key(mm[1])
		flow = g.messages[of]
	} else if mm := reChild.FindStringSubmatch(p); mm != nil {
		of = childKey(mm[2])
		flow = g.children[of]
	}
	tooling := g.tooling[of]
	ids := map[string]bool{}
	collectIDs(v, ids)
	if g.children == nil {
		g.children = map[string]string{}
	}
	if g.tooling == nil {
		g.tooling = map[string]bool{}
	}
	for id := range ids {
		if _, ok := g.children[id]; !ok {
			g.children[id] = flow
			if tooling {
				g.tooling[id] = true
			}
		}
	}
}

var reComponent = regexp.MustCompile(`(?s)<artifactInformations>.*?</artifactInformations>`)
var reSymbolic = regexp.MustCompile(`<symbolicName>([^<]*)</symbolicName>`)

// filterComponents keeps the runtime list entries of allowed flows.
func (g *Guard) filterComponents(ctx context.Context, body []byte) []byte {
	return reComponent.ReplaceAllFunc(body, func(block []byte) []byte {
		m := reSymbolic.FindSubmatch(block)
		if m != nil && g.allowsArtifact(ctx, string(m[1]), ActionRead) {
			return block
		}
		return nil
	})
}

// --- messages and their children -----------------------------------------

// The check of a message GUID or one of its children (run, step, trace,
// attachment, store entry): allowed when it came with an allowed answer;
// otherwise the message is looked up and decided by its flow.
func (g *Guard) checkMessage(ctx context.Context, guid string) bool {
	g.mu.Lock()
	_, ok := g.messages[guid]
	g.mu.Unlock()
	if ok {
		return true
	}
	if g.Fetch == nil {
		return false
	}
	b, err := g.Fetch(internal(ctx), "/api/v1/MessageProcessingLogs("+httpKey(guid)+")?$select=MessageGuid,CorrelationId,IntegrationArtifact")
	if err != nil {
		return false
	}
	var v struct {
		D map[string]any `json:"d"`
	}
	if json.Unmarshal(b, &v) != nil || !g.allowsLog(ctx, v.D) {
		return false
	}
	g.mu.Lock()
	if g.messages == nil {
		g.messages = map[string]string{}
	}
	if !g.tooling[guid] { // a tooling message is kept as the flow it tested
		g.messages[guid] = str(v.D, "IntegrationArtifact", "Id")
	}
	g.mu.Unlock()
	return true
}

func init() {
	checkKind["message"] = func(g *Guard, ctx context.Context, n need) bool {
		if !g.checkMessage(ctx, n.res.ID) {
			return false
		}
		g.mu.Lock()
		tooling := g.tooling[n.res.ID]
		g.mu.Unlock()
		return tooling || g.Scope.Grants(n.action) // a tooling message was decided with "test"
	}
	checkKind["child"] = func(g *Guard, ctx context.Context, n need) bool {
		g.mu.Lock()
		flow, ok := g.children[n.res.ID]
		tooling := g.tooling[n.res.ID]
		g.mu.Unlock()
		if !ok || flow == "" {
			return false
		}
		// the test tooling's recordings (stub requests) come with "test" on
		// the flow that was tested
		if tooling {
			return g.Scope.Grants(ActionTest) && g.allowsArtifact(ctx, flow, ActionTest)
		}
		// decided on the message's flow: with grants, reading a flow's
		// messages does not mean downloading their payloads
		return g.Scope.Grants(n.action) && g.allowsArtifact(ctx, flow, n.action)
	}
}

// checkKind decides the kinds the scope itself does not know.
var checkKind = map[string]func(g *Guard, ctx context.Context, n need) bool{}

type batchOp struct {
	method, path string
	header       map[string]string
	body         []byte
}

// batchOperations parses an OData $batch body (multipart/mixed, changesets
// nested one level) into its operations. Anything it cannot parse exactly
// refuses the whole batch: the tenant's parser must never see an operation
// the guard did not.
func batchOperations(header map[string]string, body []byte) ([]batchOp, error) {
	ct := ""
	for k, v := range header {
		if strings.EqualFold(k, "Content-Type") {
			ct = v
		}
	}
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil || mt != "multipart/mixed" || params["boundary"] == "" {
		return nil, errors.New("not a multipart/mixed body")
	}
	var ops []batchOp
	if err := readBatchParts(multipart.NewReader(bytes.NewReader(body), params["boundary"]), 0, &ops); err != nil {
		return nil, err
	}
	if len(ops) == 0 {
		return nil, errors.New("no operations")
	}
	return ops, nil
}

func readBatchParts(mr *multipart.Reader, depth int, ops *[]batchOp) error {
	for {
		// raw: NextPart decodes quoted-printable silently, and the guard
		// would decide another request than the tenant reads (cpicli#82)
		part, err := mr.NextRawPart()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if cte := part.Header.Values("Content-Transfer-Encoding"); len(cte) > 1 || len(cte) == 1 && !strings.EqualFold(strings.TrimSpace(cte[0]), "binary") {
			return fmt.Errorf("part with Content-Transfer-Encoding %q not accepted (binary only)", cte)
		}
		mt, params, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if err != nil {
			return err
		}
		switch {
		case mt == "multipart/mixed" && depth == 0 && params["boundary"] != "":
			if err := readBatchParts(multipart.NewReader(part, params["boundary"]), 1, ops); err != nil {
				return err
			}
		case mt == "application/http":
			req, err := http.ReadRequest(bufio.NewReader(part))
			if err != nil {
				return fmt.Errorf("operation: %w", err)
			}
			if req.Proto != "HTTP/1.1" || !slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "MERGE", "DELETE"}, req.Method) {
				return fmt.Errorf("operation %q %q not accepted", req.Method, req.Proto)
			}
			b, err := io.ReadAll(io.LimitReader(req.Body, 1<<20))
			if err != nil {
				return err
			}
			path := req.RequestURI
			if !strings.HasPrefix(path, "/") {
				path = apiPrefix + path
			}
			h := map[string]string{}
			for k, v := range req.Header {
				if len(v) != 1 {
					return fmt.Errorf("operation header %q repeated", k)
				}
				h[k] = v[0]
			}
			*ops = append(*ops, batchOp{method: req.Method, path: path, header: h, body: b})
		default:
			return fmt.Errorf("part of type %q not accepted", mt)
		}
	}
}
