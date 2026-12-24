// Package support builds print supports for a part: fins, thin upright
// walls that stand under an overhang a small gap away from it, tied to the
// part by a few tines so the wall snaps off and leaves only pin marks.
//
// A fin costs one or two extrusion widths of plastic per run, which is what
// makes it worth tilting a part so its layer lines do not line up with the
// load, the orientation slicer supports usually make too expensive.
//
// The part is supported AS IS, like validate.Overhangs audits it: its
// minimum Z is the build plate and +Z is the layer direction. Rotate it into
// the print frame first.
//
//	part := bracket.RotateY(35).ZeroZ()
//	support.SaveSTL(part, "bracket.stl", 8, support.FinOptions{})
package support

import (
	"fmt"
	"math"
	"runtime"
	"sync"

	"github.com/snowbldr/fluent-sdfx/shape"
	"github.com/snowbldr/fluent-sdfx/solid"
	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

const (
	defaultMaxDeg     = 45.0
	defaultBedTol     = 0.5
	defaultSpacing    = 5.0
	defaultThickness  = 0.8
	defaultGap        = 0.2
	defaultTineWidth  = 0.6
	defaultTinePitch  = 5.0
	defaultFoot       = 1.6
	defaultResolution = 0.5

	angleTol   = 0.5  // degrees a face may exceed MaxDeg before it counts, so a face built exactly at the threshold does not flicker
	footHeight = 0.6  // mm, three 0.2 mm layers
	minHeight  = 0.2  // mm of fin wall below which a fin is not worth printing
	tineBite   = 0.3  // mm a tine reaches down into its fin wall
	tinePoke   = 0.05 // mm a tine reaches past the part's surface, so the two overlap instead of meeting flush
	simplifyMM = 0.01 // mm a fin's outline may move when its points are thinned
	edgeTol    = 1e-4 // mm slack when comparing heights
)

// FinOptions controls fin generation. Every zero field takes its documented
// default. Lengths are millimetres, angles degrees.
type FinOptions struct {
	// MaxDeg is the overhang a face may have before it gets a fin, in the
	// slicer's convention: 0 is a vertical wall, 90 a flat ceiling (default
	// 45). A face must exceed it by half a degree to count.
	MaxDeg float64
	// BedTol is the height above the plate within which an overhang is a
	// first-layer feature and gets no fin (default 0.5; negative disables).
	BedTol float64
	// Spacing is the widest stretch of overhang left between two fins, the
	// distance the printer must bridge (default 5). No overhang is further
	// than half of it from a fin.
	Spacing float64
	// Direction is the way fins run, in degrees counter-clockwise from +X
	// seen from above (default 0, along X). Run them down the slope of a
	// tilted face and each fin is a simple wedge.
	Direction float64
	// Thickness is the fin wall's thickness (default 0.8, two passes of a
	// 0.4 mm nozzle).
	Thickness float64
	// Gap is the air left between a fin and the part (default 0.2, one
	// layer). Only tines cross it.
	Gap float64
	// TineWidth is the side of the square tine that crosses the gap and
	// fuses into the part (default 0.6; never wider than Thickness).
	TineWidth float64
	// TinePitch is the distance between tines along a fin (default 5). Every
	// fin gets at least one. Negative means no tines: the fin stands free.
	TinePitch float64
	// Foot is how far a flange 0.6 mm tall reaches out each side of a fin
	// where it stands on the plate, so a tall fin does not tip (default
	// 1.6; negative means no foot).
	Foot float64
	// Resolution is the step at which the part is sampled, across the plate
	// and along each fin (default 0.5). An overhang smaller than this can be
	// missed.
	Resolution float64
}

func (o FinOptions) resolved() FinOptions {
	def := func(v *float64, d float64) {
		if *v == 0 {
			*v = d
		}
	}
	def(&o.MaxDeg, defaultMaxDeg)
	def(&o.BedTol, defaultBedTol)
	def(&o.Spacing, defaultSpacing)
	def(&o.Thickness, defaultThickness)
	def(&o.Gap, defaultGap)
	def(&o.TineWidth, defaultTineWidth)
	def(&o.TinePitch, defaultTinePitch)
	def(&o.Foot, defaultFoot)
	def(&o.Resolution, defaultResolution)
	for name, v := range map[string]float64{"MaxDeg": o.MaxDeg, "Spacing": o.Spacing, "Thickness": o.Thickness,
		"Gap": o.Gap, "TineWidth": o.TineWidth, "Resolution": o.Resolution} {
		if v < 0 {
			panic(fmt.Sprintf("support.FinOptions: %s must be positive, got %v", name, v))
		}
	}
	o.TineWidth = math.Min(o.TineWidth, o.Thickness)
	return o
}

// Fins returns the fins that support part, as one solid separate from it,
// or nil when nothing overhangs past the threshold. Print the two together
// (SaveSTL), or keep the fins as their own object in the slicer.
func Fins(part *solid.Solid, o FinOptions) *solid.Solid {
	o = o.resolved()
	return build(fieldColumn(part, o.Resolution/5), part.Bounds().Box, o)
}

// WithFins returns part with its fins added, or part itself when it needs
// none. The gap between fin and part only survives a render whose cells are
// smaller than half the gap; at a coarser density use SaveSTL, which keeps
// the fins a separate shell.
func WithFins(part *solid.Solid, o FinOptions) *solid.Solid {
	fins := Fins(part, o)
	if fins == nil {
		return part
	}
	return part.Union(fins)
}

// gapUnder is the air under one overhanging face on a vertical line: from
// the plate or the material below, up to the face.
type gapUnder struct {
	floor, top, nz float64
}

// finder turns columns into fins.
type finder struct {
	col      column
	o        FinOptions
	bed      float64
	cos, sin float64 // of Direction: u runs along the fins, v across them
}

func (f *finder) xy(u, v float64) (float64, float64) {
	return u*f.cos - v*f.sin, u*f.sin + v*f.cos
}

// needs lists the overhangs on one vertical line that want a fin.
func (f *finder) needs(spans []span) []gapUnder {
	var out []gapUnder
	for i, s := range spans {
		if f.o.BedTol > 0 && s.lo <= f.bed+f.o.BedTol {
			continue
		}
		deg := math.Asin(math.Min(1, math.Max(0, -s.nz))) * 180 / math.Pi
		if deg <= f.o.MaxDeg+angleTol {
			continue
		}
		floor := f.bed
		if i > 0 {
			floor = spans[i-1].hi
		}
		out = append(out, gapUnder{floor, s.lo, s.nz})
	}
	return out
}

// rib is the fin wall's extent at one station along a fin.
type rib struct {
	u        float64
	bot, top float64 // the wall, clear of the part by Gap at both ends
	surf     float64 // the overhanging face above
	onBed    bool
}

// standoff is the vertical drop that leaves Gap measured square to a face.
func (f *finder) standoff(nz float64) float64 {
	return f.o.Gap / math.Max(math.Abs(nz), 1.0/3)
}

// station finds the ribs at (u, v): one per overhang above the fin's centre
// line, trimmed so the wall's full thickness clears the part on both sides.
func (f *finder) station(u, v float64) []rib {
	x, y := f.xy(u, v)
	gaps := f.needs(f.col(x, y))
	if len(gaps) == 0 {
		return nil
	}
	side := f.o.Thickness/2 + f.o.Gap
	xa, ya := f.xy(u, v-side)
	xb, yb := f.xy(u, v+side)
	sides := [2][]span{f.col(xa, ya), f.col(xb, yb)}
	var out []rib
	for _, g := range gaps {
		r := rib{u: u, bot: g.floor, top: g.top - f.standoff(g.nz), surf: g.top, onBed: g.floor <= f.bed+edgeTol}
		if !r.onBed {
			r.bot += f.o.Gap
		}
		ok := true
		for _, spans := range sides {
			for _, s := range spans {
				if s.hi <= g.floor+edgeTol || s.lo >= g.top-edgeTol {
					continue
				}
				switch {
				case s.lo > g.floor+edgeTol:
					// The face comes lower beside the centre line. A wall
					// that would stop well short of its own face is no
					// support: leave this station out.
					if g.top-s.lo > 2*side {
						ok = false
					}
					r.top = math.Min(r.top, s.lo-f.standoff(s.nz))
				case s.hi >= g.top-edgeTol:
					ok = false // solid beside the centre line the whole way up
				default:
					r.bot, r.onBed = math.Max(r.bot, s.hi+f.o.Gap), false
				}
			}
		}
		if ok && r.top-r.bot >= minHeight {
			out = append(out, r)
		}
	}
	return out
}

func overlaps(a, b rib) bool { return a.bot < b.surf && b.bot < a.surf }

// match returns the rib at (u, v) that continues r, if there is one.
func (f *finder) match(u, v float64, r rib) (rib, bool) {
	for _, c := range f.station(u, v) {
		if overlaps(c, r) {
			return c, true
		}
	}
	return rib{}, false
}

// edge looks between a station with a rib (at uIn) and its neighbour
// without one (at uOut) for where the overhang really ends, and returns the
// rib a Gap short of it, or false when that is no further out than uIn.
func (f *finder) edge(uIn, uOut, v float64, r rib) (rib, bool) {
	in, out, last := uIn, uOut, r
	for i := 0; i < 8; i++ {
		m := (in + out) / 2
		if c, ok := f.match(m, v, last); ok {
			in, last = m, c
		} else {
			out = m
		}
	}
	dir := 1.0
	if uOut < uIn {
		dir = -1
	}
	u := in - dir*f.o.Gap
	if (u-uIn)*dir <= 1e-6 {
		return rib{}, false
	}
	// Read the rib where the fin will actually end, not at the edge: on a
	// sloping face the two differ by the slope times the gap.
	return f.match(u, v, last)
}

// build lays fins under every overhang col reports inside bounds.
func build(col column, bounds v3.Box, o FinOptions) *solid.Solid {
	rad := o.Direction * math.Pi / 180
	f := &finder{col: col, o: o, bed: bounds.Min.Z, cos: math.Cos(rad), sin: math.Sin(rad)}
	h := o.Resolution

	// The part's footprint in fin coordinates.
	u0, v0 := math.Inf(1), math.Inf(1)
	u1, v1 := math.Inf(-1), math.Inf(-1)
	for _, c := range [][2]float64{{bounds.Min.X, bounds.Min.Y}, {bounds.Max.X, bounds.Min.Y}, {bounds.Min.X, bounds.Max.Y}, {bounds.Max.X, bounds.Max.Y}} {
		u, v := c[0]*f.cos+c[1]*f.sin, -c[0]*f.sin+c[1]*f.cos
		u0, u1 = math.Min(u0, u), math.Max(u1, u)
		v0, v1 = math.Min(v0, v), math.Max(v1, v)
	}
	nu, nv := int(math.Ceil((u1-u0)/h)), int(math.Ceil((v1-v0)/h))
	if nu < 1 || nv < 1 {
		return nil
	}
	uAt := func(i int) float64 { return u0 + (float64(i)+0.5)*h }

	// Which cells of the plate have an overhang above them.
	need := make([]bool, nu*nv)
	parallel(nv, func(j int) {
		v := v0 + (float64(j)+0.5)*h
		for i := 0; i < nu; i++ {
			x, y := f.xy(uAt(i), v)
			need[j*nu+i] = len(f.needs(col(x, y))) > 0
		}
	})

	// A tine fused into the part reads as solid, not as overhang. Close
	// holes that small along the fin direction, so a part that already has
	// its fins shows the same patches as before and gets the same lines,
	// which then find nothing left to support.
	hole := int(math.Ceil(o.TineWidth/h)) + 1
	for j := 0; j < nv; j++ {
		row := need[j*nu : (j+1)*nu]
		last := -1
		for i, on := range row {
			if !on {
				continue
			}
			if last >= 0 && i-last-1 <= hole {
				for k := last + 1; k < i; k++ {
					row[k] = true
				}
			}
			last = i
		}
	}

	var runs []finRun
	for _, l := range layFins(need, nu, nv, h, o.Spacing) {
		v := v0 + l.v
		for i := l.i0; i <= l.i1; {
			if !l.on[i-l.i0] {
				i++
				continue
			}
			j := i
			for j < l.i1 && l.on[j+1-l.i0] {
				j++
			}
			us := make([]float64, 0, j-i+1)
			for k := i; k <= j; k++ {
				us = append(us, uAt(k))
			}
			runs = append(runs, f.runsAlong(us, v, h)...)
			i = j + 1
		}
	}

	var pieces []*solid.Solid
	for _, r := range runs {
		pieces = append(pieces, f.pieces(r)...)
	}
	if len(pieces) == 0 {
		return nil
	}
	return solid.UnionAll(pieces...).RotateZ(o.Direction)
}

// finLine is one straight fin position: a height v across the plate and the
// cells along it that the fin is there to support.
type finLine struct {
	v      float64 // offset from the footprint's low edge
	i0, i1 int
	on     []bool // on[i-i0]: cell i belongs to this fin
}

// layFins places fin lines so that no overhang cell is more than
// spacing/2 across from a fin with overhang all the way between them. Each
// connected patch of overhang gets the fewest evenly spread lines that do
// it; cells a patch's lines do not reach (the arms of a C) are patches in
// their own right on the next pass. A connected patch has a cell in every
// row it spans, so each line covers at least one cell and the passes end.
func layFins(need []bool, nu, nv int, h, spacing float64) []finLine {
	left := append([]bool(nil), need...)
	label := make([]int32, nu*nv)
	reach := int(math.Floor((spacing/2 + h) / h))
	var lines []finLine
	for {
		for i := range label {
			label[i] = 0
		}
		type patch struct{ i0, i1, j0, j1 int }
		var patches []patch
		var stack []int
		for start, on := range left {
			if !on || label[start] != 0 {
				continue
			}
			id := int32(len(patches) + 1)
			p := patch{nu, -1, nv, -1}
			label[start] = id
			stack = append(stack[:0], start)
			for len(stack) > 0 {
				c := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				i, j := c%nu, c/nu
				p.i0, p.i1 = min(p.i0, i), max(p.i1, i)
				p.j0, p.j1 = min(p.j0, j), max(p.j1, j)
				for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					ni, nj := i+d[0], j+d[1]
					if ni < 0 || nj < 0 || ni >= nu || nj >= nv {
						continue
					}
					if n := nj*nu + ni; left[n] && label[n] == 0 {
						label[n] = id
						stack = append(stack, n)
					}
				}
			}
			patches = append(patches, p)
		}
		if len(patches) == 0 {
			return lines
		}
		for pi, p := range patches {
			id := int32(pi + 1)
			width := float64(p.j1-p.j0+1) * h
			n := int(math.Ceil(width/spacing - 1e-9))
			for k := 0; k < n; k++ {
				off := float64(p.j0)*h + (float64(k)+0.5)*width/float64(n)
				j := clampInt(int(off/h), p.j0, p.j1)
				l := finLine{v: off, i0: p.i0, i1: p.i1, on: make([]bool, p.i1-p.i0+1)}
				for i := p.i0; i <= p.i1; i++ {
					if label[j*nu+i] != id {
						continue
					}
					l.on[i-p.i0] = true
					// Cover across the fin while the overhang is unbroken.
					for _, step := range [2]int{1, -1} {
						for d := 0; d <= reach; d++ {
							c := (j+d*step)*nu + i
							if j+d*step < 0 || j+d*step >= nv || !need[c] {
								break
							}
							left[c] = false
						}
					}
				}
				lines = append(lines, l)
			}
		}
	}
}

// finRun is one fin: ribs at increasing u along a line at v.
type finRun struct {
	v    float64
	ribs []rib
}

// runsAlong chains the ribs found at consecutive stations into fins, and
// stretches each fin's ends out to where its overhang really stops.
func (f *finder) runsAlong(us []float64, v, h float64) []finRun {
	var open, done []finRun
	closeRun := func(r finRun) {
		first, last := r.ribs[0], r.ribs[len(r.ribs)-1]
		if e, ok := f.edge(first.u, first.u-h, v, first); ok {
			r.ribs = append([]rib{e}, r.ribs...)
		}
		if e, ok := f.edge(last.u, last.u+h, v, last); ok {
			r.ribs = append(r.ribs, e)
		}
		if r.ribs[len(r.ribs)-1].u-r.ribs[0].u >= f.o.Thickness/2 {
			done = append(done, r)
		}
	}
	for _, u := range us {
		ribs := f.station(u, v)
		used := make([]bool, len(ribs))
		var next []finRun
		for _, r := range open {
			joined := false
			for k, c := range ribs {
				if !used[k] && overlaps(c, r.ribs[len(r.ribs)-1]) {
					used[k], joined = true, true
					r.ribs = append(r.ribs, c)
					next = append(next, r)
					break
				}
			}
			if !joined {
				closeRun(r)
			}
		}
		for k, c := range ribs {
			if !used[k] {
				next = append(next, finRun{v: v, ribs: []rib{c}})
			}
		}
		open = next
	}
	for _, r := range open {
		closeRun(r)
	}
	return done
}

// pieces builds one fin's solids in fin coordinates (x along the fin, y
// across it): the wall, its tines and its foot.
func (f *finder) pieces(r finRun) []*solid.Solid {
	o := f.o
	n := len(r.ribs)
	ua, ub := r.ribs[0].u, r.ribs[n-1].u

	bot := make([]v2.Vec, n)
	top := make([]v2.Vec, n)
	for i, b := range r.ribs {
		bot[i], top[i] = v2.XY(b.u, b.bot), v2.XY(b.u, b.top)
	}
	outline := thin(bot)
	t := thin(top)
	for i := len(t) - 1; i >= 0; i-- {
		outline = append(outline, t[i])
	}
	out := []*solid.Solid{f.slab(outline, o.Thickness, r.v)}

	if o.TinePitch > 0 {
		count := max(1, int(math.Round((ub-ua)/o.TinePitch)))
		half := math.Min(o.TineWidth, ub-ua) / 2
		for k := 0; k < count; k++ {
			c := ua + (float64(k)+0.5)*(ub-ua)/float64(count)
			a, b := r.at(c-half), r.at(c+half)
			out = append(out, f.slab([]v2.Vec{
				v2.XY(a.u, math.Max(a.bot, a.top-tineBite)), v2.XY(b.u, math.Max(b.bot, b.top-tineBite)),
				v2.XY(b.u, b.surf+tinePoke), v2.XY(a.u, a.surf+tinePoke),
			}, o.TineWidth, r.v))
		}
	}

	if o.Foot > 0 {
		reach := o.Thickness/2 + o.Foot
		clear := func(b rib) bool {
			if !b.onBed {
				return false
			}
			for _, dv := range [2]float64{-reach, reach} {
				x, y := f.xy(b.u, r.v+dv)
				if s := f.col(x, y); len(s) > 0 && s[0].lo < f.bed+footHeight+o.Gap {
					return false
				}
			}
			return true
		}
		for i := 0; i < n; {
			if !clear(r.ribs[i]) {
				i++
				continue
			}
			j := i
			for j+1 < n && clear(r.ribs[j+1]) {
				j++
			}
			if a, b := r.ribs[i].u, r.ribs[j].u; b > a {
				out = append(out, solid.Box(v3.XYZ(b-a, 2*reach, footHeight), 0).
					Translate(v3.XYZ((a+b)/2, r.v, f.bed+footHeight/2)))
			}
			i = j + 1
		}
	}
	return out
}

// at interpolates the fin's rib at u, clamped to the fin's ends.
func (r finRun) at(u float64) rib {
	n := len(r.ribs)
	if u <= r.ribs[0].u {
		return r.ribs[0]
	}
	if u >= r.ribs[n-1].u {
		return r.ribs[n-1]
	}
	for i := 1; i < n; i++ {
		a, b := r.ribs[i-1], r.ribs[i]
		if u <= b.u {
			k := (u - a.u) / (b.u - a.u)
			return rib{u: u, bot: a.bot + k*(b.bot-a.bot), top: a.top + k*(b.top-a.top), surf: a.surf + k*(b.surf-a.surf)}
		}
	}
	return r.ribs[n-1]
}

// slab stands an outline drawn in (u, z) upright at v, thickness across.
func (f *finder) slab(outline []v2.Vec, thickness, v float64) *solid.Solid {
	return shape.Polygon(outline).Extrude(thickness).RotateX(90).TranslateY(v)
}

// thin drops the points of a polyline that lie within simplifyMM of the
// line through their kept neighbours (Douglas-Peucker).
func thin(pts []v2.Vec) []v2.Vec {
	if len(pts) < 3 {
		return pts
	}
	a, b := pts[0], pts[len(pts)-1]
	dx, dy := b.X-a.X, b.Y-a.Y
	l := math.Hypot(dx, dy)
	worst, at := 0.0, 0
	for i := 1; i < len(pts)-1; i++ {
		d := math.Hypot(pts[i].X-a.X, pts[i].Y-a.Y)
		if l > 0 {
			d = math.Abs((pts[i].X-a.X)*dy-(pts[i].Y-a.Y)*dx) / l
		}
		if d > worst {
			worst, at = d, i
		}
	}
	if worst <= simplifyMM {
		return []v2.Vec{a, b}
	}
	left := thin(pts[:at+1])
	return append(left[:len(left):len(left)], thin(pts[at:])[1:]...)
}

// parallel runs fn(i) for i in [0, n) across all CPUs.
func parallel(n int, fn func(i int)) {
	var wg sync.WaitGroup
	next := make(chan int)
	for w := 0; w < min(runtime.NumCPU(), n); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				fn(i)
			}
		}()
	}
	for i := 0; i < n; i++ {
		next <- i
	}
	close(next)
	wg.Wait()
}
