package iflow

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

// lineModel is a flow of steps named by their ID; flows are "a>b" or "a>b:condition".
func lineModel(steps, flows string) []byte {
	var b strings.Builder
	b.WriteString(`<definitions><process id="P">`)
	for _, s := range strings.Fields(steps) {
		tag := map[byte]string{'s': "startEvent", 'e': "endEvent", 'r': "exclusiveGateway"}[s[0]]
		if tag == "" {
			tag = "callActivity"
		}
		fmt.Fprintf(&b, `<%s id="%s" name="%s"/>`, tag, s, s)
	}
	for i, f := range strings.Fields(flows) {
		way, cond, _ := strings.Cut(f, ":")
		from, to, _ := strings.Cut(way, ">")
		fmt.Fprintf(&b, `<sequenceFlow id="F%d" sourceRef="%s" targetRef="%s"><conditionExpression>%s</conditionExpression></sequenceFlow>`, i, from, to, cond)
	}
	b.WriteString(`</process></definitions>`)
	return []byte(b.String())
}

func lineText(steps []LineStep) string {
	var out []string
	for _, s := range steps {
		t := s.ID
		if s.Kind == "goto" {
			t = "^" + t
		}
		if len(s.Branches) > 0 {
			var ways []string
			for _, w := range s.Branches {
				ways = append(ways, lineText(w.Steps))
			}
			t += "(" + strings.Join(ways, " | ") + ")"
		}
		out = append(out, t)
	}
	return strings.Join(out, " ")
}

func TestLineFollowsTheMessage(t *testing.T) {
	for _, c := range []struct{ name, steps, flows, want string }{
		{"in the order of the way, not of the model", "e b a s", "s>a a>b b>e", "s a b e"},
		{"ways that meet", "s r a b c e", "s>r r>a:x r>b a>c b>c c>e", "s r(a | b) c e"},
		{"a way past the others", "s r a c e", "s>r r>a r>c a>c c>e", "s r(a | ) c e"},
		{"ways that end alone", "s r a e1 b e2", "s>r r>a r>b a>e1 b>e2", "s r(a e1 | b e2)"},
		{"one ends, two meet", "s r a b c e e1", "s>r r>a r>b r>e1 a>c b>c c>e", "s r(a | b | e1) c e"},
		{"one router in another", "s r1 r2 a b c d e", "s>r1 r1>r2 r1>c r2>a r2>b a>d b>d c>d d>e", "s r1(r2(a | b) | c) d e"},
		{"a way back", "s a r b e", "s>a a>r r>a r>b b>e", "s a r(^a | b e)"},
		{"a step nothing leads to", "s a e lost", "s>a a>e", "s a e lost"},
		{"one ends in a branch", "s r1 r2 a c d e e2", "s>r1 r1>r2 r1>c r2>a r2>e2 a>d c>d d>e", "s r1(r2(a | e2) | c) d e"},
		{"past where the ways around meet", "s r1 r2 r3 a b c d e", "s>r1 r1>r2 r1>c r2>r3 r2>b r3>a r3>d a>b b>d c>d d>e", "s r1(r2(r3(a | ^d) | ) b | c) d e"},
		{"all ways back", "s a r b c", "s>a a>r r>a r>a b>c", "s a r(^a | ^a) b c"},
		{"a circle alone", "s e a b", "s>e a>b b>a", "s e a b ^a"},
	} {
		got, err := Line(lineModel(c.steps, c.flows))
		if err != nil {
			t.Fatal(err)
		}
		if text := lineText(got[0].Steps); len(got) != 1 || text != c.want {
			t.Errorf("%s: %q, want %q", c.name, text, c.want)
		}
	}
}

// lineFlows collects which step follows which; next is where the steps go on.
func lineFlows(steps []LineStep, next string, out map[string]int) {
	for i, s := range steps {
		after := next
		if i+1 < len(steps) {
			after = steps[i+1].ID
		}
		switch {
		case s.Kind == "goto" || s.Last:
		case len(s.Branches) > 0:
			for _, b := range s.Branches {
				first := after
				if len(b.Steps) > 0 {
					first = b.Steps[0].ID
				}
				out[s.ID+">"+first]++
				lineFlows(b.Steps, after, out)
			}
		case after != "":
			out[s.ID+">"+after]++
		}
	}
}

func TestLineShowsEveryConnection(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		n := 3 + rnd.IntN(8)
		steps, flows, want := []string{"s0"}, []string{}, map[string]int{}
		for i := 1; i < n; i++ {
			steps = append(steps, fmt.Sprintf("x%d", i))
		}
		for i := range steps {
			for range []int{0, 1, 1, 1, 2, 2, 3}[rnd.IntN(7)] {
				to := rnd.IntN(n)
				if rnd.IntN(4) > 0 { // mostly forwards
					to = min(n-1, i+1+rnd.IntN(3))
				}
				flows = append(flows, steps[i]+">"+steps[to])
				want[flows[len(flows)-1]]++
			}
		}
		line, err := Line(lineModel(strings.Join(steps, " "), strings.Join(flows, " ")))
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int{}
		lineFlows(line[0].Steps, "", got)
		if !maps.Equal(got, want) {
			t.Fatalf("%v: %s\ngot  %v\nwant %v", flows, lineText(line[0].Steps), got, want)
		}
	}
}

func TestLineLeavesOutWhatIsNoStep(t *testing.T) {
	line, err := Line([]byte(`<definitions><process id="P"><documentation id="d"/><laneSet id="l"/><startEvent id="s"/><textAnnotation id="t"/><association id="a"/></process></definitions>`))
	if err != nil || lineText(line[0].Steps) != "s" {
		t.Errorf("%v %v", line, err)
	}
}

func TestLineOfRealModels(t *testing.T) {
	models := map[string][]byte{"demo": []byte(readDemoFlow(t))}
	for _, f := range []string{"-16.iflw", "-30.iflw", "-45.iflw"} {
		if data, err := os.ReadFile(f); err == nil {
			models[f] = data
		}
	}
	for name, data := range models {
		m, err := Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		line, err := Line(data)
		if err != nil {
			t.Fatal(err)
		}
		count := map[string]int{}
		adapters := 0
		var walk func([]LineStep)
		walk = func(steps []LineStep) {
			for _, s := range steps {
				if s.Kind != "goto" {
					count[s.ID]++
					adapters += len(s.Adapters)
				}
				for _, b := range s.Branches {
					walk(b.Steps)
				}
			}
		}
		for _, p := range line {
			walk(p.Steps)
		}
		for id, e := range m.Elements {
			if want := map[bool]int{true: 0, false: 1}[containerTags[e.Tag]]; count[id] != want {
				t.Errorf("%s: %s %s stands %d times in the line", name, e.Tag, id, count[id])
			}
		}
		if adapters != len(m.Adapters) {
			t.Errorf("%s: %d of %d adapters", name, adapters, len(m.Adapters))
		}
		if line[0].Kind != "main" {
			t.Errorf("%s: begins with %s", name, line[0].Kind)
		}
	}
}

// Exception subprocesses stand below the process they belong to, in a main
// and in a local one, whichever of the two ways the model marks them.
func TestLineOfProcessesAndTheirErrors(t *testing.T) {
	prop := func(kv ...string) string {
		s := "<extensionElements>"
		for i := 0; i < len(kv); i += 2 {
			s += "<property><key>" + kv[i] + "</key><value>" + kv[i+1] + "</value></property>"
		}
		return s + "</extensionElements>"
	}
	steps := func(p, call, errs string) string {
		return `<startEvent id="` + p + `s"/>` + call + `<endEvent id="` + p + `e"/><sequenceFlow id="` + p + `1" sourceRef="` + p + `s" targetRef="` + p + `c"/><sequenceFlow id="` + p + `2" sourceRef="` + p + `c" targetRef="` + p + `e"/>` + errs
	}
	handler := func(p, attr, more string) string {
		return `<subProcess id="` + p + `X" name="On error"` + attr + `>` + more + steps(p+"X", `<callActivity id="`+p+`Xc" name="Alert">`+prop("activityType", "Script")+`</callActivity>`, "") + `</subProcess>`
	}
	line, err := Line([]byte(`<definitions><collaboration><participant id="PB" name="Check order" processRef="B"/><participant id="PA" name="Main" processRef="A"/></collaboration>` +
		`<process id="B">` + steps("B", `<callActivity id="Bc" name="Each item">`+prop("activityType", "ProcessCallElement", "cmdVariantUri", "ctype::FlowstepVariant/cname::LoopingProcess/version::1.1.0", "maxLoopCount", "10", "processId", "C")+`</callActivity>`,
		handler("B", "", prop("activityType", "ErrorEventSubProcessTemplate"))) + `</process>` +
		`<process id="A">` + steps("A", `<callActivity id="Ac" name="Check">`+prop("activityType", "ProcessCallElement", "processId", "B")+`</callActivity>`, handler("A", ` triggeredByEvent="true"`, "")) + `</process>` +
		`<process id="C" name="Item">` + steps("C", `<callActivity id="Cc"/>`, "") + `</process></definitions>`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range line {
		got = append(got, strings.TrimSpace(p.Kind+" "+p.Name+" "+p.Container)+": "+lineText(p.Steps))
	}
	want := []string{"main Main: As Ac Ae", "exception On error A: AXs AXc AXe", "local Check order: Bs Bc Be", "exception On error B: BXs BXc BXe", "local Item: Cs Cc Ce"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if s := line[0].Steps[1]; s.Kind != "process" || s.Process != "B" || s.Loop {
		t.Errorf("the call: %+v", s)
	}
	if s := line[2].Steps[1]; s.Kind != "process" || s.Process != "C" || s.Type != "Looping process call" || !s.Loop || s.Limit != "10" {
		t.Errorf("the loop: %+v", s)
	}
}

func TestLineOfALocalProcessNothingCalls(t *testing.T) {
	line, err := Line([]byte(`<definitions><process id="L"><extensionElements><property><key>processType</key><value>directCall</value></property></extensionElements><startEvent id="a"/></process><process id="M"><startEvent id="b"/></process></definitions>`))
	if err != nil || len(line) != 2 || line[0].ID != "M" || line[1].ID != "L" || line[1].Kind != "local" {
		t.Errorf("%+v, %v", line, err)
	}
}

func TestLineLoopLimit(t *testing.T) {
	line, err := Line([]byte(`<definitions><process id="A"><startEvent id="s"/><callActivity id="c" name="Each"><extensionElements><property><key>activityType</key><value>ProcessCallElement</value></property>` +
		`<property><key>subActivityType</key><value>LoopingProcess</value></property><property><key>processId</key><value>B</value></property></extensionElements>` +
		`<standardLoopCharacteristics id="l" loopMaximum="25"><loopCondition>/a</loopCondition></standardLoopCharacteristics></callActivity><endEvent id="e"/>` +
		`<sequenceFlow id="1" sourceRef="s" targetRef="c"/><sequenceFlow id="2" sourceRef="c" targetRef="e"/></process><process id="B"/></definitions>`))
	if err != nil {
		t.Fatal(err)
	}
	if s := line[0].Steps[1]; !s.Loop || s.Limit != "25" {
		t.Errorf("%+v", s)
	}
}
