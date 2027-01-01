package iflow

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// LineProcess is a process or exception subprocess read along its message's
// way, for a view that shows a flow as a line instead of a drawing.
type LineProcess struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is main (something starts it), local (another step calls it) or
	// exception (it runs after an error).
	Kind string `json:"kind"`
	// Container is the process an exception subprocess belongs to.
	Container string     `json:"container,omitempty"`
	Steps     []LineStep `json:"steps"`
}

// LineStep is a stop on the way.
type LineStep struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is start, end, script, mapping, call (a system), process (a local
	// process), branch, step, or goto: the way goes on at a step listed elsewhere.
	Kind string `json:"kind"`
	// Type is the step type in words.
	Type string `json:"type"`
	// Fine marks a step that only prepares the message: a view may fold it.
	Fine bool `json:"fine,omitempty"`
	// Last: the way ends here, at an end or because nothing follows. What is
	// listed after the last step of all ways is not reached from them.
	Last     bool          `json:"last,omitempty"`
	Adapters []LineAdapter `json:"adapters,omitempty"`
	// Process is the ID of the local process the step calls.
	Process string `json:"process,omitempty"`
	// Loop: the step calls the process again and again; Limit is how often at
	// most, "" when the model does not say.
	Loop     bool         `json:"loop,omitempty"`
	Limit    string       `json:"limit,omitempty"`
	Branches []LineBranch `json:"branches,omitempty"`
}

// LineAdapter connects a step with a system.
type LineAdapter struct {
	ID      string `json:"id"`
	Adapter string `json:"adapter"`
	System  string `json:"system"`
	// In: the system sends, otherwise it receives.
	In bool `json:"in"`
}

// LineBranch is one way out of a step with several, up to where they meet.
type LineBranch struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Condition string     `json:"condition,omitempty"`
	Steps     []LineStep `json:"steps"`
}

var lineTypes = map[string]string{
	"Enricher": "Content modifier", "ExternalCall": "Request reply", "ProcessCallElement": "Process call", "LoopingProcessCall": "Looping process call",
	"XmlToJsonConverter": "XML to JSON", "JsonToXmlConverter": "JSON to XML", "XmlToCsvConverter": "XML to CSV", "CsvToXmlConverter": "CSV to XML",
	"XmlModifier": "XML modifier", "XmlValidator": "XML validator", "contentEnricherWithLookup": "Content enricher", "DBstorage": "Data store",
	"ExclusiveGateway": "Router", "exclusiveGateway": "Router", "ParallelGateway": "Join", "parallelGateway": "Multicast", "SequentialMulticast": "Sequential multicast",
}

// notSteps are children of a process a message does not pass.
var notSteps = map[string]bool{
	"subProcess": true, "textAnnotation": true, "association": true, "documentation": true, "laneSet": true, "lane": true, "group": true,
	"dataObject": true, "dataObjectReference": true, "dataStoreReference": true, "property": true, "ioSpecification": true,
}

// the setting with the most rounds of a loop
var (
	reLoopLimit = regexp.MustCompile(`(?i)^max.*(loop|iteration)`)
	reDigits    = regexp.MustCompile(`^[0-9]+$`)
)

var camel = regexp.MustCompile(`([a-z])([A-Z])`)

// Line reads a model along the way of its messages: main processes first,
// then local ones, also those nothing calls, each followed by its exception subprocesses. Every
// step stands in it once; a step nothing leads to comes at the end.
func Line(data []byte) ([]LineProcess, error) {
	m, err := Parse(data)
	if err != nil {
		return nil, err
	}
	l := &liner{m: m, adapters: map[string][]LineAdapter{}, seen: map[string]bool{}, flows: map[string][]*SequenceFlow{}}
	systems := map[string]string{}
	for _, p := range m.Participants {
		systems[p.ID] = oneLine(p.Name)
	}
	for _, a := range m.Adapters {
		in := m.Elements[a.Target] != nil
		at, system := a.Source, a.Target
		if in {
			at, system = a.Target, a.Source
		}
		l.adapters[at] = append(l.adapters[at], LineAdapter{ID: a.ID, Adapter: cmp.Or(a.Props["ComponentType"], a.Kind()), System: systems[system], In: in})
	}
	for _, f := range m.Flows {
		if m.Elements[f.Source] != nil && m.Elements[f.Target] != nil {
			l.flows[f.Source] = append(l.flows[f.Source], f)
		}
	}
	called := map[string]bool{}
	children := map[string][]*Element{}
	for _, id := range m.Order {
		e := m.Elements[id]
		if e == nil {
			continue
		}
		if p := e.Props["processId"]; p != "" {
			called[p] = true
		}
		if e.Container != "" && e.Container != id {
			children[e.Container] = append(children[e.Container], e)
		}
	}
	names := map[string]string{}
	for _, p := range m.Participants {
		if p.ProcessRef != "" {
			names[p.ProcessRef] = oneLine(p.Name)
		}
	}
	var mains, locals []LineProcess
	var add func(e *Element, kind, container string) []LineProcess
	add = func(e *Element, kind, container string) []LineProcess {
		out := []LineProcess{{ID: e.ID, Name: cmp.Or(names[e.ID], oneLine(e.Name), e.ID), Kind: kind, Container: container, Steps: l.process(children[e.ID])}}
		for _, c := range children[e.ID] {
			if c.Tag == "subProcess" {
				sub := "local"
				if c.TriggeredByEvent {
					sub = "exception"
				}
				out = append(out, add(c, sub, e.ID)...)
			}
		}
		return out
	}
	for _, id := range m.Order {
		if e := m.Elements[id]; e != nil && e.Tag == "process" {
			if called[id] || e.Props["processType"] == "directCall" || strings.Contains(e.Kind(), "LocalIntegrationProcess") {
				locals = append(locals, add(e, "local", "")...)
			} else {
				mains = append(mains, add(e, "main", "")...)
			}
		}
	}
	return append(mains, locals...), nil
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

type liner struct {
	m        *Model
	adapters map[string][]LineAdapter
	flows    map[string][]*SequenceFlow // by source, in the order of the model
	seen     map[string]bool
}

func (l *liner) process(own []*Element) []LineStep {
	into := map[string]bool{}
	for _, e := range own {
		for _, f := range l.flows[e.ID] {
			into[f.Target] = true
		}
	}
	out := []LineStep{}
	walk := func(pick func(*Element) bool) {
		for _, e := range own {
			if !notSteps[e.Tag] && !l.seen[e.ID] && pick(e) {
				out = append(out, l.walk(e.ID, nil)...)
			}
		}
	}
	walk(func(e *Element) bool { return e.Tag == "startEvent" })
	walk(func(e *Element) bool { return !into[e.ID] })
	walk(func(*Element) bool { return true }) // a circle nothing leads to
	return out
}

// walk lists the steps from id on, up to but not including the last of stops:
// where this way meets the ones beside it. The others are where the ways
// around it meet; they are listed there.
func (l *liner) walk(id string, stops []string) []LineStep {
	out := []LineStep{}
	stop := ""
	if len(stops) > 0 {
		stop = stops[len(stops)-1]
	}
	for id != "" && id != stop {
		e := l.m.Elements[id]
		if l.seen[id] || slices.Contains(stops, id) {
			return append(out, LineStep{ID: id, Name: lineName(e), Kind: "goto", Type: lineType(e)})
		}
		l.seen[id] = true
		s := l.step(e)
		next := l.flows[id]
		id = ""
		s.Last = len(next) == 0
		if len(next) == 1 {
			id = next[0].Target
		} else if len(next) > 1 {
			id = l.meet(next, stops)
			inner := stops
			if id != stop { // "" too: then no way ends by meeting another
				inner = append(slices.Clip(stops), id)
			}
			s.Fine = false
			s.Kind = "branch"
			for _, f := range next {
				s.Branches = append(s.Branches, LineBranch{ID: f.ID, Name: oneLine(f.Name), Condition: oneLine(f.Condition), Steps: l.walk(f.Target, inner)})
			}
		}
		out = append(out, s)
	}
	return out
}

// meet is the nearest step that most of the ways reach. When no two do it is
// the last of stops if one way leads there, else "".
func (l *liner) meet(ways []*SequenceFlow, stops []string) string {
	count := map[string]int{}
	var order []string
	for _, w := range ways {
		if l.seen[w.Target] {
			continue
		}
		reached := map[string]bool{w.Target: true}
		queue := []string{w.Target}
		for i := 0; i < len(queue); i++ {
			if count[queue[i]]++; count[queue[i]] == 2 {
				order = append(order, queue[i])
			}
			if slices.Contains(stops, queue[i]) {
				continue // what follows belongs to the ways around
			}
			for _, f := range l.flows[queue[i]] {
				if !reached[f.Target] && !l.seen[f.Target] {
					reached[f.Target] = true
					queue = append(queue, f.Target)
				}
			}
		}
	}
	best := ""
	for _, id := range order {
		if count[id] > count[best] {
			best = id
		}
	}
	if best == "" && len(stops) > 0 && count[stops[len(stops)-1]] > 0 {
		return stops[len(stops)-1]
	}
	return best
}

func lineName(e *Element) string { return cmp.Or(oneLine(e.Name), lineType(e)) }

func lineType(e *Element) string {
	kind := cmp.Or(e.Props["activityType"], e.Tag)
	if t := lineTypes[kind]; t != "" {
		return t
	}
	words := strings.ToLower(camel.ReplaceAllString(kind, "$1 $2"))
	return strings.ToUpper(words[:1]) + words[1:]
}

func (l *liner) step(e *Element) LineStep {
	s := LineStep{ID: e.ID, Name: lineName(e), Kind: "step", Type: lineType(e), Adapters: l.adapters[e.ID]}
	kind := cmp.Or(e.Props["activityType"], e.Tag)
	switch {
	case e.Tag == "startEvent":
		s.Kind = "start"
	case e.Tag == "endEvent":
		s.Kind = "end"
	case slices.ContainsFunc(s.Adapters, func(a LineAdapter) bool { return !a.In }):
		s.Kind = "call"
	case e.Props["processId"] != "":
		s.Kind, s.Process = "process", e.Props["processId"]
		if s.Loop = kind == "LoopingProcessCall" || e.Kind() == "LoopingProcess" || e.Props["subActivityType"] == "LoopingProcess"; s.Loop {
			s.Type = lineTypes["LoopingProcessCall"]
			s.Limit = e.LoopMaximum // as SAP writes it; an imported flow can have a setting
			for k, v := range e.Props {
				if reLoopLimit.MatchString(k) && reDigits.MatchString(v) {
					s.Limit = v
				}
			}
		}
	case kind == "Script":
		s.Kind = "script"
	case kind == "Mapping":
		s.Kind = "mapping"
	default:
		s.Fine = harmless[kind]
	}
	return s
}
