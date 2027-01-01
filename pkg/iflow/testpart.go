package iflow

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// MaxTestSteps is how many steps SAP's simulation runs at once.
const MaxTestSteps = 10

// TestStep is a step a test of a part of a flow can begin or end at.
type TestStep struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Process     string `json:"process"`
	ProcessName string `json:"processName,omitempty"`
	// Blocked says why a test must not run the step ("": it may).
	Blocked string `json:"blocked,omitempty"`
	// Until are the steps a test that begins here can end at, in the order
	// of the flow. Everything a message can reach on the way is harmless.
	Until []string `json:"until"`
}

// TestCall is a call of a receiver in a test. SAP's simulation does not make
// it: the message goes on unchanged, or with an answer given for the line.
type TestCall struct {
	// Line is the message flow from the step to the receiver.
	Line     string `json:"line"`
	Step     string `json:"step"`
	Name     string `json:"name"`
	Adapter  string `json:"adapter"`
	Receiver string `json:"receiver,omitempty"`
}

// TestPart is a part of a process, as SAP's simulation takes it: from one
// sequence flow to another.
type TestPart struct {
	Process   string         `json:"process"`
	StartFlow string         `json:"startFlow"`
	EndFlow   string         `json:"endFlow"`
	Steps     []TestPartStep `json:"steps"`
	// Calls are the receivers on the way, also in the processes it calls.
	Calls []TestCall `json:"calls"`
}

// TestPartStep is a step of the part with the lines into and out of it.
type TestPartStep struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Incoming []string `json:"incoming"`
	Outgoing []string `json:"outgoing"`
}

// harmless are the step types that only work on the message. A list of what is
// allowed, not of what is forbidden: an unknown type may call a system.
var harmless = map[string]bool{
	"Enricher": true, "Filter": true, "Mapping": true, "Script": true, "ProcessCallElement": true,
	"XmlToJsonConverter": true, "JsonToXmlConverter": true, "XmlToCsvConverter": true, "CsvToXmlConverter": true,
	"XmlModifier": true, "XmlValidator": true, "Splitter": true, "Gather": true, "Join": true,
	"Encoder": true, "Decoder": true, "MessageDigest": true,
	"ExclusiveGateway": true, "Multicast": true, "SequentialMulticast": true, "ParallelGateway": true,
}

// notCalled are the receiver adapters of a Request Reply that SAP's simulation
// was seen not to call, on a real tenant. Others, and Send, were not tested.
var notCalled = map[string]bool{"HTTP": true, "ProcessDirect": true}

// reachesOut finds what lets a script leave the message: connections, data
// stores, number ranges, other routes, code made at run time.
var reachesOut = regexp.MustCompile(`URLConnection|\bURL\s*\(|\.toURL\b|\bopenConnection\b|\bopenStream\b|HttpClient|HttpRequest|HTTPBuilder|RESTClient|\bSocket\b|SocketFactory|\bJSch\b|FTPClient|` +
	`ProducerTemplate|\bcreateProducer|InitialContext|DriverManager|DataSource\b|groovy\.sql|DataStoreService|NumberRange|\bjava\.mail|\bjavax\.mail|jakarta\.mail|` +
	`GroovyShell|\bevaluate\s*\(|\bEval\s*\.|Class\.forName|ClassLoader|\.loadClass\b|FrameworkUtil|BundleContext|ProcessBuilder|getRuntime\b|System\s*\.\s*exit|\.exec\s*\(|\.execute\s*\(|` +
	`\.\s*["'](?:exec|execute|toURL|openConnection|openStream|evaluate)["']|\bas\s+(?:java\.net\.)?UR[LI]\b|` +
	`\bnew\s+(?:java\.io\.)?File\s*\(|\bas\s+File\b|\bFiles\s*\.|FileWriter|FileOutputStream|FileInputStream|FileReader|RandomAccessFile|` +
	`PartnerDirectoryService|SecureStoreService|KeystoreService`)

// An XML parser reads an address when it is given a text: only what is plainly
// the message or a reader is harmless.
var (
	xmlParser  = regexp.MustCompile(`XmlSlurper|XmlParser|DocumentBuilder|SAXParser|SAXBuilder|SAXReader`)
	parseCall  = regexp.MustCompile(`\.parse\s*\([^\n]*`)
	fromReader = regexp.MustCompile(`(?i)reader|stream|body|bytes`)
	// what lets an XSLT read more than its input
	// but not an entry of the Partner Directory it names, or a node it has already
	xsltReads = regexp.MustCompile(`\b(?:document|doc|collection|unparsed-text(?:-lines)?)\s*\(|<xsl:(?:result-document|source-document|stream)\b`)
)

var (
	ownEntry = regexp.MustCompile(`^\s*(?:concat\s*\(\s*)?(?:['"]|&quot;|&apos;)(?:pd:|(?:['"]|&quot;|&apos;)\s*\))`)
	// an address that is included, and Java classes that do more than calculate
	xsltFetches = regexp.MustCompile(`(?i)<xsl:(?:include|import)\b[^>]*href\s*=\s*["']\s*(?:https?|ftp|file|jar):`)
	xsltJava    = regexp.MustCompile(`["']java:([A-Za-z0-9_.$]+)`)
	plainJava   = regexp.MustCompile(`^java\.(?:lang\.(?:Math|String|Integer|Long|Double|Boolean|Character)|math\.\w+|text\.\w+|time\.\w+|util\.(?:UUID|Date|Calendar|Locale|TimeZone|Base64))$`)
)

// outside is what in a script or an XSLT leaves the message, "" for nothing.
func outside(name, text string) string {
	if ext := strings.ToLower(path.Ext(name)); ext == ".xsl" || ext == ".xslt" {
		for _, at := range xsltReads.FindAllStringIndex(text, -1) {
			if !ownEntry.MatchString(text[at[1]:]) {
				return strings.Trim(text[at[0]:at[1]], "< (")
			}
		}
		if s := xsltFetches.FindString(text); s != "" {
			return s
		}
		for _, class := range xsltJava.FindAllStringSubmatch(text, -1) {
			if !plainJava.MatchString(class[1]) {
				return class[1]
			}
		}
		return ""
	}
	if s := reachesOut.FindString(text); s != "" {
		return strings.Trim(s, "( .")
	}
	if xmlParser.MatchString(text) {
		for _, call := range parseCall.FindAllString(text, -1) {
			if !fromReader.MatchString(call) {
				return "parse of an address"
			}
		}
	}
	return ""
}

var takesNumber = regexp.MustCompile(`(?i)<cell id=['"]Type['"]>\s*(nrc|number\s*range)`)

type tester struct {
	m        *Model
	scripts  map[string]string
	adapters map[string][]*Element // element ID -> adapters at it
	why      map[string]string     // element or process ID -> reason, "" harmless
}

func newTester(data []byte, scripts map[string]string) (*tester, error) {
	m, err := Parse(data)
	if err != nil {
		return nil, err
	}
	t := &tester{m: m, scripts: scripts, adapters: map[string][]*Element{}, why: map[string]string{}}
	for _, a := range m.Adapters {
		t.adapters[a.Source] = append(t.adapters[a.Source], a)
		t.adapters[a.Target] = append(t.adapters[a.Target], a)
	}
	return t, nil
}

func label(e *Element) string { return cmp.Or(strings.Join(strings.Fields(e.Name), " "), e.ID) }

// blocked is why a test must not run an element.
func (t *tester) blocked(e *Element) string {
	if why, ok := t.why[e.ID]; ok {
		return why
	}
	t.why[e.ID] = "" // a process that calls itself
	why := t.judge(e)
	t.why[e.ID] = why
	return why
}

// call is the receiver a Request Reply calls, when the simulation does not
// call it, else nil.
func (t *tester) call(e *Element) *TestCall {
	at := t.adapters[e.ID]
	if len(at) != 1 || at[0].Source != e.ID || e.Props["activityType"] != "ExternalCall" || !notCalled[at[0].Props["ComponentType"]] {
		return nil
	}
	c := &TestCall{Line: at[0].ID, Step: e.ID, Name: label(e), Adapter: at[0].Props["ComponentType"]}
	for _, p := range t.m.Participants {
		if p.ID == at[0].Target {
			c.Receiver = strings.Join(strings.Fields(p.Name), " ")
		}
	}
	return c
}

// calls are the receivers of steps and of the processes they call.
func (t *tester) calls(steps []*Element, seen map[string]bool) []TestCall {
	out := []TestCall{}
	for _, e := range steps {
		if c := t.call(e); c != nil {
			out = append(out, *c)
		}
		if id := e.Props["processId"]; e.Props["activityType"] == "ProcessCallElement" && !seen[id] {
			seen[id] = true
			out = append(out, t.calls(t.steps(id), seen)...)
		}
	}
	return out
}

func (t *tester) judge(e *Element) string {
	if at := t.adapters[e.ID]; len(at) > 0 && e.Tag != "startEvent" {
		if t.call(e) != nil {
			return ""
		}
		return fmt.Sprintf("connects to a system (%s)", cmp.Or(at[0].Props["ComponentType"], at[0].Name, "adapter"))
	}
	switch e.Tag {
	case "startEvent", "endEvent":
		return ""
	case "process":
		return t.inside(e.ID)
	case "subProcess":
		if e.TriggeredByEvent {
			return t.inside(e.ID)
		}
		return "a subprocess is not supported yet"
	}
	kind := cmp.Or(e.Props["activityType"], e.Tag)
	if e.Props["activityType"] == "" {
		switch e.Tag {
		case "exclusiveGateway", "parallelGateway":
			return ""
		}
	}
	if !harmless[kind] {
		return fmt.Sprintf("%s may reach something outside the message", kind)
	}
	switch kind {
	case "ProcessCallElement":
		id := e.Props["processId"]
		p := t.m.Elements[id]
		if p == nil {
			return "calls a process that was not found"
		}
		if why := t.blocked(p); why != "" {
			return fmt.Sprintf("calls %q: %s", label(p), why)
		}
		return ""
	case "Enricher":
		for _, v := range e.Props {
			if takesNumber.MatchString(v) {
				return "takes a number from a number range"
			}
		}
	case "Script":
		return t.script(e)
	case "Mapping":
		// a mapping can use any script of the flow as a function, and be any of its XSLTs
		for name, text := range t.scripts {
			if !strings.Contains(name, "/") && outside(name, text) != "" && !t.stepUses(name) {
				return fmt.Sprintf("may use %s, which reaches outside the message", name)
			}
		}
	}
	return ""
}

func (t *tester) stepUses(script string) bool {
	return slices.ContainsFunc(t.m.Order, func(id string) bool {
		p := t.m.Elements[id].Props
		return p["activityType"] == "Script" && p["script"] == script
	})
}

func (t *tester) script(e *Element) string {
	name, from := e.Props["script"], ""
	if b := e.Props["scriptBundleId"]; b != "" {
		name, from = b+"/"+name, " of a script collection"
	}
	text, ok := t.scripts[name]
	if !ok {
		return fmt.Sprintf("its script%s was not read (%s)", from, name)
	}
	if what := outside(name, text); what != "" {
		return fmt.Sprintf("%s reaches outside the message (%s)", name, what)
	}
	return ""
}

// inside is the first reason in a process or subprocess.
func (t *tester) inside(container string) string {
	for _, id := range t.m.Order {
		if e := t.m.Elements[id]; e.Container == container {
			if why := t.blocked(e); why != "" {
				return fmt.Sprintf("%q %s", label(e), why)
			}
		}
	}
	return ""
}

// handlers is why the exception subprocesses of a process forbid a test: an
// error in the test may start them.
func (t *tester) handlers(process string) string {
	for _, id := range t.m.Order {
		if e := t.m.Elements[id]; e.Container == process && e.Tag == "subProcess" && e.TriggeredByEvent {
			if why := t.blocked(e); why != "" {
				return fmt.Sprintf("an error would start the exception subprocess: %s", why)
			}
		}
	}
	return ""
}

// between are the elements a message can reach from first until it leaves
// last, in the order of the flow. ok: last is one of them, all are harmless.
func (t *tester) between(first, last *Element) (steps []*Element, ok bool) {
	seen := map[string]bool{first.ID: true}
	for queue := []*Element{first}; len(queue) > 0; queue = queue[1:] {
		e := queue[0]
		if t.blocked(e) != "" {
			return nil, false
		}
		steps = append(steps, e)
		if e == last {
			continue
		}
		for _, id := range e.Outgoing {
			f := t.m.Flow(id)
			if f == nil {
				return nil, false
			}
			if n := t.m.Elements[f.Target]; n != nil && !seen[n.ID] {
				seen[n.ID] = true
				queue = append(queue, n)
			}
		}
	}
	return steps, seen[last.ID]
}

// steps are what can be the end of a test, in the order of the flow.
func (t *tester) steps(process string) []*Element {
	var out, queue []*Element
	seen := map[string]bool{}
	add := func(e *Element) {
		if e != nil && !seen[e.ID] {
			seen[e.ID] = true
			queue = append(queue, e)
		}
	}
	for _, id := range t.m.Order {
		if e := t.m.Elements[id]; e.Container == process && e.Tag == "startEvent" {
			add(e)
		}
	}
	for ; len(queue) > 0; queue = queue[1:] {
		e := queue[0]
		if e.Tag != "startEvent" && e.Tag != "endEvent" {
			out = append(out, e)
		}
		for _, id := range e.Outgoing {
			if f := t.m.Flow(id); f != nil {
				add(t.m.Elements[f.Target])
			}
		}
	}
	return out
}

// TestSteps lists the steps of every process of an .iflw model and which
// parts of it a test may run without reaching a system or a store of the
// tenant. scripts are the sources of scripts and XSLTs by file name, those of a script collection
// as <collection ID>/<file name>. It judges what the model and the scripts
// say; a script can hide what it does.
func TestSteps(data []byte, scripts map[string]string) ([]TestStep, error) {
	t, err := newTester(data, scripts)
	if err != nil {
		return nil, err
	}
	out := []TestStep{}
	for _, id := range t.m.Order {
		p := t.m.Elements[id]
		if p.Tag != "process" {
			continue
		}
		steps, stop := t.steps(id), t.handlers(id)
		for _, e := range steps {
			s := TestStep{ID: e.ID, Name: label(e), Kind: e.Kind(), Process: id, ProcessName: p.Name, Blocked: cmp.Or(t.blocked(e), stop), Until: []string{}}
			if s.Blocked == "" && len(e.Incoming) == 1 {
				for _, last := range steps {
					if len(last.Outgoing) == 1 {
						if part, ok := t.between(e, last); ok && len(part) <= MaxTestSteps {
							s.Until = append(s.Until, last.ID)
						}
					}
				}
			}
			out = append(out, s)
		}
	}
	return out, nil
}

// NewTestPart returns the part from the step first to the step last, and an
// error when a test must not run it (see TestSteps).
func NewTestPart(data []byte, scripts map[string]string, first, last string) (*TestPart, error) {
	t, err := newTester(data, scripts)
	if err != nil {
		return nil, err
	}
	a, b := t.m.Elements[first], t.m.Elements[last]
	if a == nil || b == nil || a.Container != b.Container || t.m.Elements[a.Container] == nil || t.m.Elements[a.Container].Tag != "process" {
		return nil, fmt.Errorf("%s and %s are not steps of one process", first, last)
	}
	if len(a.Incoming) != 1 || len(b.Outgoing) != 1 {
		return nil, fmt.Errorf("a test needs one line into %q and one line out of %q", label(a), label(b))
	}
	if why := t.handlers(a.Container); why != "" {
		return nil, fmt.Errorf("not tested: %s", why)
	}
	steps, ok := t.between(a, b)
	if !ok {
		return nil, fmt.Errorf("%q to %q cannot be tested: not connected, or a step on the way reaches outside the message", label(a), label(b))
	}
	if len(steps) > MaxTestSteps {
		return nil, fmt.Errorf("%q to %q are %d steps, SAP's simulation takes at most %d", label(a), label(b), len(steps), MaxTestSteps)
	}
	p := &TestPart{Process: a.Container, StartFlow: a.Incoming[0], EndFlow: b.Outgoing[0], Calls: t.calls(steps, map[string]bool{a.Container: true})}
	for _, e := range steps {
		p.Steps = append(p.Steps, TestPartStep{ID: e.ID, Name: label(e), Kind: e.Kind(), Incoming: append([]string{}, e.Incoming...), Outgoing: append([]string{}, e.Outgoing...)})
	}
	return p, nil
}
