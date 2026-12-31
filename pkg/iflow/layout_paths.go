package iflow

import (
	"math"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// Room a name needs. The Web UI draws names in a font of 11 px; the width is
// an estimate, as no font is at hand here.
const (
	charW      = 6
	nameLine   = 14
	maxNameW   = 240 // of the way after a router
	nodeNameW  = 96  // the name below an event or gateway wraps at this width
	wayPad     = 34  // around the name of a way: its bend, the arrow
	bendOffset = 14  // of a bend from the column of a router
)

func nameWidth(s string) float64 {
	return float64(utf8.RuneCountInString(strings.Join(strings.Fields(s), " "))) * charW
}

// nameBelow is the height of the name below an event or gateway.
func nameBelow(tag, name string) float64 {
	if !strings.HasSuffix(tag, "Event") && !strings.HasSuffix(tag, "Gateway") || strings.TrimSpace(name) == "" {
		return 0
	}
	return nameLine * math.Min(2, math.Ceil(nameWidth(name)/nodeNameW))
}

// lpath is a run of nodes, one per layer, that is drawn as a straight line.
type lpath struct {
	nodes []*lnode
	y     float64
	seq   int
}

func (p *lpath) first() int { return p.nodes[0].layer }
func (p *lpath) last() int  { return p.nodes[len(p.nodes)-1].layer }

// above compares two paths by the heights of their nodes in the layers both
// have; common is false when there is none.
func (p *lpath) above(q *lpath) (above, common bool) {
	from, to := max(p.first(), q.first()), min(p.last(), q.last())
	if from > to {
		return false, false
	}
	d := 0.0
	for l := from; l <= to; l++ {
		d += p.nodes[l-p.first()].key - q.nodes[l-q.first()].key
	}
	if math.Abs(d) > 0.01 {
		return d < 0, true
	}
	return less(p.nodes[from-p.first()], q.nodes[from-q.first()]), true
}

// paths splits a block into straight lines. The first is the main way: at a
// router it follows the way that is drawn straight now, else the longest.
// The others branch off from it.
func (b *lblock) paths(tidy bool) []*lpath {
	type hop struct {
		to       *lnode
		reversed bool
	}
	out := map[*lnode][]hop{}
	for _, c := range b.chains {
		for i := 1; i < len(c.nodes); i++ {
			// inside a chain there is only one way on
			out[c.nodes[i-1]] = append(out[c.nodes[i-1]], hop{c.nodes[i], c.reversed && i == 1 && len(c.nodes) > 1})
		}
	}
	length := map[*lnode]int{}
	for _, layer := range slices.Backward(b.layers) {
		for _, n := range layer {
			for _, h := range out[n] {
				if !h.reversed {
					length[n] = max(length[n], length[h.to])
				}
			}
			if !n.dummy {
				length[n]++
			}
		}
	}
	taken := map[*lnode]bool{}
	var list []*lpath
	follow := func(n *lnode) {
		p := &lpath{seq: len(list)}
		for n != nil {
			taken[n] = true
			p.nodes = append(p.nodes, n)
			var next *lnode
			straight := func(m *lnode) bool { return tidy && n.drawn() && m.drawn() && math.Abs(m.key-n.key) < 3 }
			for _, h := range out[n] {
				switch {
				case h.reversed || taken[h.to]:
				case next == nil, straight(h.to) != straight(next) && straight(h.to),
					straight(h.to) == straight(next) && length[h.to] > length[next]:
					next = h.to
				}
			}
			n = next
		}
		list = append(list, p)
	}
	var start *lnode
	for _, layer := range b.layers {
		for _, n := range layer {
			if n.dummy || len(n.preds) > 0 {
				continue
			}
			event := n.tag == "startEvent"
			if start == nil || event && start.tag != "startEvent" || event == (start.tag == "startEvent") && length[n] > length[start] {
				start = n
			}
		}
	}
	if start != nil {
		follow(start)
	}
	for _, layer := range b.layers {
		for _, n := range layer {
			if !taken[n] {
				follow(n)
			}
		}
	}
	return list
}

func (n *lnode) drawn() bool { return n.dummy || n.old != nil }

// rank orders the paths from top to bottom so that two paths side by side
// stay in the order they have now. Where that is impossible (they cross) the
// path with the fewest others above it goes first.
func rank(list []*lpath) []*lpath {
	n := len(list)
	over := make([][]bool, n) // over[i][j]: i is above j
	blockers := make([]int, n)
	for i := range over {
		over[i] = make([]bool, n)
	}
	for i := range list {
		for j := i + 1; j < n; j++ {
			if above, common := list[i].above(list[j]); common {
				over[i][j], over[j][i] = above, !above
				if above {
					blockers[j]++
				} else {
					blockers[i]++
				}
			}
		}
	}
	done := make([]bool, n)
	out := make([]*lpath, 0, n)
	for range list {
		best := -1
		for i := range list {
			if !done[i] && (best < 0 || blockers[i] < blockers[best]) {
				best = i
			}
		}
		done[best] = true
		out = append(out, list[best])
		for j := range list {
			if over[best][j] {
				blockers[j]--
			}
		}
	}
	return out
}

// heights draws the main way as a straight line and moves the other paths as
// close to it as the shapes and names between them allow.
func (l *layouter) heights(b *lblock) {
	list := b.paths(l.o.Mode == LayoutTidy)
	if len(list) == 0 {
		return
	}
	main := list[0]
	ranked := rank(list)
	of, place := map[*lnode]*lpath{}, map[*lpath]int{}
	for i, p := range ranked {
		place[p] = i
		for _, n := range p.nodes {
			of[n] = p
		}
	}
	for _, layer := range b.layers {
		sort.SliceStable(layer, func(i, j int) bool { return place[of[layer[i]]] < place[of[layer[j]]] })
		renumber(layer)
	}
	sep := func(a, c *lnode) float64 {
		gap := l.o.VGap
		if a.dummy || c.dummy {
			gap /= 2
		}
		return (a.h+c.h)/2 + gap + a.below
	}
	// the path a path without neighbours belongs to
	beside := func(p *lpath) float64 {
		for _, n := range p.nodes {
			for _, m := range append(slices.Clone(n.preds), n.succs...) {
				if q := of[m]; q != p {
					return q.y
				}
			}
		}
		return 0
	}
	m := place[main]
	for i := m + 1; i < len(ranked); i++ {
		p := ranked[i]
		y, held := math.Inf(-1), false
		for _, n := range p.nodes {
			if n.order == 0 {
				continue
			}
			if up := b.layers[n.layer][n.order-1]; place[of[up]] >= m { // the others are placed later, above this one
				y, held = math.Max(y, of[up].y+sep(up, n)), true
			}
		}
		if !held {
			y = beside(p)
		}
		p.y = y
	}
	for i := m - 1; i >= 0; i-- {
		p := ranked[i]
		y := math.Inf(1)
		for _, n := range p.nodes {
			if layer := b.layers[n.layer]; n.order+1 < len(layer) {
				down := layer[n.order+1]
				y = math.Min(y, of[down].y-sep(n, down))
			}
		}
		if math.IsInf(y, 1) {
			y = beside(p)
		}
		p.y = y
	}
	for n, p := range of {
		n.y = p.y
	}
}

// oldKeys gives the dummies of a line the height it has now where it passes
// their column.
func (l *layouter) oldKeys(b *lblock) {
	columns := make([]float64, len(b.layers))
	for i, layer := range b.layers {
		sum, count := 0.0, 0
		for _, n := range layer {
			if n.old != nil {
				sum, count = sum+n.old.cx(), count+1
			}
		}
		columns[i] = math.NaN()
		if count > 0 {
			columns[i] = sum / float64(count)
		}
	}
	for _, c := range b.chains {
		first, last := c.nodes[0], c.nodes[len(c.nodes)-1]
		var pts []point
		if e := l.edges[c.flow]; e != nil {
			pts = waypoints(e)
		}
		for i, n := range c.nodes[1 : len(c.nodes)-1] {
			f := float64(i+1) / float64(len(c.nodes)-1)
			n.key = first.key + (last.key-first.key)*f
			if y, ok := heightAt(pts, columns[n.layer]); ok {
				n.key = y
			}
		}
	}
}

// heightAt is where a line passes x (false: nowhere).
func heightAt(pts []point, x float64) (float64, bool) {
	for i := 1; i < len(pts); i++ {
		p, q := pts[i-1], pts[i]
		if p.x == q.x || x < math.Min(p.x, q.x) || x > math.Max(p.x, q.x) || math.IsNaN(x) {
			continue
		}
		return p.y + (q.y-p.y)*(x-p.x)/(q.x-p.x), true
	}
	return 0, false
}
