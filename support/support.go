// Package support builds print supports for a part: fins, thin upright
// walls that stand under an overhang a small gap away from it, tied to the
// part by one-layer tines so the wall snaps off and leaves only pin marks.
//
// A fin costs one or two extrusion widths of plastic per run, which is what
// makes it worth tilting a part so its layer lines do not line up with the
// load, the orientation slicer supports usually make too expensive.
//
// The fin is Slant3D's, and the rules here (how fins are laid, their
// profile, the tine comb, the bed pad) follow the support-fins project's
// spec and its engine's defaults: github.com/gittrahan/support-fins,
// docs/FIN-SPEC.md. What is not carried over is listed in docs/llms.txt.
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
	"sort"
	"sync"

	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

const (
	defaultMaxDeg      = 45.0
	defaultBedTol      = 0.5
	defaultSpacing     = 9.0
	defaultThickness   = 0.6
	defaultGap         = 0.2
	defaultLayerHeight = 0.2
	defaultTineWidth   = 0.5
	defaultTinePitch   = 2.0
	defaultFoot        = 1.6
	defaultPadMargin   = 4.0
	defaultResolution  = 0.5

	angleTol   = 0.5  // degrees a face may exceed MaxDeg before it counts, so a face built exactly at the threshold does not flicker
	simplifyMM = 0.01 // mm a fin's outline may move when its points are thinned
	edgeTol    = 1e-4 // mm slack when comparing heights

	// A fin's flanks stay this far off the part: more than Gap, because the
	// top is meant to be bridged onto and the flanks are meant never to touch.
	sideClear = 0.35

	// Heights of a fin. One at least fullHeight tall stands on a flange;
	// between squatHeight and that it gets a low wide brim instead, since the
	// flange would not fit; lower than squatHeight the plate holds the face.
	fullHeight   = 1.5
	squatHeight  = 0.6
	flangeHeight = 0.6
	brimHeight   = 0.4
	brimHalf     = 2.5
	footMax      = 3.0  // widest a flange reaches each side, so feet a Spacing apart never merge
	footRatio    = 0.12 // flange reach as a share of the fin's height

	// Lengths of a fin. One on the plate shorter than minPiece is not worth
	// the plate space, and one shorter than shortSpan must also be stocky.
	// One standing on the part costs no plate. shortPiece is the last resort
	// for an overhang nothing else reached.
	minPiece       = 6.0
	minPieceOnPart = 3.0
	shortSpan      = 7.0
	shortPiece     = 4.0
	maxShortAspect = 6.0

	// Laying fins under one patch of overhang.
	tinyArea   = 12.0 // mm2: a smaller patch is left to bridge
	levelSlope = 0.05 // rise over run below which a patch has no slope to follow
	coherent   = 0.3  // share of the slope that must agree before fins run down it
	radial     = 0.9  // share of the slope that must point at the patch's middle before fins radiate from it
	rowEdge    = 1.0  // mm the outermost fins sit inside the patch's edges
	rowBand    = 1.5  // mm across within which a fin serves the overhang
	levelJump  = 2.5  // mm of height apart at which two overhangs are different faces
	overrun    = 3.0  // mm a fin carries on past the end of its overhang, under a face that still leans
	overrunDeg = 10.0 // degrees short of MaxDeg a face may be and still carry a fin's overrun
	heldSlack  = 0.15 // mm more than the gap under a face at which what stands there is still its support
	heldShare  = 0.02 // share of a patch standing on supports at which it has its fins already

	// The tine comb.
	tineReach    = 0.5  // mm sideways a tine looks for the part
	tineOverlap  = 0.3  // mm a tine sinks back into its fin
	tineKiss     = 0.01 // mm a tine's end overlaps the part's surface
	tineFlat     = 0.34 // a face whose normal is less horizontal than this is a ceiling: nothing to grip sideways
	tineEdgeBand = 8.0  // mm at each end of a fin where the comb stays dense
	tineMidTimes = 2.0  // the comb's spacing between the bands, times the pitch
	tineSparse   = 5.0  // mm: the widest the comb ever gets
	minGripTines = 3    // fewest tines a fin that can grip is spaced for
	tineSlopeMin = 1.0  // mm of rise end to end before a fin counts as running down to a bottom edge
	tineTopClear = 0.5  // mm kept bare at the top end, where the face stops

	// The bed pad.
	bedContact = 0.35 // mm above the plate within which the part counts as touching it
	padMinArea = 60.0 // mm2 of contact under which the part gets a pad
	padClear   = 0.12 // mm the pad keeps off the part's first layer
	padRow     = 0.25 // mm width of the strips the pad is built from
	padStep    = 0.1  // mm between samples along a strip

	// A part on a point or a small round foot gives a one-layer pad next to
	// nothing to hold on to. It gets the thick pad instead: under the part,
	// tacked a hair into its underside.
	padGripOutline = 20.0 // mm of first-layer outline under which the thick pad is used
	padThick       = 0.5
	padGrab        = 0.05  // mm the thick pad's top sits inside the part's underside
	padThin        = 0.05  // the least the thick pad is anywhere
	padOutlineStep = 0.05  // mm at which the first layer's outline is traced
	padOutlineMost = 40000 // samples that tracing may take: a guard, coarsening the step over a wide contact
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
	// Spacing is the distance between fins under a wide overhang, the
	// stretch the printer bridges (default 9). Fins run down the slope of a
	// tilted face, and along the shorter side of a level one.
	Spacing float64
	// Thickness is the fin wall's thickness (default 0.6, one and a half
	// lines of a 0.4 mm nozzle).
	Thickness float64
	// Gap is the air left between a fin and the part, above it and below it
	// where it stands on the part (default 0.2, one layer). Only tines cross
	// it.
	Gap float64
	// LayerHeight is the print's layer height (default 0.2). A tine is
	// exactly one layer tall and sits on the layer grid counted from the
	// plate, so it prints as a single bead.
	LayerHeight float64
	// TineWidth is a tine's width (default 0.5, one bead).
	TineWidth float64
	// TinePitch is the distance between tines near a fin's ends (default
	// 2); between the ends the comb is twice as wide. Tines reach sideways,
	// so only a sloping face takes them: under a level ceiling there are
	// none and the ceiling bridges onto the fin. Negative means no tines.
	TinePitch float64
	// Foot is the least a flange 0.6 mm tall reaches out each side of a fin
	// where it stands on the plate (default 1.6); it grows with the fin's
	// height up to 3. Negative means no feet.
	Foot float64
	// PadMargin is how far the bed pad reaches past the part's contact with
	// the plate (default 4). A part touching the plate over less than 60 mm2
	// gets a pad one layer thick around that contact. Negative means no pad.
	PadMargin float64
	// SwayBraces stands tall ribs on the plate against the upright sides of
	// a part 30 mm or taller, tined to it every 6 mm, so a slender part does
	// not wave about as it grows. Up to four sides, facing at least 60
	// degrees apart. Off by default: nothing overhangs, so they are plastic
	// spent on finish.
	SwayBraces bool
	// OnPlateOnly keeps every support off the part: "support on build plate
	// only". An overhang with part under it (the ceiling of a pocket in a
	// wall) then gets a fin that stands on the plate beside the part and
	// leans in over it, its underside no flatter than MaxDeg. Under a wide
	// overhang one such fin forks: it carries the fin lines beside it on
	// branches that tilt sideways off it, no flatter than MaxDeg, so three
	// lines share one stand on the plate. Whatever no fin or branch reaches
	// is left bare. Off by default: a fin stands on the part below where
	// that is what is under the overhang.
	OnPlateOnly bool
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
	def(&o.LayerHeight, defaultLayerHeight)
	def(&o.TineWidth, defaultTineWidth)
	def(&o.TinePitch, defaultTinePitch)
	def(&o.Foot, defaultFoot)
	def(&o.PadMargin, defaultPadMargin)
	def(&o.Resolution, defaultResolution)
	for _, c := range []struct {
		name string
		v    float64
	}{{"MaxDeg", o.MaxDeg}, {"Spacing", o.Spacing}, {"Thickness", o.Thickness}, {"Gap", o.Gap},
		{"LayerHeight", o.LayerHeight}, {"TineWidth", o.TineWidth}, {"Resolution", o.Resolution}} {
		if c.v < 0 {
			panic(fmt.Sprintf("support.FinOptions: %s must be positive, got %v", c.name, c.v))
		}
	}
	return o
}

// gapUnder is the air under one overhanging face on a vertical line: from
// the plate or the material below, up to the face.
type gapUnder struct {
	floor, top, nz float64
	red            bool // the face overhangs past MaxDeg; otherwise it only leans enough to carry a fin's overrun
}

// finder turns columns into fins. Its frame is the patch being served: u
// runs along the fins, v across them.
type finder struct {
	col        column
	o          FinOptions
	bed        float64
	ang        float64
	cos, sin   float64
	zLo, zHi   float64      // the heights of the faces this patch's fins serve
	minOnPlate float64      // shortest fin worth standing on the plate
	wedge      bool         // laying a wedge: any face that leans is followed, from the plate only
	built      *[]laid      // every fin laid so far
	path       [][2]float64 // a bent fin's line; nil for a straight one
	at         []float64    // the distance along it at each of its points
	dirs       [][2]float64 // the way each of its segments runs
	asFound    bool         // runsAlong leaves on the part the fins that stand there: lay brings them to the plate
}

func (f *finder) xy(u, v float64) (float64, float64) {
	if f.path == nil {
		return u*f.cos - v*f.sin, u*f.sin + v*f.cos
	}
	i := f.seg(u)
	a, d := u-f.at[i], f.dirs[i]
	return f.path[i][0] + a*d[0] - v*d[1], f.path[i][1] + a*d[1] + v*d[0]
}

// follow makes the finder's frame a bent line: u is the distance along it,
// v the offset square to it. Past either end it runs straight on.
func (f *finder) follow(path [][2]float64) {
	f.path, f.at, f.dirs = path, make([]float64, len(path)), make([][2]float64, len(path)-1)
	for i := range f.dirs {
		dx, dy := path[i+1][0]-path[i][0], path[i+1][1]-path[i][1]
		d := math.Hypot(dx, dy)
		f.dirs[i], f.at[i+1] = [2]float64{dx / d, dy / d}, f.at[i]+d
	}
}

// seg is the piece of the bent line that u is on.
func (f *finder) seg(u float64) int {
	i := sort.SearchFloat64s(f.at, u) - 1
	return max(0, min(len(f.dirs)-1, i))
}

// dir is the way the fin runs at u.
func (f *finder) dir(u float64) (cos, sin float64) {
	if f.path == nil {
		return f.cos, f.sin
	}
	d := f.dirs[f.seg(u)]
	return d[0], d[1]
}

// stretch is a straight fin's wall: where it starts, the way it runs and
// its ribs.
type stretch struct {
	o    v2.Vec
	ang  float64
	off  float64 // u at o
	ribs []rib
}

func (f *finder) stretches(r finRun) []stretch {
	if f.path == nil {
		return []stretch{{v2.XY(-r.v*f.sin, r.v*f.cos), f.ang, 0, r.ribs}}
	}
	return nil // a bent fin is built whole, by bent
}

// needs lists the faces on one vertical line that a fin may stand under:
// the overhangs, which want one, and the faces within overrunDeg of
// overhanging, which a fin already there may carry on under.
func (f *finder) needs(spans []span) []gapUnder {
	var out []gapUnder
	for i, s := range spans {
		if f.o.BedTol > 0 && s.lo <= f.bed+f.o.BedTol {
			continue
		}
		deg := math.Asin(math.Min(1, math.Max(0, -s.nz))) * 180 / math.Pi
		if f.wedge {
			if i > 0 || -s.nz < wedgeLean || s.lo <= f.bed+wedgeLowest {
				continue
			}
			out = append(out, gapUnder{f.bed, s.lo, s.nz, true})
			continue
		}
		if deg <= f.o.MaxDeg-overrunDeg+angleTol {
			continue
		}
		floor := f.bed
		if i > 0 {
			floor = spans[i-1].hi
		}
		out = append(out, gapUnder{floor, s.lo, s.nz, deg > f.o.MaxDeg+angleTol})
	}
	return out
}

// inside reports whether (x, y, z) is in the part.
func (f *finder) inside(x, y, z float64) bool {
	for _, s := range f.col(x, y) {
		if z >= s.lo && z <= s.hi {
			return true
		}
	}
	return false
}

// under returns the height of the part's underside over (x, y) nearest to
// z, if there is one within levelJump.
func (f *finder) under(x, y, z float64) (float64, bool) {
	best, found := 0.0, false
	for _, s := range f.col(x, y) {
		if d := math.Abs(s.lo - z); d <= levelJump && (!found || d < math.Abs(best-z)) {
			best, found = s.lo, true
		}
	}
	return best, found
}

// rib is the fin wall's extent at one station along a fin.
type rib struct {
	u        float64
	bot, top float64 // the wall, clear of the part by Gap at both ends
	surf     float64 // the overhanging face above
	onBed    bool
	red      bool // the face above overhangs, not just leans
}

// standoff is the vertical drop that leaves Gap measured square to a face.
func (f *finder) standoff(nz float64) float64 {
	return f.o.Gap / math.Max(math.Abs(nz), 1.0/3)
}

// station finds the ribs at (u, v): one per overhang above the fin's centre
// line. The wall's top follows the lowest the face comes across the wall's
// own width, and the wall is left out where the part stands beside it.
func (f *finder) station(u, v float64) []rib {
	x, y := f.xy(u, v)
	gaps := f.needs(f.col(x, y))
	if len(gaps) == 0 {
		return nil
	}
	tip := f.o.Thickness / 2
	flank := tip + sideClear
	at := func(dv float64) []span {
		xs, ys := f.xy(u, v+dv)
		return f.col(xs, ys)
	}
	tips := [2][]span{at(-tip), at(tip)}
	flanks := [2][]span{at(-flank), at(flank)}
	var out []rib
	for _, g := range gaps {
		if g.red && (g.top < f.zLo || g.top > f.zHi) {
			continue // another patch's face
		}
		r := rib{u: u, bot: g.floor, top: g.top - f.standoff(g.nz), surf: g.top, onBed: g.floor <= f.bed+edgeTol, red: g.red}
		if !r.onBed {
			r.bot += f.o.Gap
		}
		ok := true
		beside := func(spans []span, onFlank bool) {
			for _, s := range spans {
				if s.hi <= g.floor+edgeTol || s.lo >= g.top-edgeTol {
					continue
				}
				switch {
				case s.lo > g.floor+edgeTol:
					// The face comes lower beside the centre line. Out at the
					// flank a face that only slopes away is no closer than the
					// gap; one that drops further than it is far is a side of
					// the part.
					if onFlank && s.lo >= r.top-sideClear {
						continue
					}
					// A wall that would stop well short of its own face is
					// no support: leave this station out.
					if g.top-s.lo > 2*flank {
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
		for _, spans := range tips {
			beside(spans, false)
		}
		for _, spans := range flanks {
			beside(spans, true)
		}
		if !ok {
			continue
		}
		if f.wedge {
			if r.onBed && r.top > r.bot {
				out = append(out, r)
			}
			continue
		}
		if r.onBed && r.top-r.bot >= squatHeight || !r.onBed && r.top-r.bot >= fullHeight-2*f.o.Gap {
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

// cell is one overhang that wants a fin, on one vertical line of the
// plate's raster. A line has one for each: a shelf above a shelf is two.
type cell struct {
	lo   float64 // its height
	nz   float64 // how far down its face points
	held bool    // something already stands a gap under it
}

// patch is one connected face of overhang, as raster cells: at most one
// height on any vertical line.
type patch struct {
	cells    []int
	face     map[int]cell
	zLo, zHi float64
}

// build lays supports under every overhang col reports inside bounds, and
// the bed pad, and returns them as pieces.
func build(col column, bounds v3.Box, o FinOptions) []piece {
	base := &finder{col: col, o: o, cos: 1}
	h := o.Resolution
	x0, y0 := bounds.Min.X, bounds.Min.Y
	nx, ny := int(math.Ceil((bounds.Max.X-x0)/h)), int(math.Ceil((bounds.Max.Y-y0)/h))
	if nx < 1 || ny < 1 {
		return nil
	}
	xAt := func(i int) float64 { return x0 + (float64(i)+0.5)*h }
	yAt := func(j int) float64 { return y0 + (float64(j)+0.5)*h }

	// The plate is where the part really starts, which a field's bounding
	// box can overstate (a rounded edge tipped onto the plate sits inside the
	// corner of its box).
	columns := make([][]span, nx*ny)
	parallel(ny, func(j int) {
		for i := 0; i < nx; i++ {
			columns[j*nx+i] = col(xAt(i), yAt(j))
		}
	})
	bed, low := math.Inf(1), -1
	for k, spans := range columns {
		if len(spans) > 0 && spans[0].lo < bed {
			bed, low = spans[0].lo, k
		}
	}
	if low < 0 {
		return nil
	}
	// The raster can straddle an edge or a point the part stands on. Walk
	// downhill from its lowest sample to the real bottom.
	bx, by := xAt(low%nx), yAt(low/nx)
	for step := h / 2; step > 1e-5; {
		moved := false
		for _, d := range [8][2]float64{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {1, -1}, {-1, 1}, {-1, -1}} {
			if s := col(bx+d[0]*step, by+d[1]*step); len(s) > 0 && s[0].lo < bed-1e-9 {
				bed, bx, by, moved = s[0].lo, bx+d[0]*step, by+d[1]*step, true
			}
		}
		if !moved {
			step /= 2
		}
	}
	// A box that is exact (a mesh's, a plain solid's) is the better number.
	if bed-bounds.Min.Z < 2e-3 {
		bed = bounds.Min.Z
	}
	base.bed = bed
	cells := make([][]cell, nx*ny)
	for k, spans := range columns {
		for _, g := range base.needs(spans) {
			if g.red {
				cells[k] = append(cells[k], cell{g.top, g.nz,
					g.floor > base.bed+edgeTol && g.top-g.floor <= base.standoff(g.nz)+heldSlack})
			}
		}
	}

	var pieces []piece
	var built []laid
	var served []patch
	for _, p := range patches(cells, nx, ny, h) {
		if float64(len(p.cells))*h*h < fillLeast {
			continue
		}
		// A face with supports a gap under it already has its fins: a file
		// run a second time. Laying more would stand them between the old
		// ones. The limit of telling it this way: a part with its own ledge
		// within heldSlack of a gap under heldShare of an overhang reads the
		// same and gets no fins there.
		held := 0
		for _, k := range p.cells {
			if p.face[k].held {
				held++
			}
		}
		if float64(held) >= heldShare*float64(len(p.cells)) {
			continue
		}
		if base.smallHole(p, nx, h, xAt, yAt) {
			continue
		}
		served = append(served, p)
		// A patch under tinyArea is left to the fill pass.
		if float64(len(p.cells))*h*h >= tinyArea {
			out, l := base.serve(p, nx, h, xAt, yAt)
			pieces, built = append(pieces, out...), append(built, l...)
		}
	}
	base.built = &built
	pieces = append(pieces, base.wedges(columns, nx, ny, h, xAt, yAt, built)...)
	pieces = append(pieces, base.fill(served, nx, h, xAt, yAt, &built)...)
	pieces = append(pieces, base.ribs(built)...)
	if o.SwayBraces {
		pieces = append(pieces, base.sway(columns, nx, h, xAt, yAt, heldOf(built))...)
	}
	if o.PadMargin > 0 {
		pieces = append(pieces, base.pad(columns, nx, h, xAt, yAt)...)
	}
	return pieces
}

// patches groups the overhang cells into faces: neighbours whose heights
// are close enough to be one surface.
func patches(cells [][]cell, nx, ny int, h float64) []patch {
	seen := make([][]bool, len(cells))
	for k := range cells {
		seen[k] = make([]bool, len(cells[k]))
	}
	step := 0.6 + 1.2*h
	var out []patch
	var stack []int
	for start := range cells {
		for first, c := range cells[start] {
			if seen[start][first] {
				continue
			}
			p := patch{face: map[int]cell{start: c}, zLo: c.lo, zHi: c.lo}
			seen[start][first] = true
			stack = append(stack[:0], start)
			for len(stack) > 0 {
				k := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				lo := p.face[k].lo
				p.cells = append(p.cells, k)
				p.zLo, p.zHi = math.Min(p.zLo, lo), math.Max(p.zHi, lo)
				i, j := k%nx, k/nx
				for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					ni, nj := i+d[0], j+d[1]
					if ni < 0 || nj < 0 || ni >= nx || nj >= ny {
						continue
					}
					n := nj*nx + ni
					// A face that winds over itself is cut where it would
					// take a second height on one line.
					if _, taken := p.face[n]; taken {
						continue
					}
					near := -1
					for m, q := range cells[n] {
						if d := math.Abs(q.lo - lo); !seen[n][m] && d <= step && (near < 0 || d < math.Abs(cells[n][near].lo-lo)) {
							near = m
						}
					}
					if near >= 0 {
						seen[n][near], p.face[n] = true, cells[n][near]
						stack = append(stack, n)
					}
				}
			}
			sort.Ints(p.cells)
			out = append(out, p)
		}
	}
	return out
}

// line is one straight fin position: the way it runs, its offset across
// that, and the stretch along it that is under the patch.
type line struct {
	ang, v, ua, ub float64
	path           [][2]float64 // a bent line to follow instead of ang; v is then an offset from it
}

// layout is how fins are laid under one patch: rows one way, with the other
// way as the fallback, or spokes.
type layout struct {
	ang    float64 // rows run this way, radians from +X
	spokes bool    // the face falls toward (or away from) one point: fins radiate from it
	cx, cy float64 // that point
	radius float64
}

// plan reads a patch's slope and picks its layout. Fins run down the slope
// where the face has one; along the shorter side of a level face (the
// shorter fin, and the bridge between fins runs the long way); as spokes
// under a dome or a cone; and along the long axis of any other face whose
// slope points every way at once.
func plan(p patch, nx int, h float64, xAt, yAt func(int) float64) layout {
	gx, gy := slopes(p, nx, h)
	n := float64(len(p.cells))
	var sx, sy, total, mx, my float64
	i0, i1, j0, j1 := math.MaxInt, -1, math.MaxInt, -1
	for c, k := range p.cells {
		sx, sy, total = sx-gx[c], sy-gy[c], total+math.Hypot(gx[c], gy[c])
		i, j := k%nx, k/nx
		mx, my = mx+xAt(i)/n, my+yAt(j)/n
		i0, i1, j0, j1 = min(i0, i), max(i1, i), min(j0, j), max(j1, j)
	}
	return planFrom(p, gx, gy, sx, sy, total, mx, my, i1-i0 <= j1-j0, nx, h, xAt, yAt)
}

// slopes returns the rise of a patch's underside along X and along Y at each
// of its cells, read from its neighbours in the patch.
func slopes(p patch, nx int, h float64) (gx, gy []float64) {
	slope := func(k, step int) float64 {
		before, a := p.face[k-step]
		after, b := p.face[k+step]
		if step == 1 { // do not wrap across the raster's rows
			a, b = a && (k-1)/nx == k/nx, b && (k+1)/nx == k/nx
		}
		switch {
		case a && b:
			return (after.lo - before.lo) / (2 * h)
		case b:
			return (after.lo - p.face[k].lo) / h
		case a:
			return (p.face[k].lo - before.lo) / h
		}
		return 0
	}
	gx = make([]float64, len(p.cells))
	gy = make([]float64, len(p.cells))
	for c, k := range p.cells {
		gx[c], gy[c] = slope(k, 1), slope(k, nx)
	}
	return gx, gy
}

func planFrom(p patch, gx, gy []float64, sx, sy, total, mx, my float64, narrowX bool, nx int, h float64, xAt, yAt func(int) float64) layout {
	n := float64(len(p.cells))
	switch {
	case total/n < levelSlope:
		if narrowX {
			return layout{ang: 0}
		}
		return layout{ang: math.Pi / 2}
	case math.Hypot(sx, sy)/total >= coherent:
		return layout{ang: math.Atan2(sy, sx)}
	}
	// No one way down. Radial, if each cell's slope lines up with the line
	// from the middle through it.
	var fit, weight, radius, cxx, cxy, cyy float64
	for c, k := range p.cells {
		dx, dy := xAt(k%nx)-mx, yAt(k/nx)-my
		cxx, cxy, cyy = cxx+dx*dx, cxy+dx*dy, cyy+dy*dy
		r, g := math.Hypot(dx, dy), math.Hypot(gx[c], gy[c])
		radius = math.Max(radius, r)
		if r > h && g > 0 {
			fit += math.Abs(gx[c]*dx+gy[c]*dy) / r
			weight += g
		}
	}
	if weight > 0 && fit/weight > radial {
		return layout{spokes: true, cx: mx, cy: my, radius: radius + h}
	}
	return layout{ang: 0.5 * math.Atan2(2*cxy, cxx-cyy)}
}

// lines places the fins of a layout. Rows turned a quarter turn are the
// fallback way; spokes have none.
func (l layout) lines(p patch, nx int, h, spacing, turn float64, xAt, yAt func(int) float64) []line {
	if l.spokes {
		if turn != 0 {
			return nil
		}
		n := max(4, int(math.Round(2*math.Pi*l.radius/spacing)))
		out := make([]line, n)
		for i := range out {
			ang := 2 * math.Pi * float64(i) / float64(n)
			cos, sin := math.Cos(ang), math.Sin(ang)
			u := l.cx*cos + l.cy*sin
			out[i] = line{ang: ang, v: -l.cx*sin + l.cy*cos, ua: u, ub: u + l.radius}
		}
		return out
	}
	ang := l.ang + turn
	cos, sin := math.Cos(ang), math.Sin(ang)
	us := make([]float64, len(p.cells))
	vs := make([]float64, len(p.cells))
	c0, c1 := math.Inf(1), math.Inf(-1)
	for n, k := range p.cells {
		x, y := xAt(k%nx), yAt(k/nx)
		us[n], vs[n] = x*cos+y*sin, -x*sin+y*cos
		c0, c1 = math.Min(c0, vs[n]-h/2), math.Max(c1, vs[n]+h/2)
	}
	// The outermost rows sit a little inside the patch's edges: past the
	// last fin the first layer is a cantilever, not a bridge.
	e := math.Min(spacing/2, rowEdge)
	w := c1 - c0 - 2*e
	rows := []float64{(c0 + c1) / 2}
	if w > spacing {
		k := int(math.Ceil(w/spacing - 1e-9))
		rows = rows[:0]
		for i := 0; i <= k; i++ {
			rows = append(rows, c0+e+float64(i)*w/float64(k))
		}
	}
	var out []line
	for _, v := range rows {
		ua, ub := math.Inf(1), math.Inf(-1)
		for n := range us {
			if math.Abs(vs[n]-v) <= rowBand {
				ua, ub = math.Min(ua, us[n]-h/2), math.Max(ub, us[n]+h/2)
			}
		}
		if ub > ua {
			out = append(out, line{ang: ang, v: v, ua: ua, ub: ub})
		}
	}
	return out
}

// serve lays the fins for one patch. A narrow strip or a ring gets fins
// along its middle. Anything broader, or a band whose own fins hold less
// than half of it, gets rows: tried one way, then the other where they all
// come out too short, then with the last-resort length, then with the
// length a fin on the part may have, so an overhang big enough to count is
// not left with nothing. (That last step is ours: without it the low ring
// under a ball on the plate, whose spokes come out just under 4 mm, would
// print into air.)
func (base *finder) serve(p patch, nx int, h float64, xAt, yAt func(int) float64) ([]piece, []laid) {
	var bandOut []piece
	var bandLaid []laid
	bandShare := 0.0
	if mid, past := band(p, nx, h, xAt, yAt); mid != nil {
		bandOut, bandLaid = base.lay(p, bandLines(mid, past), minPiece, 0, h)
		if bandShare = share(p, nx, xAt, yAt, heldOf(bandLaid)); bandShare >= bandHeld {
			return bandOut, bandLaid
		}
	}
	l := plan(p, nx, h, xAt, yAt)
	for _, try := range []struct{ turn, min float64 }{{0, minPiece}, {math.Pi / 2, minPiece}, {0, shortPiece}, {math.Pi / 2, shortPiece}, {0, minPieceOnPart}, {math.Pi / 2, minPieceOnPart}} {
		out, built := base.lay(p, l.lines(p, nx, h, base.o.Spacing, try.turn, xAt, yAt), try.min, overrun, h)
		if len(out) == 0 {
			continue
		}
		got := share(p, nx, xAt, yAt, heldOf(built))
		if base.o.OnPlateOnly {
			// From the plate only, which way the fins run decides whether
			// they can get in at all. The first way that holds its share
			// is taken, as without the option; failing that every way is
			// tried and the one that holds the most kept.
			if got >= bandHeld {
				return out, built
			}
			if got > bandShare {
				bandOut, bandLaid, bandShare = out, built, got
			}
			continue
		}
		if len(bandOut) > 0 && got <= bandShare {
			break
		}
		return out, built
	}
	return bandOut, bandLaid
}

// finRun is one fin: ribs at increasing u along a line at v.
type finRun struct {
	v    float64
	ribs []rib
}

// worth reports whether a fin is long enough to print.
func (f *finder) worth(r finRun) bool {
	length := r.ribs[len(r.ribs)-1].u - r.ribs[0].u
	onPlate, tall := false, 0.0
	for _, b := range r.ribs {
		onPlate = onPlate || b.onBed
		tall = math.Max(tall, b.top-b.bot)
	}
	if !onPlate {
		return length >= math.Min(minPieceOnPart, f.minOnPlate)
	}
	if length < f.minOnPlate {
		return false
	}
	return length >= shortSpan || tall <= maxShortAspect*length
}

// runsAlong chains the ribs found at consecutive stations into fins, and
// stretches each fin's ends out to where its overhang really stops.
func (f *finder) runsAlong(us []float64, v, h float64) []finRun {
	var open, done []finRun
	closeRun := func(r finRun) {
		// A fin is there for its overhang. Keep it only that far, plus the
		// overrun at each end.
		a, b := -1, -1
		for i, c := range r.ribs {
			if c.red {
				if a < 0 {
					a = i
				}
				b = i
			}
		}
		if a < 0 {
			return
		}
		from, to := r.ribs[a].u-overrun, r.ribs[b].u+overrun
		for a > 0 && r.ribs[a-1].u >= from {
			a--
		}
		for b < len(r.ribs)-1 && r.ribs[b+1].u <= to {
			b++
		}
		whole := a == 0 && b == len(r.ribs)-1
		r.ribs = r.ribs[a : b+1 : b+1]
		if whole {
			first, last := r.ribs[0], r.ribs[len(r.ribs)-1]
			if e, ok := f.edge(first.u, first.u-h, v, first); ok {
				r.ribs = append([]rib{e}, r.ribs...)
			}
			if e, ok := f.edge(last.u, last.u+h, v, last); ok {
				r.ribs = append(r.ribs, e)
			}
		}
		if f.asFound {
			done = append(done, r)
			return
		}
		runs := []finRun{r}
		if f.o.OnPlateOnly && !f.wedge {
			runs = f.fromPlate(r, h)
		}
		for _, r := range runs {
			if whole && f.wedge || f.worth(r) {
				done = append(done, r)
			}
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

// pieces builds one fin: the wall, its feet and its tines.
func (f *finder) pieces(r finRun) []piece {
	o := f.o
	var out []piece
	if f.path != nil {
		out = f.bent(r)
	} else {
		for _, st := range f.stretches(r) {
			secs := make([]section, len(st.ribs))
			for i, b := range st.ribs {
				secs[i] = section{b.u - st.off, b.bot, b.u - st.off, b.top}
			}
			out = append(out, piece{o: st.o, ang: st.ang, secs: thinSections(secs), half: o.Thickness / 2})
			switch {
			case o.Foot <= 0:
			case f.wedge:
				out = append(out, f.wedgeFoot(r, st.o)...)
			default:
				out = append(out, f.feet(st, r.v)...)
			}
		}
	}
	at := *f
	l := laid{tineLow: math.Inf(1), squat: true, run: r, f: &at, wedge: f.wedge}
	for _, b := range r.ribs {
		x, y := f.xy(b.u, r.v)
		l.pts = append(l.pts, [3]float64{x, y, b.top})
		l.squat = l.squat && b.top-b.bot < fullHeight
	}
	if o.TinePitch > 0 {
		tines := f.comb(r)
		for _, t := range tines {
			if t.half == o.TineWidth/2 {
				l.tineLow = math.Min(l.tineLow, t.secs[0].bl)
			}
		}
		out = append(out, tines...)
	}
	if f.built != nil {
		*f.built = append(*f.built, l)
	}
	return out
}

// footOf is the foot under one rib: how far it reaches each side and how
// tall it is. A full-height fin stands on a flange that widens with its
// height; a squat one on a wide thin brim, since it fails by peeling off
// the plate, not by tipping.
func (f *finder) footOf(b rib) (reach, height float64) {
	if f.wedge {
		return f.o.Thickness/2 + wedgeFootHalf, flangeHeight
	}
	if b.top-b.bot < fullHeight-f.o.Gap {
		return brimHalf, brimHeight
	}
	return math.Max(f.o.Foot, math.Min(footMax, footRatio*(b.top-b.bot))), flangeHeight
}

func (f *finder) feet(st stretch, v float64) []piece {
	clear := func(b rib) bool {
		if !b.onBed {
			return false
		}
		reach, height := f.footOf(b)
		for _, dv := range [2]float64{-reach - sideClear, reach + sideClear} {
			x, y := f.xy(b.u, v+dv)
			if s := f.col(x, y); len(s) > 0 && s[0].lo < f.bed+height+f.o.Gap {
				return false
			}
		}
		return true
	}
	var out []piece
	n := len(st.ribs)
	for i := 0; i < n; {
		if !clear(st.ribs[i]) {
			i++
			continue
		}
		_, height := f.footOf(st.ribs[i])
		var secs []section
		j := i
		for ; j < n && clear(st.ribs[j]); j++ {
			reach, hj := f.footOf(st.ribs[j])
			if hj != height {
				break
			}
			secs = append(secs, section{st.ribs[j].u - st.off, -reach, st.ribs[j].u - st.off, reach})
		}
		if len(secs) > 1 {
			out = append(out, piece{o: st.o, ang: st.ang, secs: thinSections(secs), flat: true, z0: f.bed, z1: f.bed + height})
		}
		i = max(j, i+1)
	}
	return out
}

// station is a rib of a bent fin, and the corner of the fin's line it
// stands on, if it stands on one.
type station struct {
	rib
	corner int // index into the line's points; 0 for none
}

// bent builds a fin along a bent line: one wall that turns with the line,
// mitred at each corner, and under each run of it that has room one foot
// that turns the same way.
func (f *finder) bent(r finRun) []piece {
	n := len(r.ribs)
	if n < 2 {
		return nil
	}
	first, last := r.ribs[0].u, r.ribs[n-1].u
	var sts []station
	next := 1
	for next < len(f.path)-1 && f.at[next] <= first {
		next++
	}
	for _, b := range r.ribs {
		for next < len(f.path)-1 && f.at[next] < last && f.at[next] <= b.u {
			if f.at[next] < b.u {
				sts = append(sts, station{r.at(f.at[next]), next})
			} else {
				sts = append(sts, station{b, next})
				b.u = math.Inf(-1)
			}
			next++
		}
		if !math.IsInf(b.u, -1) {
			sts = append(sts, station{b, 0})
		}
	}

	wall := make([]section, len(sts))
	for i, s := range sts {
		wall[i] = section{s.u, s.bot, s.u, s.top}
	}
	wall, at := thinBent(wall, sts)
	out := []piece{{secs: wall, half: f.o.Thickness / 2, bend: f.frames(at, r.v)}}
	if f.o.Foot <= 0 {
		return out
	}

	clear := func(b rib) bool {
		if !b.onBed {
			return false
		}
		reach, height := f.footOf(b)
		for _, dv := range [2]float64{-reach - sideClear, reach + sideClear} {
			x, y := f.xy(b.u, r.v+dv)
			if s := f.col(x, y); len(s) > 0 && s[0].lo < f.bed+height+f.o.Gap {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(sts); {
		if !clear(sts[i].rib) {
			i++
			continue
		}
		_, height := f.footOf(sts[i].rib)
		var secs []section
		j := i
		for ; j < len(sts) && clear(sts[j].rib); j++ {
			reach, hj := f.footOf(sts[j].rib)
			if hj != height {
				break
			}
			right, left := f.room(sts[j].corner, r.v)
			secs = append(secs, section{sts[j].u, -math.Min(reach, right), sts[j].u, math.Min(reach, left)})
		}
		if len(secs) > 1 {
			secs, at := thinBent(secs, sts[i:j])
			out = append(out, piece{secs: secs, flat: true, z0: f.bed, z1: f.bed + height, bend: f.frames(at, r.v)})
		}
		i = max(j, i+1)
	}
	return out
}

// thinBent thins the sections between a bent fin's corners and leaves the
// corners in, since the fin turns there whatever its outline does.
func thinBent(secs []section, sts []station) ([]section, []station) {
	var out []section
	var at []station
	from := 0
	for i := 1; i < len(secs); i++ {
		if sts[i].corner == 0 && i < len(secs)-1 {
			continue
		}
		kept := thinSections(secs[from : i+1])
		if from > 0 {
			kept = kept[1:]
		}
		for _, s := range kept {
			k := from
			for sts[k].u != s.al {
				k++
			}
			out, at = append(out, s), append(at, sts[k])
		}
		from = i
	}
	return out, at
}

// mitreMost is the longest a mitre's way across may be, in thicknesses: a
// line that all but doubles back would send its corner off to infinity.
const mitreMost = 4.0

// frames places a bent fin's sections: square to the line between corners,
// and on the mitre at a corner.
func (f *finder) frames(sts []station, v float64) []frame {
	out := make([]frame, len(sts))
	for i, s := range sts {
		if c := s.corner; c > 0 {
			a, b := f.dirs[c-1], f.dirs[c]
			nx, ny := -(a[1] + b[1]), a[0]+b[0]
			k := 1 / math.Max(1+a[0]*b[0]+a[1]*b[1], 2/mitreMost)
			n := v2.XY(nx*k, ny*k)
			out[i] = frame{v2.XY(f.path[c][0]+v*n.X, f.path[c][1]+v*n.Y), n}
			continue
		}
		x, y := f.xy(s.u, v)
		c, sn := f.dir(s.u)
		out[i] = frame{v2.XY(x, y), v2.XY(-sn, c)}
	}
	return out
}

// room is how far a foot may reach to the right and to the left of the fin
// at a corner of its line. On the inside of the turn the foot's edge is
// shorter than the line; reaching further than half of what the shorter
// stretch next to the corner allows, it would cross itself.
func (f *finder) room(corner int, v float64) (right, left float64) {
	right, left = math.Inf(1), math.Inf(1)
	if corner == 0 {
		return
	}
	a, b := f.dirs[corner-1], f.dirs[corner]
	sin, cos := a[0]*b[1]-a[1]*b[0], a[0]*b[0]+a[1]*b[1]
	tan := math.Abs(sin) / (1 + math.Max(cos, -0.99)) // of half the turn
	if tan < 1e-9 {
		return
	}
	most := 0.5 * math.Min(f.at[corner]-f.at[corner-1], f.at[corner+1]-f.at[corner]) / tan
	if sin > 0 {
		return right, math.Max(0, most-v)
	}
	return math.Max(0, most+v), left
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
			return rib{u: u, bot: a.bot + k*(b.bot-a.bot), top: a.top + k*(b.top-a.top), surf: a.surf + k*(b.surf-a.surf), onBed: a.onBed && b.onBed, red: a.red || b.red}
		}
	}
	return r.ribs[n-1]
}

// comb lays the fin's tines: one-layer nubs that reach sideways off the top
// of the wall to the part, so a tilted part cannot peel or twist off it.
//
// A tine lies in the layer plane on purpose. Printed that way it is one
// continuous bead (along the fin, out to the part and back, no retraction),
// which is why it fuses and why it bends to snap off clean. A tine standing
// up across the gap would be a tower grown a dot per layer.
//
// The comb is dense near the fin's ends, where the marks hide on the
// overhang's edges and the grip has the longest arm, and thinner between.
// On a sloping fin it is laid up from the low end, where a tilted part
// peels first.
func (f *finder) comb(r finRun) []piece {
	n := len(r.ribs)
	u0, length := r.ribs[0].u, r.ribs[n-1].u-r.ribs[0].u
	if length <= 0 {
		return nil
	}
	step := math.Min(f.o.TinePitch, length/minGripTines)
	mid := math.Max(step, math.Min(step*tineMidTimes, tineSparse))
	band := math.Min(tineEdgeBand, length/2)

	var out []piece
	place := func(d float64) bool {
		t := f.tine(r, u0+d)
		out = append(out, t...)
		return len(t) > 0
	}
	zA, zB := r.ribs[0].surf, r.ribs[n-1].surf
	if math.Abs(zA-zB) < tineSlopeMin {
		for d := step / 2; d < length; {
			place(d)
			if math.Min(d, length-d) <= band {
				d += step
			} else {
				d += mid
			}
		}
		return out
	}
	at := func(d float64) bool {
		if zA > zB {
			d = length - d
		}
		return place(d)
	}
	top := length - math.Min(step/2, tineTopClear)
	scan := math.Min(f.o.TineWidth, step/2)
	d := math.Min(f.o.TineWidth/2, step/2)
	for d <= top && !at(d) {
		d += scan
	}
	for {
		if math.Min(d, length-d) <= band || length-(d+mid) <= band {
			d += step
		} else {
			d += mid
		}
		if d > top {
			return out
		}
		at(d)
	}
}

// tine builds the tine at u along a fin, or nothing where the face is too
// level to grip sideways or no reach lands in the part.
func (f *finder) tine(r finRun, u float64) []piece {
	o := f.o
	b := r.at(u)
	foot := b.bot
	if b.onBed {
		_, height := f.footOf(b)
		foot += height
	}
	if b.top < foot+0.2 {
		return nil // no wall above the foot to carry a tine
	}
	x, y := f.xy(u, r.v)

	// Which way the part lies: down the slope of the face above.
	const d = 0.15
	fall := func(dx, dy float64) (float64, bool) {
		zp, okp := f.under(x+dx, y+dy, b.surf)
		zm, okm := f.under(x-dx, y-dy, b.surf)
		switch {
		case okp && okm:
			return (zp - zm) / (2 * d), true
		case okp:
			return (zp - b.surf) / d, true
		case okm:
			return (b.surf - zm) / d, true
		}
		return 0, false
	}
	gx, okx := fall(d, 0)
	gy, oky := fall(0, d)
	if !okx && !oky {
		return nil
	}
	slope := math.Hypot(gx, gy)
	if slope/math.Sqrt(1+slope*slope) < tineFlat {
		return nil
	}
	dx, dy := -gx/slope, -gy/slope

	// Square the heading to the fin: along it or straight across it, so the
	// tine is inside the fin's footprint or a clean bridge off its face. The
	// part's own heading is the last resort.
	type way struct{ x, y, dot float64 }
	cos, sin := f.dir(u)
	ways := []way{{cos, sin, 0}, {-cos, -sin, 0}, {-sin, cos, 0}, {sin, -cos, 0}}
	for i := range ways {
		ways[i].dot = ways[i].x*dx + ways[i].y*dy
	}
	sort.SliceStable(ways, func(i, j int) bool { return ways[i].dot > ways[j].dot })
	ways = append(ways, way{dx, dy, 1})

	// One layer, on the layer grid nearest the face.
	layer := o.LayerHeight
	top := f.bed + math.Round((b.surf-f.bed)/layer)*layer
	bot := top - layer
	mid := b.surf - layer/2

	for _, w := range ways {
		if w.dot <= 1e-6 || !f.inside(x+w.x*tineReach, y+w.y*tineReach, mid) {
			continue
		}
		// The end stops on the part's surface at the tine's bottom and at
		// its top, so it leans with the face and nothing is buried.
		reach := func(z float64) (float64, bool) {
			const step = 0.02
			for t := step; t <= 2*tineReach; t += step {
				if f.inside(x+w.x*t, y+w.y*t, z) {
					return t + tineKiss, true
				}
			}
			return 0, false
		}
		eTop, okTop := reach(top - 1e-3)
		eBot, okBot := reach(bot + 1e-3)
		switch {
		case !okTop && !okBot:
			continue
		case !okTop:
			eTop = eBot
		case !okBot:
			eBot = eTop
		}
		ang := math.Atan2(w.y, w.x)
		out := []piece{{o: v2.XY(x, y), ang: ang, half: o.TineWidth / 2,
			secs: []section{{-tineOverlap, bot, -tineOverlap, top}, {eBot, bot, eTop, top}}}}
		// The tine sits on the layer grid and the wall's top does not. Where
		// the wall stops half a layer or more short, the layer under the tine
		// would slice empty and the tine would hang off the part alone, so
		// the wall is raised to meet it under the tine's wall end.
		if bot-b.top >= layer/2-1e-6 {
			const inset = 0.01
			out = append(out, piece{o: v2.XY(x, y), ang: ang, half: o.TineWidth/2 - inset,
				secs: []section{{-tineOverlap + inset, b.top - layer/2, -tineOverlap + inset, bot + layer/2}, {-inset, b.top - layer/2, -inset, bot + layer/2}}})
		}
		return out
	}
	return nil
}

// pad builds the bed pad: one layer of plastic around a part that touches
// the plate over too little area to stay stuck, as a tilted part does. It
// is an ellipse over the contact, kept padClear off the part's first layer
// and never under any of the part, so it holds like a brim and peels off.
func (f *finder) pad(columns [][]span, nx int, h float64, xAt, yAt func(int) float64) []piece {
	var xs, ys []float64
	for k, spans := range columns {
		if len(spans) > 0 && spans[0].lo <= f.bed+bedContact {
			xs, ys = append(xs, xAt(k%nx)), append(ys, yAt(k/nx))
		}
	}
	n := float64(len(xs))
	if n == 0 || n*h*h >= padMinArea {
		return nil
	}
	var mx, my float64
	for i := range xs {
		mx, my = mx+xs[i]/n, my+ys[i]/n
	}
	var cxx, cxy, cyy float64
	for i := range xs {
		dx, dy := xs[i]-mx, ys[i]-my
		cxx, cxy, cyy = cxx+dx*dx, cxy+dx*dy, cyy+dy*dy
	}
	ang := 0.5 * math.Atan2(2*cxy, cxx-cyy)
	cos, sin := math.Cos(ang), math.Sin(ang)
	var ra, rb float64
	for i := range xs {
		dx, dy := xs[i]-mx, ys[i]-my
		ra, rb = math.Max(ra, math.Abs(dx*cos+dy*sin)), math.Max(rb, math.Abs(-dx*sin+dy*cos))
	}
	ra, rb = ra+h/2+f.o.PadMargin, rb+h/2+f.o.PadMargin

	if f.outline(xs, ys, h) < padGripOutline {
		return f.thickPad(mx, my, ang, ra, rb)
	}

	top := f.bed + f.o.LayerHeight
	// free reports whether the part's first layer is clear of (a, c) by
	// padClear all round a strip's width.
	free := func(a, c float64) bool {
		const side = padRow/2 + padClear
		for _, d := range [9][2]float64{{0, 0}, {-padClear, 0}, {padClear, 0}, {0, -side}, {0, side},
			{-padClear, -side}, {-padClear, side}, {padClear, -side}, {padClear, side}} {
			pa, pc := a+d[0], c+d[1]
			if s := f.col(mx+pa*cos-pc*sin, my+pa*sin+pc*cos); len(s) > 0 && s[0].lo < top+0.01 {
				return false
			}
		}
		return true
	}
	rows := int(math.Ceil(2 * rb / padRow))
	wide := 2 * rb / float64(rows)
	strips := make([][]piece, rows)
	parallel(rows, func(j int) {
		c := -rb + (float64(j)+0.5)*2*rb/float64(rows)
		reach := ra * math.Sqrt(1-c*c/(rb*rb))
		start, open := 0.0, false
		shut := func(end float64) {
			if open && end-start > 2*padStep {
				// Strips overlap their neighbours a hair, so the slicer joins
				// them into one sheet.
				strips[j] = append(strips[j], piece{o: v2.XY(mx, my), ang: ang, flat: true, z0: f.bed, z1: top,
					secs: []section{{start, c - wide/2 - 0.005, start, c + wide/2 + 0.005}, {end, c - wide/2 - 0.005, end, c + wide/2 + 0.005}}})
			}
			open = false
		}
		for a := -reach; a <= reach; a += padStep {
			switch ok := free(a, c); {
			case ok && !open:
				start, open = a, true
			case !ok:
				shut(a - padStep)
			}
		}
		shut(reach)
	})
	var out []piece
	for _, s := range strips {
		out = append(out, s...)
	}
	return out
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

// Small holes, after support-fins' web/fins/coverage.js: the ceiling of a
// level bore about 6 mm across or less is left to bridge. A fin would fit in
// there and could never be pulled out.
const (
	holeAcross = 0.71*6 + 0.25 // mm of overhang across a 6 mm bore's ceiling, and the raster's slack
	holeProbe  = 0.5           // mm under the ceiling's top at which the bore's walls are looked for
	holeWall   = 4.0           // mm either side within which both walls must stand
	holeEven   = 0.5           // mm the two walls may differ in distance
	holeStep   = 0.25
	holeSquare = 0.15 // how far the ceiling's faces may lean along the bore before it is no bore
	holeRoof   = 0.97 // some of the ceiling must face this squarely down
	holeFloor  = 6.0  // mm under the ceiling within which the bore's floor must be
)

// smallHole reports whether a patch is the ceiling of a small level bore:
// narrow, walled evenly on both sides, running straight, with a floor.
func (f *finder) smallHole(p patch, nx int, h float64, xAt, yAt func(int) float64) bool {
	n := float64(len(p.cells))
	var mx, my float64
	roof := false
	for _, k := range p.cells {
		mx, my = mx+xAt(k%nx)/n, my+yAt(k/nx)/n
		roof = roof || p.face[k].nz < -holeRoof
	}
	z := p.zHi - holeProbe
	if !roof || f.inside(mx, my, z) {
		return false
	}
	var cxx, cxy, cyy float64
	for _, k := range p.cells {
		dx, dy := xAt(k%nx)-mx, yAt(k/nx)-my
		cxx, cxy, cyy = cxx+dx*dx, cxy+dx*dy, cyy+dy*dy
	}
	major := 0.5 * math.Atan2(2*cxy, cxx-cyy)
	gx, gy := slopes(p, nx, h)
	narrow := func(ang float64) bool {
		ax, ay := math.Cos(ang), math.Sin(ang)
		lo, hi := math.Inf(1), math.Inf(-1)
		lean := 0.0
		for c, k := range p.cells {
			d := (xAt(k%nx)-mx)*ax + (yAt(k/nx)-my)*ay
			lo, hi = math.Min(lo, d-h/2), math.Max(hi, d+h/2)
			// The bore runs square to ax, ay.
			lean += math.Abs(-gx[c]*ay+gy[c]*ax) / math.Sqrt(1+gx[c]*gx[c]+gy[c]*gy[c]) / n
		}
		if hi-lo > holeAcross || lean >= holeSquare {
			return false
		}
		wall := func(dir float64) float64 {
			for d := holeStep; d <= holeWall+1e-9; d += holeStep {
				if f.inside(mx+dir*d*ax, my+dir*d*ay, z) {
					return d
				}
			}
			return math.Inf(1)
		}
		a, b := wall(1), wall(-1)
		return !math.IsInf(a, 1) && !math.IsInf(b, 1) && math.Abs(a-b) <= holeEven
	}
	if !narrow(major+math.Pi/2) && !narrow(major) {
		return false
	}
	for d := 0.5; d <= holeFloor+1e-9; d += 0.5 {
		if f.inside(mx, my, p.zHi-d) {
			return true
		}
	}
	return false
}

// outline measures the part's first layer: the length of its section at
// half a layer above the plate, traced round the contact.
func (f *finder) outline(xs, ys []float64, h float64) float64 {
	x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for i := range xs {
		x0, x1, y0, y1 = math.Min(x0, xs[i]), math.Max(x1, xs[i]), math.Min(y0, ys[i]), math.Max(y1, ys[i])
	}
	x0, x1, y0, y1 = x0-h, x1+h, y0-h, y1+h
	step := math.Max(padOutlineStep, math.Sqrt((x1-x0)*(y1-y0)/padOutlineMost))
	nx, ny := int(math.Ceil((x1-x0)/step))+1, int(math.Ceil((y1-y0)/step))+1
	zc := f.bed + f.o.LayerHeight/2
	solid := make([]bool, nx*ny)
	parallel(ny, func(j int) {
		for i := 0; i < nx; i++ {
			s := f.col(x0+float64(i)*step, y0+float64(j)*step)
			solid[j*nx+i] = len(s) > 0 && s[0].lo <= zc
		}
	})
	edges := 0
	for j := 0; j < ny; j++ {
		for i := 0; i < nx; i++ {
			if i+1 < nx && solid[j*nx+i] != solid[j*nx+i+1] {
				edges++
			}
			if j+1 < ny && solid[j*nx+i] != solid[(j+1)*nx+i] {
				edges++
			}
		}
	}
	// Counted along the raster's axes an outline reads long by up to root
	// two; pi/4 is the average over all headings.
	return float64(edges) * step * math.Pi / 4
}

// thickPad is the pad for a small foot: an ellipse padThick thick that runs
// under the part and follows its underside from just inside it.
func (f *finder) thickPad(mx, my, ang, ra, rb float64) []piece {
	cos, sin := math.Cos(ang), math.Sin(ang)
	rows := int(math.Ceil(2 * rb / padRow))
	wide := 2 * rb / float64(rows)
	strips := make([]piece, rows)
	parallel(rows, func(j int) {
		c := -rb + (float64(j)+0.5)*wide
		reach := ra * math.Sqrt(1-c*c/(rb*rb))
		var secs []section
		for a := -reach; ; a += padStep {
			a = math.Min(a, reach)
			top := padThick
			for _, dc := range [3]float64{-wide / 2, 0, wide / 2} {
				if s := f.col(mx+a*cos-(c+dc)*sin, my+a*sin+(c+dc)*cos); len(s) > 0 {
					top = math.Min(top, math.Max(padThin, s[0].lo-f.bed+padGrab))
				}
			}
			secs = append(secs, section{a, f.bed, a, f.bed + top})
			if a >= reach {
				break
			}
		}
		strips[j] = piece{o: v2.XY(mx-c*sin, my+c*cos), ang: ang, half: wide/2 + 0.005, secs: thinSections(secs)}
	})
	var out []piece
	for _, s := range strips {
		if len(s.secs) > 1 {
			out = append(out, s)
		}
	}
	return out
}
