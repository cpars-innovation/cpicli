package iflow

import (
	"bytes"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/beevik/etree"
)

// drawing reads the places and lines of a model.
func drawing(t *testing.T, text []byte) *layouter {
	t.Helper()
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(text); err != nil {
		t.Fatal(err)
	}
	return newLayouter(LayoutOptions{}, doc)
}

func move(t *testing.T, in []byte, changes ...ShapeChange) ([]byte, *LayoutResult) {
	t.Helper()
	out, res, err := MoveShapes(in, changes)
	if err != nil {
		t.Fatal(err)
	}
	if model(string(in)) != model(string(out)) {
		t.Fatal("moving changed the model")
	}
	return out, res
}

// Every step of generated flows is moved a little: only it, what is in and
// around it and its own lines change, and moving it back is no loss.
func TestMoveShapesLarge(t *testing.T) {
	for seed := range uint64(6) {
		in, _, err := Layout([]byte(largeModel(seed, 12)), LayoutOptions{})
		if err != nil {
			t.Fatal(err)
		}
		before := drawing(t, in)
		for id, r := range before.old {
			el := before.byID[id]
			if el == nil || el.Tag == "participant" || el.Tag == "subProcess" {
				continue
			}
			out, res := move(t, in, ShapeChange{ID: id, X: r.x + 13, Y: r.y + 27})
			after := drawing(t, out)
			if c, err := CompareDrawings(in, out); err != nil || *c != *res {
				t.Errorf("seed %d: moving %s says %+v, comparing %+v, %v", seed, id, res, c, err)
			}
			if after.old[id] != (rect{r.x + 13, r.y + 27, r.w, r.h}) || !res.Changed {
				t.Fatalf("seed %d: %s is at %v", seed, id, after.old[id])
			}
			for other, o := range before.old {
				if tag := before.byID[other].Tag; other != id && tag != "participant" && tag != "subProcess" && after.old[other] != o {
					t.Errorf("seed %d: moving %s moved %s", seed, id, other)
				}
			}
			for line, e := range before.edges {
				f := before.byID[line]
				s, g := f.SelectAttrValue("sourceRef", ""), f.SelectAttrValue("targetRef", "")
				pts := waypoints(after.edges[line])
				if s != id && g != id {
					if !samePoints(waypoints(e), pts) && before.byID[s].Tag != "subProcess" && before.byID[g].Tag != "subProcess" {
						t.Errorf("seed %d: moving %s changed the line %s", seed, id, line)
					}
					continue
				}
				if pts[0] != after.old[s].center() || pts[len(pts)-1] != after.old[g].center() {
					t.Errorf("seed %d: the line %s does not follow %s: %v", seed, line, id, pts)
				}
				for i := 1; i < len(pts); i++ {
					if pts[i].x != pts[i-1].x && pts[i].y != pts[i-1].y {
						t.Errorf("seed %d: the line %s is slanted: %v", seed, line, pts)
					}
				}
			}
			if again, _ := move(t, in, ShapeChange{ID: id, X: r.x + 13, Y: r.y + 27}); string(again) != string(out) {
				t.Errorf("seed %d: moving %s twice gives two drawings", seed, id)
			}
			issues, _ := CheckLayout(out)
			for _, i := range issues {
				if i.Kind == IssueOutside {
					t.Errorf("seed %d: moving %s: %s", seed, id, i.Message)
				}
			}
		}
	}
}

func TestMoveShapes(t *testing.T) {
	in, _, err := Layout([]byte(largeModel(3, 14)), LayoutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	d := drawing(t, in)
	m := &mover{layouter: d, box: map[string]string{}, inside: map[string][]string{}}
	for id, r := range d.old {
		d.pos[id] = r
	}
	doc := etree.NewDocument()
	_ = doc.ReadFromBytes(in)
	m.contents(doc.Root())
	var pool, sub, step string
	for id, in := range m.inside {
		if d.byID[id].Tag == "participant" {
			pool = id
		} else if len(in) > 0 {
			sub, step = id, in[0]
		}
	}
	if pool == "" || sub == "" {
		t.Fatal("the model needs a pool and a subprocess")
	}

	t.Run("the contents move along and their lines keep their form", func(t *testing.T) {
		for _, box := range []string{pool, sub} {
			r := d.old[box]
			out, _ := move(t, in, ShapeChange{ID: box, X: r.x + 40, Y: r.y + 30})
			after := drawing(t, out)
			for _, id := range m.inside[box] {
				if o, n := d.old[id], after.old[id]; n.x != o.x+40 || n.y != o.y+30 {
					t.Errorf("%s stayed at %v", id, n)
				}
			}
		}
	})
	t.Run("a step moved over the border widens what is around it", func(t *testing.T) {
		out, _ := move(t, in, ShapeChange{ID: step, X: d.old[sub].right() + 300, Y: d.old[sub].bottom() + 200})
		after := drawing(t, out)
		for id := step; m.box[id] != ""; id = m.box[id] {
			if !inside(after.old[id], after.old[m.box[id]]) {
				t.Errorf("%s lies outside of %s", id, m.box[id])
			}
		}
	})
	t.Run("a new size keeps the contents in it", func(t *testing.T) {
		r := d.old[step]
		out, _ := move(t, in, ShapeChange{ID: step, X: r.x, Y: r.y, W: 180, H: 90})
		if n := drawing(t, out).old[step]; n != (rect{r.x, r.y, 180, 90}) {
			t.Error(n)
		}
		p := d.old[sub]
		out, _ = move(t, in, ShapeChange{ID: sub, X: p.x, Y: p.y, W: 30, H: 30})
		after := drawing(t, out)
		for _, id := range m.inside[sub] {
			if after.old[id] != d.old[id] || !inside(after.old[id], after.old[sub]) {
				t.Errorf("%s at %v in %v", id, after.old[id], after.old[sub])
			}
		}
	})
	t.Run("nothing changes without a change", func(t *testing.T) {
		r := d.old[step]
		out, res := move(t, in, ShapeChange{ID: step, X: r.x, Y: r.y})
		if res.Changed || string(out) != string(in) {
			t.Error(res)
		}
	})
	t.Run("what is not possible is refused", func(t *testing.T) {
		for _, c := range []ShapeChange{{ID: "nothing"}, {ID: step, X: math.NaN()}, {ID: step, X: 1e9}, {ID: step, W: 3}, {ID: step, H: -50}} {
			if _, _, err := MoveShapes(in, []ShapeChange{c}); err == nil {
				t.Errorf("%+v was accepted", c)
			}
		}
	})
}

// A line goes around a step that is in its way.
func TestMoveShapesAround(t *testing.T) {
	in := []byte(smallModel(`<b:participant id="P" processRef="X"/>`,
		`<b:process id="X"><b:callActivity id="A" name="A"/><b:callActivity id="B" name="B"/><b:callActivity id="C" name="C"/><b:sequenceFlow id="f" sourceRef="A" targetRef="C"/></b:process>`,
		drawnAt("P", rect{0, 0, 700, 400})+drawnAt("A", rect{50, 50, 100, 60})+drawnAt("B", rect{250, 200, 100, 60})+drawnAt("C", rect{450, 50, 100, 60})+
			`<bpmndi:BPMNEdge bpmnElement="f" id="BPMNEdge_f"><di:waypoint x="100" xsi:type="dc:Point" y="80"/><di:waypoint x="500" xsi:type="dc:Point" y="80"/></bpmndi:BPMNEdge>`))
	out, _ := move(t, in, ShapeChange{ID: "A", X: 50, Y: 200}, ShapeChange{ID: "C", X: 450, Y: 200})
	if issues, _ := CheckLayout(out); len(issues) > 0 {
		t.Error(issues, waypoints(drawing(t, out).edges["f"]))
	}
}

func TestDrawing(t *testing.T) {
	in, _, err := Layout([]byte(largeModel(1, 4)), LayoutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	all, err := Drawing(in)
	if err != nil {
		t.Fatal(err)
	}
	l := drawing(t, in)
	if len(all) != len(l.old)+len(l.edges) {
		t.Fatalf("%d drawn, want %d shapes and %d lines", len(all), len(l.old), len(l.edges))
	}
	for _, d := range all {
		id, line := strings.CutPrefix(d.ID, "BPMNEdge_")
		if line && len(d.Points) != len(waypoints(l.edges[id])) {
			t.Errorf("%s has %d points", d.ID, len(d.Points))
		}
		if id, shape := strings.CutPrefix(d.ID, "BPMNShape_"); shape && l.old[id] != (rect{d.X, d.Y, d.W, d.H}) {
			t.Errorf("%+v, want %v", d, l.old[id])
		}
	}
	// a line that lost its points, and one that is gone
	edges := regexp.MustCompile(`(?s)<bpmndi:BPMNEdge[^>]*>(.*?)</bpmndi:BPMNEdge>`).FindAllSubmatch(in, 2)
	bare := bytes.Replace(bytes.Replace(in, edges[0][1], nil, 1), edges[1][0], nil, 1)
	if c, err := CompareDrawings(in, bare); err != nil || *c != (LayoutResult{Changed: true, Rerouted: 1, Removed: 1}) {
		t.Errorf("%+v, %v", c, err)
	}
}

func TestCompareDrawingsOfARenamedPool(t *testing.T) {
	b, err := Build(FlowSpec{Start: AdapterSpec{Type: "timer", Settings: map[string]string{"once": "true"}}, Steps: []StepSpec{{Name: "x", Type: "xml-to-json"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// SAP renames the pool on the first save
	old := bytes.ReplaceAll(b.Model, []byte("Participant_Process_1"), []byte("Participant_Process"))
	if bytes.Equal(old, b.Model) {
		t.Fatal("no pool")
	}
	if c, err := CompareDrawings(old, b.Model); err != nil || c.Changed {
		t.Errorf("%+v, %v", c, err)
	}
}
