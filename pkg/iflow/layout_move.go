package iflow

import (
	"bytes"
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/beevik/etree"
)

// ShapeChange gives a shape of the diagram another place or size. A width or
// height of 0 keeps the present one.
type ShapeChange struct {
	ID string  `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	W  float64 `json:"w,omitempty"`
	H  float64 `json:"h,omitempty"`
}

// Smallest sizes a shape can be given.
const (
	minShapeW = 24
	minShapeH = 24
	maxCoord  = 100000
)

// mover changes single shapes of a diagram.
type mover struct {
	*layouter
	box    map[string]string // node -> shape of the subprocess or process around it
	inside map[string][]string
	moved  map[string]bool
}

// MoveShapes changes the place or size of the given shapes and draws their
// lines anew; every other shape and line stays as it is. What a pool or
// subprocess contains moves along with it, and it grows when a shape is moved
// over its border. Only the diagram changes, never the flow.
func MoveShapes(data []byte, changes []ShapeChange) ([]byte, *LayoutResult, error) {
	doc := NewDocument()
	if err := doc.ReadFromBytes(data); err != nil {
		return nil, nil, err
	}
	if doc.Root() == nil {
		return nil, nil, errNoModel
	}
	plane := findFirst(doc.Root(), "BPMNPlane")
	if plane == nil {
		return nil, nil, fmt.Errorf("the model has no diagram (BPMNPlane)")
	}
	m := &mover{layouter: newLayouter(LayoutOptions{}, doc), box: map[string]string{}, inside: map[string][]string{}, moved: map[string]bool{}}
	for id, r := range m.old {
		m.pos[id] = r
	}
	m.contents(doc.Root())
	for _, c := range changes {
		if err := m.change(c); err != nil {
			return nil, nil, err
		}
	}
	for _, c := range changes {
		m.grow(c.ID)
	}
	for id := range m.moved {
		m.placed = append(m.placed, id)
	}
	slices.Sort(m.placed)
	m.lines()
	res := m.write(doc, plane)
	if res.Moved+res.Rerouted+res.Added == 0 {
		return data, res, nil
	}
	var out bytes.Buffer
	if _, err := doc.WriteTo(&out); err != nil {
		return nil, nil, err
	}
	res.Changed = !bytes.Equal(out.Bytes(), data)
	return out.Bytes(), res, nil
}

// CompareDrawings counts the shapes and lines that are drawn differently in two
// drawings of one flow.
func CompareDrawings(before, after []byte) (*LayoutResult, error) {
	var l [2]*layouter
	for i, data := range [][]byte{before, after} {
		doc := NewDocument()
		if err := doc.ReadFromBytes(data); err != nil {
			return nil, err
		}
		if doc.Root() == nil {
			return nil, errNoModel
		}
		l[i] = newLayouter(LayoutOptions{}, doc)
	}
	// the pool of a process that SAP renamed is the same pool, see samePools
	pools := func(data []byte) map[string]string {
		out := map[string]string{}
		if m, err := Parse(data); err == nil {
			for _, p := range m.Participants {
				if p.ProcessRef != "" {
					out[p.ProcessRef] = p.ID
				}
			}
		}
		return out
	}
	now := pools(after)
	for process, id := range pools(before) {
		to := now[process]
		old, drawn := l[0].old[id]
		if _, there := l[1].old[to]; to != id && drawn && there {
			delete(l[0].old, id)
			l[0].old[to] = old
		}
	}
	res := &LayoutResult{}
	for id, r := range l[1].old {
		if old, ok := l[0].old[id]; !ok {
			res.Added++
		} else if old.rounded() != r.rounded() {
			res.Moved++
		}
	}
	for id, e := range l[1].edges {
		pts := waypoints(e)
		for i, p := range pts {
			pts[i] = point{math.Round(p.x), math.Round(p.y)}
		}
		if old := l[0].edges[id]; old == nil {
			res.Added++
		} else if !samePoints(waypoints(old), pts) {
			res.Rerouted++
		}
	}
	for id := range l[0].old {
		if _, ok := l[1].old[id]; !ok {
			res.Removed++
		}
	}
	for id := range l[0].edges {
		if l[1].edges[id] == nil {
			res.Removed++
		}
	}
	res.Changed = res.Moved+res.Rerouted+res.Added+res.Removed > 0
	return res, nil
}

// Drawn is a shape or, with Points, a line of a diagram. ID is the one of the
// drawing (BPMNShape_…, BPMNEdge_…), not of the element it stands for.
type Drawn struct {
	ID     string       `json:"id"`
	X      float64      `json:"x"`
	Y      float64      `json:"y"`
	W      float64      `json:"w"`
	H      float64      `json:"h"`
	Points [][2]float64 `json:"points,omitempty"`
}

// Drawing lists what the diagram of a flow draws, in the order of the file.
func Drawing(data []byte) ([]Drawn, error) {
	doc := NewDocument()
	if err := doc.ReadFromBytes(data); err != nil {
		return nil, err
	}
	if doc.Root() == nil {
		return nil, errNoModel
	}
	out := []Drawn{}
	walk(doc.Root(), func(el *etree.Element) {
		d := Drawn{ID: el.SelectAttrValue("id", "")}
		switch el.Tag {
		case "BPMNShape":
			b := child(el, "Bounds")
			if b == nil {
				return
			}
			d.X, d.Y, d.W, d.H = num(b, "x"), num(b, "y"), num(b, "width"), num(b, "height")
		case "BPMNEdge":
			for _, p := range waypoints(el) {
				d.Points = append(d.Points, [2]float64{p.x, p.y})
			}
		default:
			return
		}
		out = append(out, d)
	})
	return out, nil
}

// contents notes which drawn shapes lie in which pool or subprocess.
func (m *mover) contents(root *etree.Element) {
	pool := map[string]string{}
	for id, el := range m.byID {
		if ref := el.SelectAttrValue("processRef", ""); el.Tag == "participant" && ref != "" {
			pool[ref] = id
		}
	}
	var collect func(el *etree.Element, box string)
	collect = func(el *etree.Element, box string) {
		for _, ch := range el.ChildElements() {
			id := ch.SelectAttrValue("id", "")
			if id == "" || nonNodes[ch.Tag] {
				continue
			}
			if _, drawn := m.pos[id]; drawn && box != "" {
				m.box[id] = box
				m.inside[box] = append(m.inside[box], id)
			}
			if ch.Tag == "subProcess" {
				collect(ch, id)
			}
		}
	}
	for _, el := range root.ChildElements() {
		if el.Tag == "process" {
			collect(el, pool[el.SelectAttrValue("id", "")])
		}
	}
}

func (m *mover) change(c ShapeChange) error {
	old, ok := m.pos[c.ID]
	if !ok {
		return fmt.Errorf("the diagram has no shape %q", c.ID)
	}
	r := rect{c.X, c.Y, cmp.Or(c.W, old.w), cmp.Or(c.H, old.h)}
	for _, v := range []float64{r.x, r.y, r.w, r.h} {
		if math.IsNaN(v) || math.Abs(v) > maxCoord {
			return fmt.Errorf("the place of %q is not possible", c.ID)
		}
	}
	if (c.W != 0 && c.W < minShapeW) || (c.H != 0 && c.H < minShapeH) {
		return fmt.Errorf("%q cannot be smaller than %d × %d", c.ID, minShapeW, minShapeH)
	}
	r = r.rounded()
	m.put(c.ID, r)
	m.shift(c.ID, r.x-old.x, r.y-old.y)
	return nil
}

func (m *mover) put(id string, r rect) {
	m.pos[id] = r
	m.moved[id] = r != m.old[id]
	if !m.moved[id] {
		delete(m.moved, id)
	}
}

// shift moves what lies in a pool or subprocess.
func (m *mover) shift(box string, dx, dy float64) {
	if dx == 0 && dy == 0 {
		return
	}
	for _, id := range m.inside[box] {
		r := m.pos[id]
		m.put(id, rect{r.x + dx, r.y + dy, r.w, r.h})
		m.shift(id, dx, dy)
	}
}

// grow widens what is around a shape, so that the shape lies in it, and a pool
// or subprocess itself, so that its contents still do.
func (m *mover) grow(id string) {
	for _, in := range m.inside[id] {
		m.fit(id, in)
	}
	for box := m.box[id]; box != ""; id, box = box, m.box[box] {
		m.fit(box, id)
	}
}

func (m *mover) fit(box, id string) {
	b, r := m.pos[box], m.pos[id]
	if inside(r, b) {
		return
	}
	const pad = 20
	n := b
	n.x = math.Min(b.x, r.x-pad)
	n.y = math.Min(b.y, r.y-pad)
	n.w = math.Max(b.right(), r.right()+pad) - n.x
	n.h = math.Max(b.bottom(), r.bottom()+pad) - n.y
	m.put(box, n.rounded())
}

// lines draws the lines of moved shapes: a line whose ends moved by the same
// way moves along unless it then runs through a shape, any other gets a new way.
func (m *mover) lines() {
	ids := make([]string, 0, len(m.edges))
	for id := range m.edges {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var again []string
	for _, id := range ids {
		el := m.byID[id]
		if el == nil {
			continue
		}
		s, t := el.SelectAttrValue("sourceRef", ""), el.SelectAttrValue("targetRef", "")
		if !m.moved[s] && !m.moved[t] {
			continue
		}
		ps, okS := m.pos[s]
		pt, okT := m.pos[t]
		if !okS || !okT {
			continue
		}
		a, b := ps.center(), pt.center()
		a0, b0 := m.old[s].center(), m.old[t].center()
		dx, dy := a.x-a0.x, a.y-a0.y
		if pts := waypoints(m.edges[id]); dx == b.x-b0.x && dy == b.y-b0.y && len(pts) > 1 {
			before := hits(pts, m.others(s, t, m.old))
			for i := range pts {
				pts[i] = point{math.Round(pts[i].x + dx), math.Round(pts[i].y + dy)}
			}
			if hits(pts, m.others(s, t, m.pos)) <= before {
				m.route(id, pts)
				continue
			}
		}
		again = append(again, id)
	}
	// the lines that stay are known now; the new ones avoid them and each other
	drawn := map[string][]point{}
	for _, id := range ids {
		if pts, ok := m.routes[id]; ok {
			drawn[id] = pts
		} else if !slices.Contains(again, id) {
			drawn[id] = waypoints(m.edges[id])
		}
	}
	for _, id := range again {
		el := m.byID[id]
		pts := m.way(el.SelectAttrValue("sourceRef", ""), el.SelectAttrValue("targetRef", ""), drawn)
		m.route(id, pts)
		drawn[id] = pts
	}
}

// others are the shapes a line between s and t should not run through: not
// its ends and what is around them.
func (m *mover) others(s, t string, at map[string]rect) []rect {
	skip := map[string]bool{s: true, t: true}
	for _, id := range []string{s, t} {
		for box := m.box[id]; box != ""; box = m.box[box] {
			skip[box] = true
		}
	}
	var others []rect
	for id, r := range at {
		el := m.byID[id]
		if el == nil || skip[id] || (el.Tag == "participant" && el.SelectAttrValue("processRef", "") != "") {
			continue
		}
		others = append(others, r)
	}
	slices.SortFunc(others, func(p, q rect) int {
		return cmp.Or(cmp.Compare(p.x, q.x), cmp.Compare(p.y, q.y), cmp.Compare(p.w, q.w), cmp.Compare(p.h, q.h))
	})
	return others
}

// hits counts the shapes that the parts of a line run through.
func hits(pts []point, shapes []rect) int {
	n := 0
	for i := 1; i < len(pts); i++ {
		for _, r := range shapes {
			if segmentHits(pts[i-1], pts[i], shrink(r, 2)) {
				n++
			}
		}
	}
	return n
}

// way finds a line with right angles between the centres of two shapes: the
// one that runs through the fewest shapes, then crosses the fewest lines, then
// has the fewest bends and is the shortest.
func (m *mover) way(s, t string, drawn map[string][]point) []point {
	from, to := m.pos[s], m.pos[t]
	a, b := from.center(), to.center()
	others := m.others(s, t, m.pos)

	const beside = 15
	between := func(lo1, hi1, lo2, hi2 float64) []float64 {
		if hi1 < lo2 {
			return []float64{math.Round((hi1 + lo2) / 2)}
		}
		if hi2 < lo1 {
			return []float64{math.Round((hi2 + lo1) / 2)}
		}
		return nil
	}
	xs := between(from.x, from.right(), to.x, to.right())
	ys := between(from.y, from.bottom(), to.y, to.bottom())
	near := func(r rect) bool { // only shapes around the two ends matter
		area := rect{math.Min(from.x, to.x), math.Min(from.y, to.y), 0, 0}
		area.w = math.Max(from.right(), to.right()) - area.x
		area.h = math.Max(from.bottom(), to.bottom()) - area.y
		return overlaps(area, r, 20)
	}
	for _, r := range append([]rect{from, to}, others...) {
		if near(r) {
			xs = append(xs, r.x-beside, r.right()+beside)
			ys = append(ys, r.y-beside, r.bottom()+beside)
		}
	}
	ways := [][]point{{a, b}}
	if a.x != b.x && a.y != b.y {
		ways = [][]point{{a, {b.x, a.y}, b}, {a, {a.x, b.y}, b}}
	}
	for _, x := range xs {
		ways = append(ways, []point{a, {x, a.y}, {x, b.y}, b})
	}
	for _, y := range ys {
		ways = append(ways, []point{a, {a.x, y}, {b.x, y}, b})
	}
	var best []point
	least := math.Inf(1)
	for _, w := range ways {
		w = simplify(w)
		if len(w) < 2 {
			w = []point{a, b}
		}
		if c := cost(w, from, to, others, drawn); c < least {
			best, least = w, c
		}
	}
	return best
}

func cost(w []point, from, to rect, others []rect, drawn map[string][]point) float64 {
	c := 1e5 * float64(hits(w, others))
	for i := 1; i < len(w); i++ {
		p, q := w[i-1], w[i]
		c += math.Abs(p.x-q.x) + math.Abs(p.y-q.y)
		// back through its own ends
		if i > 1 && segmentHits(p, q, shrink(from, 2)) {
			c += 1e5
		}
		if i < len(w)-1 && segmentHits(p, q, shrink(to, 2)) {
			c += 1e5
		}
	}
	for _, d := range drawn {
		if crosses(w, d) {
			c += 400
		}
	}
	return c + 60*float64(len(w)-2)
}
