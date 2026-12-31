package support

import (
	"math"

	"github.com/snowbldr/fluent-sdfx/shape"
	"github.com/snowbldr/fluent-sdfx/solid"
	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	"github.com/snowbldr/sdfx/sdf"
)

// section is one cut across a piece's outline: its low edge at (al, bl) and
// its high edge at (ah, bh). The two a's differ only where an end leans (a
// tine's end follows the part's surface).
type section struct {
	al, bl, ah, bh float64
}

// piece is one closed solid of a support: an outline drawn as sections
// along a, pushed through a thickness. Everything a support is made of (a
// wall, a foot, a tine, a pad strip) is one, so it can be written as exact
// triangles for a mesh or as a solid for a field, from the same numbers.
//
// An upright piece has its outline in (a, z) and its thickness across,
// centred on the line through o at ang. A flat piece has its outline in
// (a, across) and its thickness from z0 to z1.
type piece struct {
	o      v2.Vec  // world XY of a = 0, across = 0
	ang    float64 // radians counter-clockwise from +X: the way a runs
	secs   []section
	flat   bool
	half   float64 // upright: half the thickness across
	z0, z1 float64 // flat: the vertical extent
	bend   []frame // a piece along a bent line: where each section stands, in place of o and ang
	// An upright piece that tilts: it moves across by tilt for every mm of
	// height, from none at height tiltAt. Each level cut of it is as thick as
	// an untilted one's, so it prints with the same bead.
	tilt, tiltAt float64
}

// frame places one section of a bent piece: the point of the piece's middle
// line it stands on, and the way across the piece there. At a corner of the
// line n splits the corner and is as much longer than 1 as keeps the piece
// its thickness on both sides of it, so the two sides meet in a mitre.
type frame struct{ o, n v2.Vec }

// at is a corner of section i in world coordinates: its low or high edge,
// at depth e through the thickness.
func (p piece) at(i int, high bool, e float64) v3.Vec {
	s := p.secs[i]
	a, b := s.al, s.bl
	if high {
		a, b = s.ah, s.bh
	}
	if p.bend == nil {
		return p.world(a, b, e)
	}
	fr := p.bend[i]
	if p.flat {
		return v3.XYZ(fr.o.X+b*fr.n.X, fr.o.Y+b*fr.n.Y, e)
	}
	return v3.XYZ(fr.o.X+e*fr.n.X, fr.o.Y+e*fr.n.Y, b)
}

// world maps a point of the outline (a, b) at depth e through the
// thickness to world coordinates.
func (p piece) world(a, b, e float64) v3.Vec {
	c, s := math.Cos(p.ang), math.Sin(p.ang)
	if p.flat {
		return v3.XYZ(p.o.X+a*c-b*s, p.o.Y+a*s+b*c, e)
	}
	e += p.tilt * (b - p.tiltAt)
	return v3.XYZ(p.o.X+a*c-e*s, p.o.Y+a*s+e*c, b)
}

func (p piece) depth() (float64, float64) {
	if p.flat {
		return p.z0, p.z1
	}
	return -p.half, p.half
}

// tris is the piece as a closed triangle shell, normals outward.
func (p piece) tris() []*sdf.Triangle3 {
	e0, e1 := p.depth()
	var out []*sdf.Triangle3
	tri := func(a, b, c v3.Vec) {
		if a.Sub(b).Cross(c.Sub(b)).Length() < 1e-12 {
			return // a section pinched to a point leaves no face
		}
		t := v3.Triangle3{a, b, c}.SDF()
		out = append(out, &t)
	}
	quad := func(a, b, c, d v3.Vec) { tri(a, b, c); tri(a, c, d) }
	lo := func(i int, e float64) v3.Vec { return p.at(i, false, e) }
	hi := func(i int, e float64) v3.Vec { return p.at(i, true, e) }
	n := len(p.secs)
	for i := 0; i+1 < n; i++ {
		quad(lo(i, e0), lo(i+1, e0), hi(i+1, e0), hi(i, e0)) // one face of the outline
		quad(lo(i, e1), hi(i, e1), hi(i+1, e1), lo(i+1, e1)) // the other
		quad(lo(i, e0), lo(i, e1), lo(i+1, e1), lo(i+1, e0)) // along the low edge
		quad(hi(i, e0), hi(i+1, e0), hi(i+1, e1), hi(i, e1)) // along the high edge
	}
	quad(lo(0, e0), hi(0, e0), hi(0, e1), lo(0, e1))         // first end
	quad(lo(n-1, e0), lo(n-1, e1), hi(n-1, e1), hi(n-1, e0)) // last end
	// The winding above is right for one handedness of (a, b, depth). Turn
	// every face over if the shell came out inside out.
	vol := 0.0
	for _, t := range out {
		vol += t[0].Dot(t[1].Cross(t[2]))
	}
	if vol < 0 {
		for _, t := range out {
			t[1], t[2] = t[2], t[1]
		}
	}
	return out
}

// solid is the piece as a field.
func (p piece) solid() *solid.Solid {
	if p.bend != nil {
		return p.bentSolid()
	}
	var pts []v2.Vec
	add := func(a, b float64) {
		q := v2.XY(a, b)
		if n := len(pts); n > 0 && math.Hypot(pts[n-1].X-a, pts[n-1].Y-b) < 1e-9 {
			return
		}
		pts = append(pts, q)
	}
	for _, s := range p.secs {
		add(s.al, s.bl)
	}
	for i := len(p.secs) - 1; i >= 0; i-- {
		add(p.secs[i].ah, p.secs[i].bh)
	}
	if n := len(pts); n > 1 && math.Hypot(pts[n-1].X-pts[0].X, pts[n-1].Y-pts[0].Y) < 1e-9 {
		pts = pts[:n-1]
	}
	e0, e1 := p.depth()
	if !p.flat && p.tilt != 0 {
		return p.tiltedSolid(pts)
	}
	s := shape.Polygon(pts).Extrude(e1 - e0)
	if p.flat {
		s = s.Translate(v3.Z((e0 + e1) / 2))
	} else {
		s = s.RotateX(90)
	}
	return s.RotateZ(p.ang * 180 / math.Pi).Translate(v3.XYZ(p.o.X, p.o.Y, 0))
}

// tiltedSolid is a tilted upright piece as a field: its outline pushed
// through far enough across to hold the whole tilt, cut to the slab between
// the piece's two faces.
func (p piece) tiltedSolid(outline []v2.Vec) *solid.Solid {
	a0, a1, b0, b1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, q := range outline {
		a0, a1, b0, b1 = math.Min(a0, q.X), math.Max(a1, q.X), math.Min(b0, q.Y), math.Max(b1, q.Y)
	}
	reach := math.Abs(p.tilt)*math.Max(math.Abs(b0-p.tiltAt), math.Abs(b1-p.tiltAt)) + p.half + 1
	th := math.Atan(p.tilt)
	bc := (b0 + b1) / 2
	slab := solid.Box(v3.XYZ(a1-a0+2, 2*p.half*math.Cos(th), 2*(b1-b0+reach)), 0).
		RotateX(-th * 180 / math.Pi).
		Translate(v3.XYZ((a0+a1)/2, p.tilt*(bc-p.tiltAt), bc))
	s := shape.Polygon(outline).Extrude(2 * reach).RotateX(90).Intersect(slab)
	return s.RotateZ(p.ang * 180 / math.Pi).Translate(v3.XYZ(p.o.X, p.o.Y, 0))
}

// bentSolid is a bent piece as a field. A flat one is its plan outline
// pushed up. An upright one is built a stretch at a time: the stretch's plan
// outline, mitred ends and all, cut to the stretch's outline in height.
func (p piece) bentSolid() *solid.Solid {
	plan := func(pts []v3.Vec, z0, z1 float64) *solid.Solid {
		var flat []v2.Vec
		for _, q := range pts {
			if n := len(flat); n > 0 && math.Hypot(flat[n-1].X-q.X, flat[n-1].Y-q.Y) < 1e-9 {
				continue
			}
			flat = append(flat, v2.XY(q.X, q.Y))
		}
		return shape.Polygon(flat).Extrude(z1 - z0).Translate(v3.Z((z0 + z1) / 2))
	}
	n := len(p.secs)
	if p.flat {
		var pts []v3.Vec
		for i := 0; i < n; i++ {
			pts = append(pts, p.at(i, false, 0))
		}
		for i := n - 1; i >= 0; i-- {
			pts = append(pts, p.at(i, true, 0))
		}
		return plan(pts, p.z0, p.z1)
	}
	var out []*solid.Solid
	for i := 0; i+1 < n; i++ {
		// A run of sections all the same height is one outline pushed up.
		j := i
		for j+1 < n && p.secs[j+1].bl == p.secs[i].bl && p.secs[j+1].bh == p.secs[i].bh {
			j++
		}
		if j > i {
			var pts []v3.Vec
			for k := i; k <= j; k++ {
				pts = append(pts, p.at(k, false, -p.half))
			}
			for k := j; k >= i; k-- {
				pts = append(pts, p.at(k, false, p.half))
			}
			out = append(out, plan(pts, p.secs[i].bl, p.secs[i].bh))
			i = j - 1
			continue
		}
		a, b := p.bend[i].o, p.bend[i+1].o
		l := math.Hypot(b.X-a.X, b.Y-a.Y)
		if l < 1e-9 {
			continue
		}
		s, t := p.secs[i], p.secs[i+1]
		z0, z1 := math.Min(s.bl, t.bl), math.Max(s.bh, t.bh)
		// The height outline is run on past both ends at its own slope, far
		// enough to cover the mitres, and the plan outline cuts it back. At
		// the outside of a mitre this is the slope times a fraction of the
		// thickness off the mesh's height: far less than a layer.
		ext := 2 * p.half
		lerp := func(k float64) section {
			return section{k * l, s.bl + k*(t.bl-s.bl), k * l, s.bh + k*(t.bh-s.bh)}
		}
		high := piece{o: a, ang: math.Atan2(b.Y-a.Y, b.X-a.X), half: 3 * p.half,
			secs: []section{lerp(-ext / l), lerp(1 + ext/l)}}
		quad := []v3.Vec{p.at(i, false, -p.half), p.at(i+1, false, -p.half), p.at(i+1, false, p.half), p.at(i, false, p.half)}
		out = append(out, plan(quad, z0-1, z1+1).Intersect(high.solid()))
	}
	return solid.UnionAll(out...)
}

func solidOf(pieces []piece) *solid.Solid {
	if len(pieces) == 0 {
		return nil
	}
	solids := make([]*solid.Solid, len(pieces))
	for i, p := range pieces {
		solids[i] = p.solid()
	}
	return solid.UnionAll(solids...)
}

func trisOf(pieces []piece) []*sdf.Triangle3 {
	var out []*sdf.Triangle3
	for _, p := range pieces {
		out = append(out, p.tris()...)
	}
	return out
}

// thinSections drops the sections whose low and high edges both lie within
// simplifyMM of the straight line between their kept neighbours.
func thinSections(secs []section) []section {
	if len(secs) < 3 {
		return secs
	}
	keep := make([]bool, len(secs))
	keep[0], keep[len(secs)-1] = true, true
	var mark func(i, j int)
	mark = func(i, j int) {
		if j-i < 2 {
			return
		}
		worst, at := 0.0, 0
		for k := i + 1; k < j; k++ {
			d := math.Max(
				offLine(secs[i].al, secs[i].bl, secs[j].al, secs[j].bl, secs[k].al, secs[k].bl),
				offLine(secs[i].ah, secs[i].bh, secs[j].ah, secs[j].bh, secs[k].ah, secs[k].bh))
			if d > worst {
				worst, at = d, k
			}
		}
		if worst > simplifyMM {
			keep[at] = true
			mark(i, at)
			mark(at, j)
		}
	}
	mark(0, len(secs)-1)
	var out []section
	for i, s := range secs {
		if keep[i] {
			out = append(out, s)
		}
	}
	return out
}

// offLine is the distance from (px, py) to the line through (ax, ay) and
// (bx, by).
func offLine(ax, ay, bx, by, px, py float64) float64 {
	dx, dy := bx-ax, by-ay
	l := math.Hypot(dx, dy)
	if l == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	return math.Abs((px-ax)*dy-(py-ay)*dx) / l
}
