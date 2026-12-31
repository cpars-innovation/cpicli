package iflow

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/beevik/etree"
)

// Kinds of CheckReadability.
const (
	IssueName  = "name"  // a line's name lies on a step or another name
	IssueCross = "cross" // two lines cross
)

// CheckReadability lists what makes a diagram hard to read without being
// wrong: names of lines on steps or on other names, and lines that cross. A
// good drawing of a large flow can have some, so CheckLayout leaves them out.
// The size of a name is an estimate, and its place the middle of the longest
// free part of its line.
func CheckReadability(data []byte) ([]LayoutIssue, error) {
	doc := NewDocument()
	if err := doc.ReadFromBytes(data); err != nil {
		return nil, err
	}
	if doc.Root() == nil {
		return nil, errNoModel
	}
	l := newLayouter(LayoutOptions{}, doc)
	title := func(id string) string {
		if el := l.byID[id]; el != nil && strings.TrimSpace(el.SelectAttrValue("name", "")) != "" {
			return fmt.Sprintf("%q", strings.Join(strings.Fields(el.SelectAttrValue("name", "")), " "))
		}
		return id
	}
	type line struct {
		id, src, tgt, name string
		pts                []point
		at                 rect // the name
	}
	type box struct {
		id   string
		r    rect
		name bool
	}
	var lines []*line
	var shapes []rect
	var boxes []box
	walk(doc.Root(), func(el *etree.Element) {
		id := el.SelectAttrValue("id", "")
		if inDiagram(el) || id == "" {
			return
		}
		if r, ok := l.old[id]; ok && el.Tag != "subProcess" && el.SelectAttrValue("processRef", "") == "" && el.Tag != "lane" {
			shapes = append(shapes, r)
			boxes = append(boxes, box{id, r, false})
			if h := nameBelow(el.Tag, el.SelectAttrValue("name", "")); h > 0 {
				w := math.Min(nodeNameW, nameWidth(el.SelectAttrValue("name", "")))
				boxes = append(boxes, box{id, rect{r.cx() - w/2, r.bottom() + 4, w, h}, true})
			}
		}
		if edge := l.edges[id]; edge != nil && (el.Tag == "sequenceFlow" || el.Tag == "messageFlow") {
			if pts := waypoints(edge); len(pts) > 1 {
				name := el.SelectAttrValue("name", "")
				if el.Tag == "messageFlow" {
					name = cmp.Or(adapterOf(el), name)
				}
				lines = append(lines, &line{id: id, src: el.SelectAttrValue("sourceRef", ""), tgt: el.SelectAttrValue("targetRef", ""), name: strings.Join(strings.Fields(name), " "), pts: pts})
			}
		}
	})
	var issues []LayoutIssue
	add := func(kind, id, format string, args ...any) {
		issues = append(issues, LayoutIssue{Kind: kind, Element: id, Message: fmt.Sprintf(format, args...)})
	}
	for _, e := range lines {
		if e.name != "" {
			c, w := namePoint(e.pts, shapes, nameWidth(e.name)), nameWidth(e.name)
			e.at = rect{c.x - w/2, c.y - nameLine/2, w, nameLine}
		}
	}
	for i, e := range lines {
		if e.name != "" {
			for _, b := range boxes {
				if overlaps(e.at, b.r, -1) {
					add(IssueName, e.id, "the name %q of a line lies on %s%s", e.name, map[bool]string{true: "the name of "}[b.name], title(b.id))
				}
			}
			for _, f := range lines[i+1:] {
				if f.name != "" && overlaps(e.at, f.at, -1) {
					add(IssueName, e.id, "the names %q and %q of two lines lie on each other", e.name, f.name)
				}
			}
		}
		for _, f := range lines[i+1:] {
			if ends := []string{f.src, f.tgt}; slices.Contains(ends, e.src) || slices.Contains(ends, e.tgt) || !crosses(e.pts, f.pts) {
				continue // lines of one step may meet
			}
			add(IssueCross, e.id, "the lines %s to %s and %s to %s cross", title(e.src), title(e.tgt), title(f.src), title(f.tgt))
		}
	}
	return issues, nil
}

func adapterOf(el *etree.Element) string {
	ext := child(el, "extensionElements")
	if ext == nil {
		return ""
	}
	for _, p := range ext.ChildElements() {
		if k := child(p, "key"); k != nil && k.Text() == "ComponentType" {
			if v := child(p, "value"); v != nil {
				return v.Text()
			}
		}
	}
	return ""
}

// namePoint is the middle of the longest part of a line outside the shapes;
// a horizontal part that has room for the name goes first. On a line with one
// bend it is the bend, as in SAP's editor.
func namePoint(pts []point, shapes []rect, width float64) point {
	if len(pts) == 3 && (pts[0].x == pts[1].x) != (pts[1].x == pts[2].x) {
		return pts[1]
	}
	free := func(p point) bool {
		return !slices.ContainsFunc(shapes, func(r rect) bool {
			return p.x > r.x-4 && p.x < r.right()+4 && p.y > r.y-4 && p.y < r.bottom()+4
		})
	}
	longest, best := -1.0, point{(pts[0].x + pts[len(pts)-1].x) / 2, (pts[0].y + pts[len(pts)-1].y) / 2}
	for i := 1; i < len(pts); i++ {
		p, q := pts[i-1], pts[i]
		n := math.Max(1, math.Ceil(math.Hypot(q.x-p.x, q.y-p.y)/5))
		var from *point
		for k := 0.0; k <= n; k++ {
			at := point{p.x + (q.x-p.x)*k/n, p.y + (q.y-p.y)*k/n}
			if !free(at) {
				from = nil
				continue
			}
			if from == nil {
				from = &at
			}
			d := math.Hypot(at.x-from.x, at.y-from.y)
			if p.y == q.y && d >= width {
				d += 1e6
			}
			if d > longest {
				longest, best = d, point{(from.x + at.x) / 2, (from.y + at.y) / 2}
			}
		}
	}
	return best
}

// crosses reports whether two lines cross in a point (not whether they touch
// or lie on each other).
func crosses(a, b []point) bool {
	side := func(p, q, r point) float64 { return (q.x-p.x)*(r.y-p.y) - (q.y-p.y)*(r.x-p.x) }
	for i := 1; i < len(a); i++ {
		for j := 1; j < len(b); j++ {
			p, q, r, s := a[i-1], a[i], b[j-1], b[j]
			if side(p, q, r)*side(p, q, s) < -1e-6 && side(r, s, p)*side(r, s, q) < -1e-6 {
				return true
			}
		}
	}
	return false
}
