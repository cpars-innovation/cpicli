package iflow

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// largeModel writes a flow such as grown ones look: nested routers with named
// ways that join or end, loops, receivers, several processes, exception
// subprocesses. Nothing is drawn yet.
func largeModel(seed uint64, size int) string {
	rnd := rand.New(rand.NewPCG(seed, 7))
	var collab, procs strings.Builder
	n, receivers := 0, 0
	words := []string{"Order", "Customer", "is new", "with error", "Germany", "sales order", "delivery block", "otherwise", "no items found", "standard"}
	text := func(k int) string {
		var w []string
		for range 1 + rnd.IntN(k) {
			w = append(w, words[rnd.IntN(len(words))])
		}
		return strings.Join(w, " ")
	}
	id := func(kind string) string { n++; return fmt.Sprintf("%s_%d", kind, n) }
	process := func(p, tag, attrs string, budget int, call bool) {
		var body strings.Builder
		node := func(tag, name string) string {
			i := id(tag)
			fmt.Fprintf(&body, "<b:%s id=%q name=%q/>", tag, i, name)
			return i
		}
		flow := func(a, b, name string) {
			fmt.Fprintf(&body, "<b:sequenceFlow id=%q name=%q sourceRef=%q targetRef=%q/>", id("F"), name, a, b)
		}
		var steps []string
		var run func(from, name string, budget int) string
		run = func(from, name string, budget int) string {
			for budget > 0 {
				if budget > 6 && rnd.IntN(3) == 0 {
					g := node("exclusiveGateway", text(2))
					flow(from, g, name)
					name = ""
					ways := 2 + rnd.IntN(3)
					join := ""
					if rnd.IntN(3) > 0 {
						join = node("exclusiveGateway", "")
					}
					for w := range ways {
						if w == 0 && join != "" && rnd.IntN(3) == 0 {
							flow(g, join, text(3))
							continue
						}
						last := run(g, text(3), 1+rnd.IntN(budget/2))
						if join != "" {
							flow(last, join, "")
						} else {
							flow(last, node("endEvent", "End "+text(1)), "")
						}
					}
					if join == "" {
						join = node("callActivity", text(2))
						flow(g, join, text(3))
					}
					if rnd.IntN(4) == 0 && len(steps) > 0 {
						flow(join, steps[len(steps)-1], "again")
					}
					from, budget = join, budget-ways*2
					continue
				}
				s := node("callActivity", text(2))
				flow(from, s, name)
				name, from = "", s
				steps = append(steps, s)
				if call && rnd.IntN(6) == 0 {
					receivers++
					fmt.Fprintf(&collab, `<b:participant id="R%d" i:type="EndpointRecevier" name="System %d"/><b:messageFlow id="M%d" name="HTTP" sourceRef=%q targetRef="R%d"/>`, receivers, receivers, receivers, s, receivers)
				}
				budget--
			}
			return from
		}
		start := node("startEvent", "Start")
		flow(run(start, "", budget), node("endEvent", "End"), "")
		if p == "P0" {
			fmt.Fprintf(&collab, `<b:participant id="S" i:type="EndpointSender" name="Sender"/><b:messageFlow id="MS" name="HTTPS" sourceRef="S" targetRef=%q/>`, start)
		}
		fmt.Fprintf(&procs, "<b:%s id=%q name=%q%s>%s", tag, p, "Process "+p, attrs, body.String())
	}
	for i := range 1 + size/25 {
		p := fmt.Sprintf("P%d", i)
		fmt.Fprintf(&collab, `<b:participant id="Pool%s" i:type="IntegrationProcess" name=%q processRef=%q/>`, p, "Process "+p, p)
		process(p, "process", "", size/(1+i*2), true)
		if i%2 == 0 {
			process(p+"X", "subProcess", ` triggeredByEvent="true"`, 2, false)
			procs.WriteString("</b:subProcess>")
		}
		procs.WriteString("</b:process>")
	}
	return `<b:definitions xmlns:b="b" xmlns:i="i" xmlns:bpmndi="bd" xmlns:dc="http://www.omg.org/spec/DD/20100524/DC" xmlns:di="http://www.omg.org/spec/DD/20100524/DI" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><b:collaboration id="C">` +
		collab.String() + `</b:collaboration>` + procs.String() + `<bpmndi:BPMNDiagram id="D"><bpmndi:BPMNPlane id="Pl" bpmnElement="C"/></bpmndi:BPMNDiagram></b:definitions>`
}

var reXY = regexp.MustCompile(`(<dc:Bounds [^>]* x=")([-\d.]+)(" y=")([-\d.]+)`)

// untidied moves every shape a little, as by hand.
func untidied(model string, seed uint64) string {
	rnd := rand.New(rand.NewPCG(seed, 11))
	return reXY.ReplaceAllStringFunc(model, func(s string) string {
		m := reXY.FindStringSubmatch(s)
		x, _ := strconv.ParseFloat(m[2], 64)
		y, _ := strconv.ParseFloat(m[4], 64)
		return m[1] + fmtNum(x+rnd.Float64()*40-20) + m[3] + fmtNum(y+rnd.Float64()*60-30)
	})
}

func TestLayoutLarge(t *testing.T) {
	names, cross, bad, unstable := 0, 0, 0, 0
	for seed := range uint64(25) {
		drawn, _, err := Layout([]byte(largeModel(seed, 10+2*int(seed))), LayoutOptions{})
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := Layout([]byte(untidied(string(drawn), seed)), LayoutOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if again, res, _ := Layout(out, LayoutOptions{}); res.Changed || string(again) != string(out) {
			unstable++
			t.Logf("seed %d: a second run moves %d shapes, %d lines", seed, res.Moved, res.Rerouted)
		}
		issues, _ := CheckLayout(out)
		bad += len(issues)
		for _, i := range issues {
			t.Logf("seed %d: %s", seed, i.Message)
		}
		hints, _ := CheckReadability(out)
		for _, i := range hints {
			if i.Kind == IssueName {
				names++
				if names < 15 {
					t.Logf("seed %d: %s", seed, i.Message)
				}
			} else {
				cross++
			}
		}
	}
	t.Logf("names %d, crossing lines %d, problems %d, unstable %d", names, cross, bad, unstable)
	if bad > 0 || unstable > 0 || names > 5 || cross > 650 {
		t.Error("the layout is not clean")
	}
}

// drawnAt gives a shape its place.
func drawnAt(id string, r rect) string {
	return fmt.Sprintf(`<bpmndi:BPMNShape bpmnElement=%q id="BPMNShape_%s"><dc:Bounds height="%.0f" width="%.0f" x="%.0f" y="%.0f"/></bpmndi:BPMNShape>`, id, id, r.h, r.w, r.x, r.y)
}

func smallModel(collab, procs, shapes string) string {
	return `<b:definitions xmlns:b="b" xmlns:i="i" xmlns:bpmndi="bd" xmlns:dc="http://www.omg.org/spec/DD/20100524/DC" xmlns:di="http://www.omg.org/spec/DD/20100524/DI" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><b:collaboration id="C">` +
		collab + `</b:collaboration>` + procs + `<bpmndi:BPMNDiagram id="D"><bpmndi:BPMNPlane id="Pl" bpmnElement="C">` + shapes + `</bpmndi:BPMNPlane></bpmndi:BPMNDiagram></b:definitions>`
}

// The main way stays straight, the others are below or above it as drawn, and
// the names of the ways have room.
func TestLayoutMainWay(t *testing.T) {
	const name = "customer is new and has no delivery block"
	procs := `<b:process id="P"><b:startEvent id="s"/><b:exclusiveGateway id="g" name="Which customer is it?"/><b:callActivity id="a1"/><b:callActivity id="a2"/><b:callActivity id="b1"/><b:callActivity id="c1"/><b:exclusiveGateway id="j"/><b:endEvent id="e"/>
<b:sequenceFlow id="f1" sourceRef="s" targetRef="g"/><b:sequenceFlow id="fa" name="` + name + `" sourceRef="g" targetRef="a1"/><b:sequenceFlow id="fa2" sourceRef="a1" targetRef="a2"/><b:sequenceFlow id="fa3" sourceRef="a2" targetRef="j"/>
<b:sequenceFlow id="fb" name="known" sourceRef="g" targetRef="b1"/><b:sequenceFlow id="fb2" sourceRef="b1" targetRef="j"/><b:sequenceFlow id="fc" name="blocked" sourceRef="g" targetRef="c1"/><b:sequenceFlow id="fc2" sourceRef="c1" targetRef="j"/><b:sequenceFlow id="fe" sourceRef="j" targetRef="e"/></b:process>`
	at := func(id string, x, y float64) string { return drawnAt(id, rect{x, y, 100, 60}) }
	event := func(id string, x, y float64) string { return drawnAt(id, rect{x, y, 32, 32}) }
	// b is drawn straight although a is longer; c above, a below
	shapes := event("s", 100, 214) + drawnAt("g", rect{200, 210, 40, 40}) + at("a1", 300, 400) + at("a2", 450, 400) + at("b1", 300, 200) + at("c1", 300, 50) + drawnAt("j", rect{600, 210, 40, 40}) + event("e", 700, 214)
	out, _ := layout(t, smallModel(`<b:participant id="Pool" processRef="P"/>`, procs, shapes), LayoutOptions{})
	d, err := ReadDiagram([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	cy := func(id string) float64 { r := d.Shapes[id]; return r.Y + r.Height/2 }
	for _, id := range []string{"g", "b1", "j", "e"} {
		if cy(id) != cy("s") {
			t.Errorf("%s is not on the main way: %v, start %v", id, cy(id), cy("s"))
		}
	}
	if !(cy("c1") < cy("b1") && cy("b1") < cy("a1")) {
		t.Errorf("the order of the ways changed: %v %v %v", cy("c1"), cy("b1"), cy("a1"))
	}
	if gap := d.Shapes["a1"].X - d.Shapes["g"].X - gatewaySize; gap < nameWidth(name) {
		t.Errorf("the name of a way has no room: %v", gap)
	}
	if hints, _ := CheckReadability([]byte(out)); len(hints) > 0 {
		t.Errorf("hints: %+v", hints)
	}
	// nothing drawn: the longest way is the main one
	out, _ = layout(t, smallModel(`<b:participant id="Pool" processRef="P"/>`, procs, ""), LayoutOptions{})
	d, _ = ReadDiagram([]byte(out))
	if cy("a1") != cy("s") || cy("a2") != cy("s") {
		t.Error("the longest way is not straight")
	}
}

// Processes keep their places: the main one on top although the file names it
// last, two beside each other stay so, each as wide as it needs.
func TestLayoutProcesses(t *testing.T) {
	proc := func(id string, steps int) string {
		s := fmt.Sprintf(`<b:process id=%q><b:startEvent id="s%s"/>`, id, id)
		prev := "s" + id
		for i := range steps {
			next := fmt.Sprintf("t%s%d", id, i)
			s += fmt.Sprintf(`<b:callActivity id=%q/><b:sequenceFlow id="f%s" sourceRef=%q targetRef=%q/>`, next, next, prev, next)
			prev = next
		}
		return s + `</b:process>`
	}
	collab := `<b:participant id="PoolA" processRef="A"/><b:participant id="PoolB" processRef="B"/><b:participant id="PoolM" processRef="M"/><b:participant id="R" name="Receiver"/><b:messageFlow id="MF" name="HTTP" sourceRef="tB1" targetRef="R"/>`
	shapes := drawnAt("PoolM", rect{100, 50, 900, 200}) + drawnAt("PoolB", rect{100, 400, 300, 200}) + drawnAt("PoolA", rect{500, 420, 300, 200})
	out, _ := layout(t, smallModel(collab, proc("A", 2)+proc("B", 2)+proc("M", 6), shapes), LayoutOptions{})
	d, _ := ReadDiagram([]byte(out))
	m, a, b, r := d.Shapes["PoolM"], d.Shapes["PoolA"], d.Shapes["PoolB"], d.Shapes["R"]
	if m.Y >= a.Y || a.Y != b.Y || b.X+b.Width > a.X {
		t.Errorf("places changed: main %+v, a %+v, b %+v", m, a, b)
	}
	if a.Width >= m.Width {
		t.Errorf("the small process is as wide as the main one: %v", a.Width)
	}
	if call := d.Shapes["tB1"]; r.X+r.Width/2 != call.X+call.Width/2 {
		t.Errorf("the receiver %+v is not at its step %+v", r, call)
	}
}

func TestCheckReadability(t *testing.T) {
	procs := `<b:process id="P"><b:callActivity id="a" name="A"/><b:callActivity id="b" name="B"/><b:callActivity id="c" name="C"/><b:callActivity id="d" name="D"/><b:sequenceFlow id="f1" name="much too long for this gap" sourceRef="a" targetRef="b"/><b:sequenceFlow id="f2" sourceRef="c" targetRef="d"/></b:process>`
	edge := func(id string, x1, y1, x2, y2 float64) string {
		return fmt.Sprintf(`<bpmndi:BPMNEdge bpmnElement=%q id="E%s"><di:waypoint x="%.0f" y="%.0f"/><di:waypoint x="%.0f" y="%.0f"/></bpmndi:BPMNEdge>`, id, id, x1, y1, x2, y2)
	}
	at := func(id string, x, y float64) string { return drawnAt(id, rect{x, y, 100, 60}) }
	hints, err := CheckReadability([]byte(smallModel("", procs, at("a", 0, 100)+at("b", 140, 100)+at("c", 70, 0)+at("d", 70, 250)+edge("f1", 50, 130, 190, 130)+edge("f2", 120, 30, 120, 280))))
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, h := range hints {
		kinds[h.Kind]++
	}
	if kinds[IssueName] != 2 || kinds[IssueCross] != 1 { // on both steps
		t.Errorf("hints: %+v", hints)
	}
	if _, err := CheckReadability(nil); err == nil {
		t.Error("an empty file is no model")
	}
}
