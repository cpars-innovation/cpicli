package iflow

import (
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/beevik/etree"
)

// FlowSpec describes a new flow by its steps. Build turns it into a model from
// building blocks whose settings are known, or borrowed from a flow that works.
type FlowSpec struct {
	// AllowedHeaders are the headers of a caller the flow keeps (patterns, * for all).
	AllowedHeaders []string `json:"allowedHeaders,omitempty"`
	// Start is what starts the flow: see StartTypes, or borrowed.
	Start AdapterSpec `json:"start"`
	Steps []StepSpec  `json:"steps"`
	// OnError are the steps of the exception subprocess; none without it.
	OnError []StepSpec `json:"onError,omitempty"`
	// FailAfterError ends the exception subprocess with an error, so that the
	// message counts as failed and the caller gets an error.
	FailAfterError bool `json:"failAfterError,omitempty"`
}

// AdapterSpec is an adapter: of a known type, or Like one of an existing flow.
type AdapterSpec struct {
	Type string    `json:"type,omitempty"`
	Like *Borrowed `json:"like,omitempty"`
	// System is the name of the sender or receiver in the drawing.
	System   string            `json:"system,omitempty"`
	Settings map[string]string `json:"settings,omitempty"`
}

// Borrowed names a step or adapter of an existing flow by its ID, or by its
// name when only one has it.
type Borrowed struct {
	Flow string `json:"flow"`
	Step string `json:"step"`
}

// StepSpec is a step. Which fields count depends on its type, see StepTypes.
type StepSpec struct {
	Name     string            `json:"name"`
	Type     string            `json:"type,omitempty"`
	Like     *Borrowed         `json:"like,omitempty"`
	Settings map[string]string `json:"settings,omitempty"`
	// File is the script or stylesheet of the step, by its name.
	File string `json:"file,omitempty"`
	// Header names the header that says at runtime which stylesheet an xslt step
	// takes, such as pd:<partner>:<entry>:Binary; it stands in place of File.
	Header string `json:"header,omitempty"`
	// Headers, Properties and Body are what a content modifier sets.
	Headers    []VariableSpec `json:"headers,omitempty"`
	Properties []VariableSpec `json:"properties,omitempty"`
	Body       *string        `json:"body,omitempty"`
	// Receiver is the system a request-reply or send step calls.
	Receiver *AdapterSpec `json:"receiver,omitempty"`
	// Routes are the ways out of a router; they meet at the next step.
	Routes []RouteSpec `json:"routes,omitempty"`
}

// VariableSpec is a header or property a content modifier sets.
type VariableSpec struct {
	Name string `json:"name"`
	// Type is constant, expression, header, property or xpath.
	Type  string `json:"type"`
	Value string `json:"value"`
	// DataType is the Java class of an XPath result, default java.lang.String.
	DataType string `json:"dataType,omitempty"`
}

// RouteSpec is one way out of a router. The one without a condition is the
// default route; every router has exactly one.
type RouteSpec struct {
	Name      string `json:"name"`
	Condition string `json:"condition,omitempty"`
	// XPath says that the condition is an XPath, else it is a Camel expression.
	XPath bool       `json:"xpath,omitempty"`
	Steps []StepSpec `json:"steps,omitempty"`
}

// Source gives the model of a flow to borrow from.
type Source func(flow string) ([]byte, error)

// Built is a new model.
type Built struct {
	Model []byte
	// Files are the scripts and stylesheets the steps use, by name.
	Files []string
	// Borrowed are the files borrowed steps use: flow -> paths below
	// src/main/resources.
	Borrowed map[string][]string
	// Parameters are the {{parameters}} in it, with the setting that uses them.
	Parameters []ParameterUse
}

// ParameterUse is a setting that is a {{parameter}}. Flow is the flow it was
// borrowed from, "" when the description names it.
type ParameterUse struct {
	Name, Owner, Variant, Key, Flow string
}

type setting struct{ k, v string }

// StartTypes and ReceiverTypes are the adapters Build knows, with the settings
// that can be given; the first one is required.
var (
	StartTypes = map[string][]string{
		"https":         {"urlPath", "userRole", "xsrfProtection", "maximumBodySize", "maximumAttachmentSize"},
		"processdirect": {"address"},
		"timer":         {"daily", "once"},
	}
	ReceiverTypes = map[string][]string{
		"http":          {"httpAddressWithoutQuery", "httpMethod", "httpAddressQuery", "authenticationMethod", "credentialName", "proxyType", "locationID", "httpRequestTimeout"},
		"processdirect": {"address"},
	}
	// StepTypes are the steps Build knows, with the settings that can be given.
	StepTypes = map[string][]string{
		"content-modifier": nil,
		"script":           {"scriptFunction"},
		"xslt":             {"mappingoutputformat"},
		"xml-to-json":      {"useNamespaces", "jsonNamespaceMapping", "jsonNamespaceSeparator", "jsonOutputEncoding", "xmlJsonSuppressRootElement", "xmlJsonUseStreaming"},
		"request-reply":    nil,
		"send":             nil,
		"router":           nil,
	}
)

const (
	maxBuiltSteps = 60
	maxDepth      = 5
)

var (
	reWhole      = regexp.MustCompile(`\{\{([^{}]+)\}\}`)
	reFileName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]*$`)
	reHeaderName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	reDaily      = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)
)

func known[T any](m map[string]T) string {
	return strings.Join(slices.Sorted(maps.Keys(m)), ", ")
}

type builder struct {
	source  Source
	models  map[string]*Model
	out     Built
	collab  strings.Builder // participants and message flows
	process strings.Builder
	n       map[string]int
	names   map[string]bool
}

// Build makes the model of a flow. It refuses what it does not know instead of
// guessing a setting of SAP.
func Build(spec FlowSpec, source Source) (*Built, error) {
	b := &builder{source: source, models: map[string]*Model{}, n: map[string]int{}, names: map[string]bool{}}
	b.out.Borrowed = map[string][]string{}
	if len(spec.Steps) == 0 {
		return nil, errors.New("a flow needs at least one step")
	}
	for _, h := range spec.AllowedHeaders {
		if strings.TrimSpace(h) == "" || strings.ContainsAny(h, "|\n") {
			return nil, fmt.Errorf("allowed header %q: one name or pattern per entry", h)
		}
	}
	var body, sub strings.Builder
	start := b.id("StartEvent")
	if err := b.start(&body, spec.Start, start); err != nil {
		return nil, err
	}
	open, err := b.steps(&body, spec.Steps, []way{{from: start}}, 0)
	if err != nil {
		return nil, err
	}
	b.end(&body, open, "End", false)
	if len(spec.OnError) > 0 {
		es := b.id("StartEvent")
		b.element(&sub, "startEvent", es, "Error Start", nil, "<bpmn2:errorEventDefinition>"+properties([]setting{{"cmdVariantUri", "ctype::FlowstepVariant/cname::ErrorStartEvent"}, {"activityType", "StartErrorEvent"}})+"</bpmn2:errorEventDefinition>")
		open, err := b.steps(&sub, spec.OnError, []way{{from: es}}, 0)
		if err != nil {
			return nil, fmt.Errorf("onError: %w", err)
		}
		b.end(&sub, open, "Error End", spec.FailAfterError)
		fmt.Fprintf(&body, `<bpmn2:subProcess id="%s" name="Exception Subprocess" triggeredByEvent="true">%s%s</bpmn2:subProcess>`, b.id("SubProcess"),
			properties([]setting{{"componentVersion", "1.1"}, {"activityType", "ErrorEventSubProcessTemplate"}, {"cmdVariantUri", "ctype::FlowstepVariant/cname::ErrorEventSubProcessTemplate/version::1.1.0"}}), sub.String())
	} else if spec.FailAfterError {
		return nil, errors.New("failAfterError needs steps in onError")
	}
	text := `<?xml version="1.0" encoding="UTF-8"?>
<bpmn2:definitions xmlns:bpmn2="http://www.omg.org/spec/BPMN/20100524/MODEL" xmlns:bpmndi="http://www.omg.org/spec/BPMN/20100524/DI" xmlns:dc="http://www.omg.org/spec/DD/20100524/DC" xmlns:di="http://www.omg.org/spec/DD/20100524/DI" xmlns:ifl="http:///com.sap.ifl.model/Ifl.xsd" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" id="Definitions_1"><bpmn2:collaboration id="Collaboration_1" name="Default Collaboration">` +
		properties([]setting{{"namespaceMapping", ""}, {"allowedHeaderList", strings.Join(spec.AllowedHeaders, "|")}, {"httpSessionHandling", "None"}, {"ServerTrace", "false"}, {"returnExceptionToSender", "false"}, {"log", "All events"}, {"componentVersion", "1.2"}, {"cmdVariantUri", "ctype::IFlowVariant/cname::IFlowConfiguration/version::1.2.4"}}) +
		`<bpmn2:participant id="Participant_Process_1" ifl:type="IntegrationProcess" name="Integration Process" processRef="Process_1"><bpmn2:extensionElements/></bpmn2:participant>` +
		b.collab.String() + `</bpmn2:collaboration><bpmn2:process id="Process_1" name="Integration Process">` +
		properties([]setting{{"transactionTimeout", "30"}, {"componentVersion", "1.2"}, {"cmdVariantUri", "ctype::FlowElementVariant/cname::IntegrationProcess/version::1.2.1"}, {"transactionalHandling", "Not Required"}}) +
		body.String() + `</bpmn2:process><bpmndi:BPMNDiagram id="BPMNDiagram_1" name="Default Collaboration Diagram"><bpmndi:BPMNPlane bpmnElement="Collaboration_1" id="BPMNPlane_1"/></bpmndi:BPMNDiagram></bpmn2:definitions>`
	doc := NewDocument()
	if err := doc.ReadFromString(text); err != nil {
		return nil, fmt.Errorf("a name or value cannot be written into the model: %w", err)
	}
	AddFlowReferences(doc)
	indent(doc)
	raw, err := doc.WriteToBytes()
	if err != nil {
		return nil, err
	}
	b.out.Model, _, err = Layout(raw, LayoutOptions{})
	if err != nil {
		return nil, err
	}
	return &b.out, nil
}

// indent puts each element of the collaboration and the processes on a line.
func indent(doc *etree.Document) {
	var lines func(el *etree.Element)
	lines = func(el *etree.Element) {
		for i := len(el.Child) - 1; i >= 0; i-- {
			el.InsertChildAt(i, etree.NewText("\n"))
		}
		el.CreateText("\n")
		for _, c := range el.ChildElements() {
			if slices.Contains([]string{"collaboration", "process", "subProcess"}, c.Tag) {
				lines(c)
			}
		}
	}
	lines(doc.Root())
}

func (b *builder) id(kind string) string {
	b.n[kind]++
	return fmt.Sprintf("%s_%d", kind, b.n[kind])
}

func escaped(s string) string {
	var w strings.Builder
	_ = xml.EscapeText(&w, []byte(s))
	return w.String()
}

func properties(list []setting) string {
	var w strings.Builder
	w.WriteString("<bpmn2:extensionElements>")
	for _, p := range list {
		fmt.Fprintf(&w, "<ifl:property><key>%s</key><value>%s</value></ifl:property>", escaped(p.k), escaped(p.v))
	}
	w.WriteString("</bpmn2:extensionElements>")
	return w.String()
}

func (b *builder) element(w *strings.Builder, tag, id, name string, props []setting, more string) {
	fmt.Fprintf(w, `<bpmn2:%s id="%s" name="%s">`, tag, id, escaped(name))
	if props != nil {
		w.WriteString(properties(props))
	}
	w.WriteString(more)
	fmt.Fprintf(w, "</bpmn2:%s>", tag)
}

// way is an open end: a step, or a route of a router that has no step yet.
type way struct {
	from  string
	route *RouteSpec
	id    string // of the route's line
}

func (b *builder) connect(w *strings.Builder, open []way, to string) {
	for _, o := range open {
		if o.route == nil {
			fmt.Fprintf(w, `<bpmn2:sequenceFlow id="%s" sourceRef="%s" targetRef="%s"/>`, b.id("SequenceFlow"), o.from, to)
			continue
		}
		kind, condition := "NonXML", ""
		if o.route.XPath {
			kind = "XML"
		}
		if o.route.Condition != "" {
			condition = fmt.Sprintf(`<bpmn2:conditionExpression id="%s" xsi:type="bpmn2:tFormalExpression">%s</bpmn2:conditionExpression>`, b.id("FormalExpression"), escaped(o.route.Condition))
		}
		fmt.Fprintf(w, `<bpmn2:sequenceFlow id="%s" name="%s" sourceRef="%s" targetRef="%s">%s%s</bpmn2:sequenceFlow>`, o.id, escaped(o.route.Name), o.from, to,
			properties([]setting{{"expressionType", kind}, {"componentVersion", "1.0"}, {"cmdVariantUri", "ctype::FlowstepVariant/cname::GatewayRoute/version::1.0.0"}}), condition)
	}
}

func (b *builder) end(w *strings.Builder, open []way, name string, fail bool) {
	id := b.id("EndEvent")
	if fail {
		b.element(w, "endEvent", id, name, nil, "<bpmn2:errorEventDefinition>"+properties([]setting{{"cmdVariantUri", "ctype::FlowstepVariant/cname::ErrorEndEvent"}, {"activityType", "EndErrorEvent"}})+"</bpmn2:errorEventDefinition>")
	} else {
		b.element(w, "endEvent", id, name, []setting{{"componentVersion", "1.1"}, {"cmdVariantUri", "ctype::FlowstepVariant/cname::MessageEndEvent/version::1.1.0"}}, "<bpmn2:messageEventDefinition/>")
	}
	b.connect(w, open, id)
}

// given applies the settings of the description to those of a block.
func given(what string, props []setting, settings map[string]string, allowed []string) ([]setting, error) {
	for _, k := range slices.Sorted(maps.Keys(settings)) {
		if !slices.Contains(allowed, k) {
			if len(allowed) == 0 {
				return nil, fmt.Errorf("%s takes no settings", what)
			}
			return nil, fmt.Errorf("%s has no setting %q (settings: %s)", what, k, strings.Join(allowed, ", "))
		}
		i := slices.IndexFunc(props, func(p setting) bool { return p.k == k })
		if i < 0 {
			props = append(props, setting{k, settings[k]})
		} else {
			props[i].v = settings[k]
		}
	}
	return props, nil
}

// fixed are properties that say what a step or adapter is: borrowed as they are.
var fixed = map[string]bool{"cmdVariantUri": true, "componentVersion": true, "activityType": true, "subActivityType": true, "ComponentType": true, "ComponentNS": true,
	"ComponentSWCVId": true, "ComponentSWCVName": true, "MessageProtocol": true, "MessageProtocolVersion": true, "TransportProtocol": true, "TransportProtocolVersion": true,
	"Vendor": true, "direction": true, "Name": true, "system": true}

func (b *builder) model(flow string) (*Model, error) {
	if m := b.models[flow]; m != nil {
		return m, nil
	}
	if b.source == nil {
		return nil, errors.New("there are no flows to borrow from")
	}
	data, err := b.source(flow)
	if err != nil {
		return nil, err
	}
	m, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("model of %s: %w", flow, err)
	}
	b.models[flow] = m
	return m, nil
}

// borrow copies the settings of a step or adapter.
func (b *builder) borrow(l *Borrowed, from func(*Model) []*Element, what string, settings map[string]string) (*Element, []setting, error) {
	m, err := b.model(l.Flow)
	if err != nil {
		return nil, nil, err
	}
	var found []*Element
	var names []string
	for _, e := range from(m) {
		names = append(names, fmt.Sprintf("%s (%s)", e.ID, oneLine(e.Name)))
		if e.ID == l.Step {
			found = []*Element{e}
			break
		}
		if e.Name == l.Step {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		return nil, nil, fmt.Errorf("%s has %d of %q as %s (it has: %s)", l.Flow, len(found), l.Step, what, strings.Join(names, ", "))
	}
	e := found[0]
	var props []setting
	var free []string
	for _, k := range slices.Sorted(maps.Keys(e.Props)) {
		props = append(props, setting{k, e.Props[k]})
		if !fixed[k] {
			free = append(free, k)
		}
	}
	props, err = given(fmt.Sprintf("%s of %s", l.Step, l.Flow), props, settings, free)
	return e, props, err
}

// uses notes the parameters in settings; own are those the description gives.
func (b *builder) uses(owner string, props []setting, own map[string]string, flow string) {
	variant := ""
	for _, p := range props {
		if p.k == "cmdVariantUri" {
			variant = p.v
		}
	}
	for _, p := range props {
		for _, m := range reWhole.FindAllStringSubmatch(p.v, -1) {
			from := flow
			if _, ok := own[p.k]; ok {
				from = ""
			}
			b.out.Parameters = append(b.out.Parameters, ParameterUse{Name: m[1], Owner: owner, Variant: variant, Key: p.k, Flow: from})
		}
	}
}

func adapterBase(name, ns, version, proto, direction, uri string) []setting {
	short := version[:strings.LastIndex(version, ".")]
	list := []setting{{"ComponentType", name}, {"ComponentNS", ns}, {"ComponentSWCVName", "external"}, {"ComponentSWCVId", version}, {"Name", name}, {"Description", ""},
		{"MessageProtocol", "None"}, {"MessageProtocolVersion", version}, {"TransportProtocol", proto}, {"TransportProtocolVersion", version},
		{"componentVersion", short}, {"direction", direction}, {"cmdVariantUri", uri}}
	if name == "ProcessDirect" {
		list[6].v = "Not Applicable"
		list = append(list, setting{"Vendor", "SAP"})
	}
	return list
}

// adapters are the blocks of known adapters, as SAP's editor writes them.
func adapterBlock(kind, direction string) []setting {
	switch kind + " " + direction {
	case "https Sender":
		return append(adapterBase("HTTPS", "sap", "1.5.0", "HTTPS", direction, "ctype::AdapterVariant/cname::sap:HTTPS/tp::HTTPS/mp::None/direction::Sender/version::1.5.0"),
			setting{"urlPath", ""}, setting{"senderAuthType", "RoleBased"}, setting{"userRole", "ESBMessaging.send"}, setting{"xsrfProtection", "0"}, setting{"maximumBodySize", "40"}, setting{"maximumAttachmentSize", "100"}, setting{"clientCertificates", ""})
	case "processdirect Sender":
		return append(adapterBase("ProcessDirect", "sap", "1.1.2", "Not Applicable", direction, "ctype::AdapterVariant/cname::ProcessDirect/vendor::SAP/tp::Not Applicable/mp::Not Applicable/direction::Sender/version::1.1.2"), setting{"address", ""})
	case "processdirect Receiver":
		return append(adapterBase("ProcessDirect", "sap", "1.1.2", "Not Applicable", direction, "ctype::AdapterVariant/cname::ProcessDirect/vendor::SAP/tp::Not Applicable/mp::Not Applicable/direction::Receiver/version::1.1.1"), setting{"address", ""})
	case "http Receiver":
		return append(adapterBase("HTTP", "sap", "1.4.1", "HTTP", direction, "ctype::AdapterVariant/cname::sap:HTTP/tp::HTTP/mp::None/direction::Receiver/version::1.4.1"),
			setting{"httpAddressWithoutQuery", ""}, setting{"httpAddressQuery", ""}, setting{"httpMethod", "POST"}, setting{"authenticationMethod", "None"}, setting{"credentialName", ""},
			setting{"proxyType", "Internet"}, setting{"locationID", ""}, setting{"httpRequestTimeout", "60000"}, setting{"httpShouldSendBody", "false"})
	}
	return nil
}

// adapter writes the participant and the message flow of an adapter.
func (b *builder) adapter(a AdapterSpec, direction, step string) error {
	types, what, part := StartTypes, "start", "EndpointSender"
	if direction == "Receiver" {
		types, what, part = ReceiverTypes, "receiver", "EndpointRecevier"
	}
	var props []setting
	var err error
	flow := ""
	switch {
	case (a.Like == nil) == (a.Type == ""):
		return fmt.Errorf("the %s needs a type (%s) or like, not both", what, known(types))
	case a.Like != nil:
		flow = a.Like.Flow
		_, props, err = b.borrow(a.Like, func(m *Model) (l []*Element) {
			for _, e := range m.Adapters {
				if e.Props["direction"] == direction {
					l = append(l, e)
				}
			}
			return l
		}, direction+" adapter", a.Settings)
	case types[a.Type] == nil:
		return fmt.Errorf("unknown %s %q: %s, or like an adapter of an existing flow", what, a.Type, known(types))
	default:
		allowed := types[a.Type]
		if strings.TrimSpace(a.Settings[allowed[0]]) == "" {
			return fmt.Errorf("the %s %s needs the setting %s", what, a.Type, allowed[0])
		}
		props, err = given("the "+what+" "+a.Type, adapterBlock(a.Type, direction), a.Settings, allowed)
	}
	if err != nil {
		return err
	}
	name := a.System
	if name == "" {
		name = part[len("Endpoint"):]
		if direction == "Receiver" {
			name = "Receiver"
		}
	}
	i := slices.IndexFunc(props, func(p setting) bool { return p.k == "system" })
	if i >= 0 {
		props[i].v = name
	} else {
		props = append(props, setting{"system", name})
	}
	id, line := b.id("Participant"), b.id("MessageFlow")
	label := ""
	for _, p := range props {
		if p.k == "ComponentType" {
			label = p.v
		}
	}
	own := []setting{{"ifl:type", part}}
	from, to := step, id
	if direction == "Sender" {
		own = append([]setting{{"enableBasicAuthentication", "false"}}, own...)
		from, to = id, step
	}
	fmt.Fprintf(&b.collab, `<bpmn2:participant id="%s" ifl:type="%s" name="%s">%s</bpmn2:participant><bpmn2:messageFlow id="%s" name="%s" sourceRef="%s" targetRef="%s">%s</bpmn2:messageFlow>`,
		id, part, escaped(name), properties(own), line, escaped(label), from, to, properties(props))
	b.uses(name, props, a.Settings, flow)
	return nil
}

func (b *builder) start(w *strings.Builder, a AdapterSpec, id string) error {
	if a.Type != "timer" || a.Like != nil {
		b.element(w, "startEvent", id, "Start", []setting{{"componentVersion", "1.0"}, {"cmdVariantUri", "ctype::FlowstepVariant/cname::MessageStartEvent/version::1.0"}}, "<bpmn2:messageEventDefinition/>")
		return b.adapter(a, "Sender", id)
	}
	if _, err := given("the start timer", nil, a.Settings, StartTypes["timer"]); err != nil {
		return err
	}
	t, once := reDaily.FindStringSubmatch(a.Settings["daily"]), a.Settings["once"]
	if (t == nil) != (once == "true") || once != "" && once != "true" || once != "" && a.Settings["daily"] != "" {
		return errors.New(`the start timer needs the setting daily, a time in UTC such as "06:30", or once: "true" to run once when it is deployed`)
	}
	schedule := [][2]string{{"triggerType", "simple"}, {"noOfSchedules", "1"}, {"schedule1", "fireNow=true"}}
	if t != nil {
		schedule = [][2]string{{"dayValue", ""}, {"monthValue", ""}, {"yearValue", ""}, {"dateType", "DAILY"}, {"hourValue", t[1]}, {"minutesValue", t[2]}, {"timeType", "ON_TIME"},
			{"timeZone", "( UTC 0:00 ) Greenwich Mean Time(Etc/GMT)"}, {"triggerType", "cron"}, {"noOfSchedules", "1"},
			{"schedule1", fmt.Sprintf("0+%d+%d+?+*+*+*&trigger.timeZone=Etc/GMT", number(t[2]), number(t[1]))}}
	}
	var rows strings.Builder
	for _, r := range schedule {
		fmt.Fprintf(&rows, "<row><cell>%s</cell><cell>%s</cell></row>", r[0], escaped(r[1]))
	}
	b.element(w, "startEvent", id, "Timer", nil, fmt.Sprintf(`<bpmn2:timerEventDefinition id="%s">%s</bpmn2:timerEventDefinition>`, b.id("TimerEventDefinition"),
		properties([]setting{{"scheduleKey", rows.String()}, {"componentVersion", "1.4"}, {"cmdVariantUri", "ctype::FlowstepVariant/cname::intermediatetimer/version::1.4.0"}, {"activityType", "StartTimerEvent"}})))
	return nil
}

func number(two string) int { return int(two[0]-'0')*10 + int(two[1]-'0') }

func flowstep(name, version, activity string, more ...setting) []setting {
	return append([]setting{{"componentVersion", version[:strings.LastIndex(version, ".")]}, {"activityType", activity}, {"cmdVariantUri", "ctype::FlowstepVariant/cname::" + name + "/version::" + version}}, more...)
}

func (b *builder) steps(w *strings.Builder, steps []StepSpec, open []way, depth int) ([]way, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("routers more than %d deep", maxDepth)
	}
	for _, s := range steps {
		if len(b.names) >= maxBuiltSteps {
			return nil, fmt.Errorf("more than %d steps: split the flow", maxBuiltSteps)
		}
		if strings.TrimSpace(s.Name) == "" || b.names[s.Name] {
			return nil, fmt.Errorf("step %q: every step needs a name of its own", s.Name)
		}
		b.names[s.Name] = true
		next, err := b.step(w, s, open, depth)
		if err != nil {
			return nil, fmt.Errorf("step %q: %w", s.Name, err)
		}
		open = next
	}
	return open, nil
}

// misplaced names a field the type of a step does not use.
func misplaced(s StepSpec) error {
	for _, f := range []struct {
		set        bool
		name, only string
	}{{s.File != "", "file", "script xslt"}, {s.Header != "", "header", "xslt"}, {s.Headers != nil || s.Properties != nil || s.Body != nil, "headers, properties or body", "content-modifier"},
		{s.Receiver != nil, "a receiver", "request-reply send"}, {s.Routes != nil, "routes", "router"}} {
		if f.set && !slices.Contains(strings.Fields(f.only), s.Type) {
			return fmt.Errorf("%s: only for %s", f.name, strings.Join(strings.Fields(f.only), " and "))
		}
	}
	return nil
}

func (b *builder) step(w *strings.Builder, s StepSpec, open []way, depth int) ([]way, error) {
	if (s.Like == nil) == (s.Type == "") {
		return nil, fmt.Errorf("needs a type (%s) or like, not both", known(StepTypes))
	}
	if err := misplaced(s); err != nil {
		return nil, err
	}
	if s.Like != nil {
		return b.borrowedStep(w, s, open)
	}
	allowed, ok := StepTypes[s.Type]
	if !ok {
		return nil, fmt.Errorf("unknown type %q: %s, or like a step of an existing flow", s.Type, known(StepTypes))
	}
	tag, kind := "callActivity", "CallActivity"
	var props []setting
	switch s.Type {
	case "router":
		if len(s.Settings) > 0 {
			return nil, errors.New("a router takes no settings")
		}
		return b.router(w, s, open, depth)
	case "content-modifier":
		headers, err := table(s.Headers)
		if err != nil {
			return nil, err
		}
		values, err := table(s.Properties)
		if err != nil {
			return nil, err
		}
		body, bodyType := "", "constant"
		if s.Body != nil {
			body = *s.Body
			if strings.Contains(body, "${") {
				bodyType = "expression"
			}
		} else if headers == "" && values == "" {
			return nil, errors.New("a content modifier needs headers, properties or a body")
		}
		props = flowstep("Enricher", "1.5.1", "Enricher", setting{"bodyType", bodyType}, setting{"headerTable", headers}, setting{"propertyTable", values}, setting{"wrapContent", body})
	case "script":
		ext := s.File[strings.LastIndex(s.File, ".")+1:]
		sub := map[string]string{"groovy": "GroovyScript", "gsh": "GroovyScript", "js": "JavaScript"}[ext]
		name, v2 := strings.CutPrefix(s.File, "v2/") // Groovy step version 2 reads only script/v2/
		if sub == "" || !reFileName.MatchString(name) || v2 && ext != "groovy" {
			return nil, fmt.Errorf("file %q is not a script (.groovy, .gsh, .js, or v2/<name>.groovy)", s.File)
		}
		version := "1.1.2"
		if v2 {
			version = "2.0.0"
		}
		props = flowstep(sub, version, "Script", setting{"subActivityType", sub}, setting{"script", s.File}, setting{"scriptFunction", ""}, setting{"scriptBundleId", ""})
		b.file("script/" + s.File)
	case "xslt":
		if s.Header != "" {
			if s.File != "" || !reHeaderName.MatchString(s.Header) {
				return nil, fmt.Errorf("takes its stylesheet from a file or from a header, and %q is not the name of a header", s.Header)
			}
			props = flowstep("XSLTMapping", "1.2.0", "Mapping", setting{"subActivityType", "XSLTMapping"}, setting{"mappingSource", "mappingSrcHeader"}, setting{"mappingHeaderNameKey", s.Header}, setting{"mappingoutputformat", "Bytes"})
			break
		}
		name, ext := cutExt(s.File)
		if (ext != "xsl" && ext != "xslt") || !reFileName.MatchString(s.File) {
			return nil, fmt.Errorf("file %q is not a stylesheet (.xsl, .xslt)", s.File)
		}
		props = flowstep("XSLTMapping", "1.2.0", "Mapping", setting{"subActivityType", "XSLTMapping"}, setting{"mappingSource", "mappingSrcIflow"}, setting{"mappinguri", "dir://mapping/xslt/src/main/resources/mapping/" + s.File},
			setting{"mappingname", name}, setting{"mappingpath", "src/main/resources/mapping/" + name}, setting{"mappingoutputformat", "Bytes"}, setting{"mappingHeaderNameKey", ""})
		b.file("mapping/" + s.File)
	case "xml-to-json":
		props = flowstep("XmlToJsonConverter", "1.0.8", "XmlToJsonConverter", setting{"useNamespaces", "true"}, setting{"jsonNamespaceMapping", ""}, setting{"jsonNamespaceSeparator", ":"}, setting{"jsonOutputEncoding", ""},
			setting{"xmlJsonConvertAllElements", "all"}, setting{"xmlJsonPathTable", ""}, setting{"xmlJsonSuppressRootElement", "false"}, setting{"xmlJsonUseStreaming", "false"})
	case "request-reply":
		tag, kind, props = "serviceTask", "ServiceTask", flowstep("ExternalCall", "1.0.4", "ExternalCall")
	case "send":
		tag, kind, props = "serviceTask", "ServiceTask", flowstep("Send", "1.0.4", "Send")
	}
	props, err := given("a "+s.Type+" step", props, s.Settings, allowed)
	if err != nil {
		return nil, err
	}
	id := b.id(kind)
	b.element(w, tag, id, s.Name, props, "")
	b.connect(w, open, id)
	b.uses(s.Name, props, s.Settings, "")
	if tag == "serviceTask" {
		if s.Receiver == nil {
			return nil, errors.New("needs a receiver")
		}
		if s.Type == "send" && s.Receiver.Type == "processdirect" {
			return nil, errors.New("SAP has no Send over ProcessDirect: use request-reply")
		}
		if err := b.adapter(*s.Receiver, "Receiver", id); err != nil {
			return nil, err
		}
	}
	return []way{{from: id}}, nil
}

func cutExt(name string) (base, ext string) {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return name, ""
	}
	return name[:i], name[i+1:]
}

func (b *builder) file(name string) {
	if !slices.Contains(b.out.Files, name) {
		b.out.Files = append(b.out.Files, name)
	}
}

func (b *builder) router(w *strings.Builder, s StepSpec, open []way, depth int) ([]way, error) {
	if len(s.Routes) < 2 {
		return nil, errors.New("a router needs at least two routes")
	}
	id, fallback := b.id("ExclusiveGateway"), ""
	names := map[string]bool{}
	ways := make([]way, len(s.Routes))
	for i := range s.Routes {
		r := &s.Routes[i]
		if strings.TrimSpace(r.Name) == "" || names[r.Name] {
			return nil, fmt.Errorf("route %q: every route needs a name of its own", r.Name)
		}
		names[r.Name] = true
		ways[i] = way{from: id, route: r, id: b.id("SequenceFlow")}
		if r.Condition == "" {
			if fallback != "" {
				return nil, errors.New("two routes without a condition: only the default route has none")
			}
			fallback = ways[i].id
		}
	}
	if fallback == "" {
		return nil, errors.New("no default route: one route must be without a condition")
	}
	fmt.Fprintf(w, `<bpmn2:exclusiveGateway default="%s" id="%s" name="%s">%s</bpmn2:exclusiveGateway>`, fallback, id, escaped(s.Name),
		properties(flowstep("ExclusiveGateway", "1.1.2", "ExclusiveGateway", setting{"throwException", "false"})))
	b.connect(w, open, id)
	var out []way
	for i, r := range s.Routes {
		end, err := b.steps(w, r.Steps, ways[i:i+1], depth+1)
		if err != nil {
			return nil, fmt.Errorf("route %q: %w", r.Name, err)
		}
		out = append(out, end...)
	}
	return out, nil
}

// borrowedStep copies a step that stands for itself: no router, no call of a
// local process, and no call of a system, which needs request-reply or send.
func (b *builder) borrowedStep(w *strings.Builder, s StepSpec, open []way) ([]way, error) {
	e, props, err := b.borrow(s.Like, func(m *Model) (l []*Element) {
		for _, id := range m.Order {
			e := m.Elements[id]
			if e.Tag == "callActivity" && e.Props["processId"] == "" {
				l = append(l, e)
			}
		}
		return l
	}, "a step", s.Settings)
	if err != nil {
		return nil, err
	}
	for _, p := range props {
		if s.Settings[p.k] != "" {
			continue
		}
		if p.k == "script" && p.v != "" && e.Props["scriptBundleId"] == "" {
			b.takes(s.Like.Flow, "script/"+p.v)
		}
		if _, rest, ok := strings.Cut(p.v, "src/main/resources/"); ok && strings.HasSuffix(p.k, "uri") {
			b.takes(s.Like.Flow, rest)
		}
	}
	id := b.id("CallActivity")
	b.element(w, "callActivity", id, s.Name, props, "")
	b.connect(w, open, id)
	b.uses(s.Name, props, s.Settings, s.Like.Flow)
	return []way{{from: id}}, nil
}

func (b *builder) takes(flow, file string) {
	if !slices.Contains(b.out.Borrowed[flow], file) {
		b.out.Borrowed[flow] = append(b.out.Borrowed[flow], file)
	}
}

// table writes the rows of a content modifier.
func table(list []VariableSpec) (string, error) {
	var w strings.Builder
	seen := map[string]bool{}
	for _, v := range list {
		if strings.TrimSpace(v.Name) == "" || seen[v.Name] {
			return "", fmt.Errorf("%q: every header and property needs a name of its own", v.Name)
		}
		seen[v.Name] = true
		if !slices.Contains([]string{"constant", "expression", "header", "property", "xpath"}, v.Type) {
			return "", fmt.Errorf("%s: type %q is not constant, expression, header, property or xpath", v.Name, v.Type)
		}
		data := v.DataType
		if data == "" && v.Type == "xpath" {
			data = "java.lang.String"
		}
		fmt.Fprintf(&w, "<row><cell id='Action'>Create</cell><cell id='Type'>%s</cell><cell id='Value'>%s</cell><cell id='Default'></cell><cell id='Name'>%s</cell><cell id='Datatype'>%s</cell></row>",
			v.Type, escaped(v.Value), escaped(v.Name), escaped(data))
	}
	return w.String(), nil
}

// Setting is a new value of a setting of a step or adapter, named by its ID, or
// by its name when only one has it.
type Setting struct{ Step, Key, Value string }

// ConditionKey is the key of the condition of a router's way in a Setting.
const ConditionKey = "condition"

func setCondition(doc *etree.Document, c Setting) error {
	for _, f := range doc.FindElements("//sequenceFlow") {
		if f.SelectAttrValue("id", "") != c.Step {
			continue
		}
		e := f.FindElement("conditionExpression")
		if e == nil {
			return fmt.Errorf("the way %s has no condition", c.Step)
		}
		if strings.TrimSpace(c.Value) == "" {
			return fmt.Errorf("the condition of the way %s cannot be empty", c.Step)
		}
		e.SetText(c.Value)
		return nil
	}
	return fmt.Errorf("the flow has no way %q with a condition: use its ID", c.Step)
}

// SetSettings changes settings that are there. What says what a step is, such
// as its version, cannot be changed. The key condition of a router's way is
// its condition.
func SetSettings(data []byte, changes []Setting) ([]byte, error) {
	doc := NewDocument()
	if err := doc.ReadFromBytes(data); err != nil {
		return nil, err
	}
	for _, c := range changes {
		if c.Key == ConditionKey {
			if err := setCondition(doc, c); err != nil {
				return nil, err
			}
			continue
		}
		var found []*etree.Element
		for _, el := range doc.FindElements("//*[@id]") {
			if el.FindElement("extensionElements/property") == nil || el.Tag == "participant" {
				continue
			}
			if el.SelectAttrValue("id", "") == c.Step {
				found = []*etree.Element{el}
				break
			}
			if el.SelectAttrValue("name", "") == c.Step {
				found = append(found, el)
			}
		}
		if len(found) != 1 {
			return nil, fmt.Errorf("the flow has %d steps or adapters %q: use the ID of one", len(found), c.Step)
		}
		if fixed[c.Key] {
			return nil, fmt.Errorf("%s: %s says what the step is and cannot be changed", c.Step, c.Key)
		}
		var value *etree.Element
		var keys []string
		for _, p := range found[0].FindElements("extensionElements/property") {
			if k := p.SelectElement("key"); k != nil {
				if k.Text() == c.Key {
					if value = p.SelectElement("value"); value == nil {
						value = p.CreateElement("value")
						value.Space = k.Space
					}
				} else if !fixed[k.Text()] {
					keys = append(keys, k.Text())
				}
			}
		}
		if value == nil {
			return nil, fmt.Errorf("%s has no setting %q (it has: %s)", c.Step, c.Key, strings.Join(keys, ", "))
		}
		value.SetText(c.Value)
	}
	return doc.WriteToBytes()
}
