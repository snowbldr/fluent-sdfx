package support

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/snowbldr/fluent-sdfx/solid"
	"github.com/snowbldr/fluent-sdfx/validate"
	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	"github.com/snowbldr/sdfx/render"
	"github.com/snowbldr/sdfx/sdf"
)

// tee is a 10 x 10 x 20 stem on the plate under a 40 x 20 x 4 cap: the cap's
// underside at z = 20 overhangs flat for 15 mm each side of the stem.
func tee() *solid.Solid {
	stem := solid.Box(v3.XYZ(10, 10, 20), 0).Translate(v3.Z(10))
	cap := solid.Box(v3.XYZ(40, 20, 4), 0).Translate(v3.Z(22))
	return stem.Union(cap)
}

// insideRuns returns the stretches along from+k*step, k in [0, n), where s
// is material.
func insideRuns(s *solid.Solid, from, step v3.Vec, n int) [][2]float64 {
	var out [][2]float64
	open := false
	for k := 0; k < n; k++ {
		in := validate.Inside(s, from.Add(step.MulScalar(float64(k))))
		d := float64(k) * step.Length()
		switch {
		case in && !open:
			out = append(out, [2]float64{d, d})
			open = true
		case in:
			out[len(out)-1][1] = d
		default:
			open = false
		}
	}
	return out
}

// The kinds of piece, told apart by what the options make them.
func isWall(p piece) bool { return !p.flat && math.Abs(p.half-0.3) < 1e-9 }
func isTine(p piece) bool { return !p.flat && math.Abs(p.half-0.25) < 1e-9 }
func isFoot(p piece) bool { return p.flat && p.z1-p.z0 > 0.3 }
func isPad(p piece) bool  { return p.flat && math.Abs(p.z1-p.z0-0.2) < 1e-9 }

func count(pieces []piece, is func(piece) bool) int {
	n := 0
	for _, p := range pieces {
		if is(p) {
			n++
		}
	}
	return n
}

// slab is a 40 x 20 x 4 plate leaning 30 degrees off level, one long edge on
// the plate: its underside overhangs at 60 degrees and slopes along X.
func slab() *solid.Solid {
	return solid.Box(v3.XYZ(40, 20, 4), 0).RotateY(-30).ZeroZ()
}

func TestLevelCeilingGetsFinsTheShortWayNineApart(t *testing.T) {
	part := tee()
	fins := Fins(part, FinOptions{})
	if fins == nil {
		t.Fatal("a tee's arms overhang at 90 degrees and got no fins")
	}
	// The cap's underside is level, 40 long and 20 wide, so fins run the 20
	// and stand along the 40: 1 mm inside each end and no more than 9 apart,
	// which is six places 7.6 apart. The two that would cross the stem leave
	// 4.65 mm stubs each side of it, too short to stand, so four remain.
	want := []float64{-19, -11.4, 11.4, 19}
	for _, y := range []float64{0, -7.5} {
		runs := insideRuns(fins, v3.XYZ(-22, y, 10), v3.X(0.01), 4400)
		if len(runs) != len(want) {
			t.Fatalf("y=%v: %d fins along the cap, want %d: %v", y, len(runs), len(want), runs)
		}
		for i, r := range runs {
			lo, hi := r[0]-22, r[1]-22
			if w := hi - lo; math.Abs(w-0.6) > 0.03 {
				t.Errorf("y=%v: fin at x=%.2f is %.3f thick, want 0.6", y, (lo+hi)/2, w)
			}
			if c := (lo + hi) / 2; math.Abs(c-want[i]) > 0.03 {
				t.Errorf("y=%v: fin %d is at x=%.2f, want %.1f", y, i, c, want[i])
			}
		}
	}
	// From the plate to a gap under the cap, and no higher: a level ceiling
	// takes no tines.
	b := fins.Bounds()
	if math.Abs(b.Min.Z) > 1e-3 || math.Abs(b.Max.Z-19.8) > 1e-3 {
		t.Errorf("fins span z %.3f..%.3f, want 0..19.8", b.Min.Z, b.Max.Z)
	}
	if n := count(partFins(part, FinOptions{}), isTine); n != 0 {
		t.Errorf("%d tines under a level ceiling, want none: there is nothing to grip sideways", n)
	}
}

// closest returns the smallest distance from fin material to the part, over
// a grid of the given step.
func closest(part, fins *solid.Solid, step float64) (float64, v3.Vec) {
	b := fins.Bounds()
	best, at := math.Inf(1), v3.Vec{}
	for x := b.Min.X; x <= b.Max.X; x += step {
		for y := b.Min.Y; y <= b.Max.Y; y += step {
			for z := b.Min.Z + 0.01; z <= b.Max.Z; z += step {
				p := v3.XYZ(x, y, z)
				if !validate.Inside(fins, p) {
					continue
				}
				if d := validate.At(part, p); d < best {
					best, at = d, p
				}
			}
		}
	}
	return best, at
}

func TestFinsStandOffByTheGap(t *testing.T) {
	for name, part := range map[string]*solid.Solid{"tee": tee(), "slab": slab()} {
		// Without tines or a pad nothing may come nearer the part than the
		// gap: not the face above, not a side beside.
		free := Fins(part, FinOptions{TinePitch: -1, PadMargin: -1})
		if free == nil {
			t.Fatalf("%s: no fins", name)
		}
		d, at := closest(part, free, 0.1)
		if d < 0.2-0.01 {
			t.Errorf("%s: a fin without tines comes within %.3f mm of the part at %v, want at least the 0.2 gap", name, d, at)
		}
		if d > 0.2+0.1 {
			t.Errorf("%s: fins stop %.3f mm short of the part, want the 0.2 gap", name, d)
		}
		if z := free.Bounds().Min.Z; math.Abs(z) > 1e-3 {
			t.Errorf("%s: fins start at z=%.3f, want the plate", name, z)
		}
	}
}

func TestSlopedFaceGetsFinsDownTheSlopeWithOneLayerTines(t *testing.T) {
	part := slab()
	pieces := partFins(part, FinOptions{PadMargin: -1})
	// 20 mm across the slope: fins 1 mm inside each edge and one between.
	var walls []piece
	for _, p := range pieces {
		if isWall(p) {
			walls = append(walls, p)
		}
	}
	if len(walls) != 3 {
		t.Fatalf("%d fins under the slab, want 3", len(walls))
	}
	for _, w := range walls {
		if c := math.Abs(math.Cos(w.ang)); c < 0.999 {
			t.Errorf("a fin runs %.1f degrees off X, want along the slope", math.Acos(c)*180/math.Pi)
		}
		if y := w.world(0, 0, 0).Y; math.Min(math.Abs(y), math.Abs(math.Abs(y)-9)) > 0.01 {
			t.Errorf("a fin stands at y=%.2f, want -9, 0 or 9", y)
		}
	}

	tines := 0
	for _, p := range pieces {
		if !isTine(p) {
			continue
		}
		tines++
		if len(p.secs) != 2 {
			t.Fatalf("a tine has %d sections, want 2", len(p.secs))
		}
		in, out := p.secs[0], p.secs[1]
		// One layer tall, level, on the layer grid counted from the plate.
		if h := in.bh - in.bl; math.Abs(h-0.2) > 1e-9 || in.bl != out.bl || in.bh != out.bh {
			t.Errorf("a tine spans z %.3f..%.3f at the fin and %.3f..%.3f at the part, want one level 0.2 layer", in.bl, in.bh, out.bl, out.bh)
		}
		if k := in.bl / 0.2; math.Abs(k-math.Round(k)) > 1e-6 {
			t.Errorf("a tine's bottom is at z=%.4f, off the 0.2 layer grid", in.bl)
		}
		// It starts inside the fin and ends on the part: air just short of its
		// end, the part just past it.
		mid := (in.bl + in.bh) / 2
		end := (out.al + out.ah) / 2
		if in.al > -0.29 {
			t.Errorf("a tine starts %.2f mm into its fin, want 0.3", -in.al)
		}
		if validate.Inside(part, p.world(end-0.2, mid, 0)) || !validate.Inside(part, p.world(end+0.05, mid, 0)) {
			t.Errorf("a tine's end at %v is not on the part's surface", p.world(end, mid, 0))
		}
	}
	// At least three to a fin, the fewest that grip.
	if tines < 3*len(walls) {
		t.Errorf("%d tines on %d fins, want at least 3 each", tines, len(walls))
	}
	if n := count(partFins(part, FinOptions{TinePitch: -1}), isTine); n != 0 {
		t.Errorf("TinePitch: -1 still made %d tines", n)
	}
}

func TestFootOnlyOnThePlateAndGrowsWithHeight(t *testing.T) {
	part := tee()
	fins := Fins(part, FinOptions{})
	// The fin at x = 19 is 19.8 tall: its flange reaches 12 percent of that,
	// 2.38 mm, each side, and is 0.6 tall.
	if !validate.Inside(fins, v3.XYZ(19-2.2, 0, 0.3)) {
		t.Errorf("no foot 2.2 mm beside a 19.8 mm fin at the plate")
	}
	if validate.Inside(fins, v3.XYZ(19-2.6, 0, 0.3)) {
		t.Errorf("the foot reaches 2.6 mm from a 19.8 mm fin, want 2.38")
	}
	if validate.Inside(fins, v3.XYZ(19-2.2, 0, 0.8)) {
		t.Errorf("the foot is taller than 0.6 mm")
	}
	if validate.Inside(Fins(part, FinOptions{Foot: -1}), v3.XYZ(19-2.2, 0, 0.3)) {
		t.Errorf("Foot: -1 still made a foot")
	}
}

func TestNoOverhangNoFins(t *testing.T) {
	for name, c := range map[string]struct {
		part *solid.Solid
		o    FinOptions
	}{
		"box on the plate":         {solid.Box(v3.XYZ(20, 20, 10), 0).ZeroZ(), FinOptions{}},
		"chamfer on the first lay": {solid.Box(v3.XYZ(20, 20, 10), 0.4).ZeroZ(), FinOptions{}},
		"cone, point up":           {solid.Cone(10, 10, 0.5, 0).ZeroZ(), FinOptions{}},
		"cone at 45, point down":   {solid.Cone(10, 2, 12, 0).ZeroZ(), FinOptions{PadMargin: -1}},
	} {
		if fins := Fins(c.part, c.o); fins != nil {
			t.Errorf("%s: got supports %v, want none", name, fins.Bounds())
		}
	}
}

func TestSmallContactGetsAPadClearOfThePart(t *testing.T) {
	// A cube tipped onto one edge touches the plate along a line.
	part := solid.Box(v3.XYZ(20, 20, 20), 0).RotateY(35).ZeroZ()
	pieces := partFins(part, FinOptions{})
	if count(pieces, isPad) == 0 {
		t.Fatal("a cube on its edge got no pad")
	}
	// Where the edge is.
	edge := math.NaN()
	for x := part.Bounds().Min.X; x <= part.Bounds().Max.X; x += 0.01 {
		if validate.Inside(part, v3.XYZ(x, 0, 0.02)) {
			edge = x
			break
		}
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, p := range pieces {
		if !isPad(p) {
			continue
		}
		if p.z0 != 0 {
			t.Fatalf("a pad strip starts at z=%v, want the plate", p.z0)
		}
		for _, s := range p.secs {
			for _, q := range []v3.Vec{p.world(s.al, s.bl, 0.19), p.world(s.ah, s.bh, 0.19)} {
				lo, hi = math.Min(lo, q.X), math.Max(hi, q.X)
				// One layer of pad, with none of the part's first layer within
				// 0.1 mm of it sideways.
				for _, d := range []v3.Vec{{}, v3.X(0.1), v3.X(-0.1), v3.Y(0.1), v3.Y(-0.1)} {
					if validate.Inside(part, q.Add(d)) {
						t.Fatalf("the pad at %v is within 0.1 mm of the part's first layer", q)
					}
				}
			}
		}
	}
	// It reaches the 4 mm margin past the contact, both sides. The contact
	// is read on a 0.5 mm raster and is up to 0.5 wide itself.
	if edge-lo < 3.75 || edge-lo > 5.25 || hi-edge < 3.75 || hi-edge > 5.25 {
		t.Errorf("the pad spans x %.2f..%.2f around the edge at %.2f, want 3.75 to 5.25 mm each side", lo, hi, edge)
	}
	if n := count(partFins(part, FinOptions{PadMargin: -1}), isPad); n != 0 {
		t.Errorf("PadMargin: -1 still made a pad")
	}
}

func TestThePlateIsWhereThePartStarts(t *testing.T) {
	// A rounded edge tipped down sits above the corner of its own bounding
	// box: by r*(cos35 + sin35 - 1) = 0.785 for a 2 mm round. The pad belongs
	// under the part, not under the box.
	part := solid.Box(v3.XYZ(20, 20, 20), 2).RotateY(35).ZeroZ()
	for _, p := range partFins(part, FinOptions{}) {
		if isPad(p) {
			if math.Abs(p.z0-0.785) > 0.03 {
				t.Errorf("the pad starts at z=%.3f, want 0.785 where the rounded edge is", p.z0)
			}
			return
		}
	}
	t.Fatal("a rounded cube on its edge got no pad")
}

func TestTiltedFaceGetsWedges(t *testing.T) {
	// The fins under a leaning plate follow the slope from the plate up.
	part := slab()
	fins := Fins(part, FinOptions{TinePitch: -1, PadMargin: -1})
	if fins == nil {
		t.Fatal("a face 60 degrees from vertical got no fins")
	}
	b, pb := fins.Bounds(), part.Bounds()
	if b.Max.Z < pb.Max.Z-4-2 {
		t.Errorf("fins reach z=%.2f under a face that rises to about %.2f", b.Max.Z, pb.Max.Z-4)
	}
}

func TestFinStandsOnThePartBelow(t *testing.T) {
	// A shelf over a wider base: the fin under the shelf lands on the base,
	// a gap above it, and has no foot there.
	base := solid.Box(v3.XYZ(40, 20, 5), 0).Translate(v3.Z(2.5))
	post := solid.Box(v3.XYZ(10, 20, 10), 0).Translate(v3.XYZ(-15, 0, 10))
	shelf := solid.Box(v3.XYZ(40, 20, 3), 0).Translate(v3.Z(16.5))
	part := base.Union(post, shelf)
	pieces := partFins(part, FinOptions{})
	fins := solidOf(pieces)
	if fins == nil {
		t.Fatal("a shelf over a base got no fins")
	}
	b := fins.Bounds()
	if math.Abs(b.Min.Z-5.2) > 0.01 || math.Abs(b.Max.Z-14.8) > 0.01 {
		t.Errorf("fins span z %.3f..%.3f, want 5.2..14.8 (a gap off the base and the shelf)", b.Min.Z, b.Max.Z)
	}
	if n := count(pieces, isFoot); n != 0 {
		t.Errorf("%d feet on fins that stand on the part, want none", n)
	}
}

// field builds the raster of a patch whose underside is height(x, y) over
// the cells where it is not NaN.
func field(nx, ny int, h float64, height func(x, y float64) float64) (patch, []cell, func(int) float64) {
	at := func(i int) float64 { return (float64(i) + 0.5) * h }
	cells := make([]cell, nx*ny)
	var p patch
	for k := range cells {
		if z := height(at(k%nx), at(k/nx)); !math.IsNaN(z) {
			cells[k] = cell{need: true, lo: z}
			p.cells = append(p.cells, k)
		}
	}
	return p, cells, at
}

func TestPlanFollowsTheFace(t *testing.T) {
	const h = 0.5
	// Level, 40 along X by 10 along Y: fins run the short way, along Y.
	p, cells, at := field(80, 20, h, func(x, y float64) float64 { return 10 })
	if l := plan(p, cells, 80, h, at, at); l.spokes || math.Abs(math.Sin(l.ang)) < 0.999 {
		t.Errorf("a level 40 x 10 face: fins at %.0f degrees, want along Y", l.ang*180/math.Pi)
	}
	// Rising along X: fins run down it.
	p, cells, at = field(80, 20, h, func(x, y float64) float64 { return 5 + 0.7*x })
	if l := plan(p, cells, 80, h, at, at); l.spokes || math.Cos(l.ang) > -0.999 {
		t.Errorf("a face rising along X: fins at %.0f degrees, want 180 (down the slope)", l.ang*180/math.Pi)
	}
	// A dome: no one way down, every slope through the middle.
	p, cells, at = field(60, 60, h, func(x, y float64) float64 {
		if r := math.Hypot(x-15, y-15); r < 12 {
			return 5 + 0.05*r*r
		}
		return math.NaN()
	})
	l := plan(p, cells, 60, h, at, at)
	if !l.spokes || math.Hypot(l.cx-15, l.cy-15) > 0.5 {
		t.Fatalf("a dome: layout %+v, want spokes from (15, 15)", l)
	}
	// Spokes: a 12.5 mm reach at 9 mm spacing round the rim is nine.
	if n := len(l.lines(p, 60, h, 9, 0, at, at)); n != 9 {
		t.Errorf("%d spokes under a 12.5 mm dome, want 9", n)
	}
}

func TestRowsSitInsideTheEdgesNoMoreThanSpacingApart(t *testing.T) {
	const h = 0.5
	for _, c := range []struct {
		wide float64
		want []float64
	}{
		{8, []float64{4}},                             // narrower than the spacing: one fin down the middle
		{11, []float64{5.5}},                          // 9 between the edge insets: still one
		{12, []float64{1, 6, 11}},                     // 10 between them is two gaps of 5
		{40, []float64{1, 8.6, 16.2, 23.8, 31.4, 39}}, // 38 between the insets is five gaps of 7.6
	} {
		n := int(c.wide / h)
		p, _, at := field(40, n, h, func(x, y float64) float64 { return 10 })
		lines := layout{}.lines(p, 40, h, 9, 0, at, at)
		if len(lines) != len(c.want) {
			t.Fatalf("%v mm wide: %d rows, want %d", c.wide, len(lines), len(c.want))
		}
		for i, l := range lines {
			if math.Abs(l.v-c.want[i]) > 1e-9 {
				t.Errorf("%v mm wide: row %d at %.2f, want %.2f", c.wide, i, l.v, c.want[i])
			}
			if l.ua != 0 || l.ub != 20 {
				t.Errorf("%v mm wide: row %d runs %.2f..%.2f, want the patch's 0..20", c.wide, i, l.ua, l.ub)
			}
		}
	}
}

func TestPieceIsTheSameAsTrianglesAndAsASolid(t *testing.T) {
	// A wall 10 long, 4 tall at one end and 6 at the other, 0.6 thick, turned
	// 30 degrees about (5, 5): volume 10 * 5 * 0.6.
	p := piece{o: v2.XY(5, 5), ang: math.Pi / 6, half: 0.3, secs: []section{{0, 0, 0, 4}, {10, 0, 10, 6}}}
	tris := p.tris()
	shell := make([]sdf.Triangle3, len(tris))
	vol := 0.0
	for i, tri := range tris {
		shell[i] = *tri
		vol += tri[0].Dot(tri[1].Cross(tri[2])) / 6
	}
	if n := render.CountBoundaryEdges(shell); n != 0 {
		t.Errorf("the shell has %d open edges", n)
	}
	if math.Abs(vol-30) > 1e-9 {
		t.Errorf("the shell encloses %.4f mm3 facing out, want 30", vol)
	}
	s := p.solid()
	in := v3.XYZ(5+8*math.Cos(math.Pi/6), 5+8*math.Sin(math.Pi/6), 5.5) // 8 along, under the 5.6 top there
	above := in.Add(v3.Z(0.2))
	beside := v3.XYZ(in.X-0.4*math.Sin(math.Pi/6), in.Y+0.4*math.Cos(math.Pi/6), 2)
	if !validate.Inside(s, in) || validate.Inside(s, above) || validate.Inside(s, beside) {
		t.Errorf("the solid is not the wall the triangles are: in=%v above=%v beside=%v",
			validate.Inside(s, in), validate.Inside(s, above), validate.Inside(s, beside))
	}
	// A flat piece: 10 x 4 on the plate, 0.6 tall.
	f := piece{flat: true, z0: 0, z1: 0.6, secs: []section{{0, -2, 0, 2}, {10, -2, 10, 2}}}
	vol = 0
	for _, tri := range f.tris() {
		vol += tri[0].Dot(tri[1].Cross(tri[2])) / 6
	}
	if math.Abs(vol-24) > 1e-9 {
		t.Errorf("the flat shell encloses %.4f mm3, want 24", vol)
	}
	if fs := f.solid(); !validate.Inside(fs, v3.XYZ(5, 1.9, 0.5)) || validate.Inside(fs, v3.XYZ(5, 1.9, 0.7)) {
		t.Errorf("the flat solid is not 0.6 tall on the plate")
	}
}

// cube returns the 12 triangles of the box lo..hi, facing out.
func cube(lo, hi v3.Vec) []*sdf.Triangle3 {
	p := func(x, y, z int) v3.Vec {
		return v3.XYZ([2]float64{lo.X, hi.X}[x], [2]float64{lo.Y, hi.Y}[y], [2]float64{lo.Z, hi.Z}[z])
	}
	quad := func(a, b, c, d v3.Vec) []*sdf.Triangle3 {
		t1 := v3.Triangle3{a, b, c}.SDF()
		t2 := v3.Triangle3{a, c, d}.SDF()
		return []*sdf.Triangle3{&t1, &t2}
	}
	var out []*sdf.Triangle3
	out = append(out, quad(p(0, 0, 0), p(0, 1, 0), p(1, 1, 0), p(1, 0, 0))...) // bottom
	out = append(out, quad(p(0, 0, 1), p(1, 0, 1), p(1, 1, 1), p(0, 1, 1))...) // top
	out = append(out, quad(p(0, 0, 0), p(1, 0, 0), p(1, 0, 1), p(0, 0, 1))...) // front
	out = append(out, quad(p(0, 1, 0), p(0, 1, 1), p(1, 1, 1), p(1, 1, 0))...) // back
	out = append(out, quad(p(0, 0, 0), p(0, 0, 1), p(0, 1, 1), p(0, 1, 0))...) // left
	out = append(out, quad(p(1, 0, 0), p(1, 1, 0), p(1, 1, 1), p(1, 0, 1))...) // right
	return out
}

func TestMeshColumnReadsACube(t *testing.T) {
	g := newMeshGrid(cube(v3.XYZ(0, 0, 2), v3.XYZ(4, 4, 5)))
	// Off the diagonal, on the diagonal both faces share, on a corner, and
	// outside.
	for _, c := range []struct {
		x, y float64
		in   bool
	}{{1, 3, true}, {2, 2, true}, {0, 0, true}, {4, 4, true}, {5, 2, false}} {
		spans := g.column(c.x, c.y)
		if !c.in {
			if len(spans) != 0 {
				t.Errorf("(%v, %v) is outside the cube and read %v", c.x, c.y, spans)
			}
			continue
		}
		if len(spans) != 1 || spans[0].lo != 2 || spans[0].hi != 5 || spans[0].nz != -1 {
			t.Errorf("(%v, %v): read %v, want one span 2..5 entered through a flat ceiling", c.x, c.y, spans)
		}
	}
}

func TestMeshFinsMatchAHandBuiltTee(t *testing.T) {
	// The tee again, as two overlapping closed shells of triangles.
	tris := append(cube(v3.XYZ(-5, -5, 0), v3.XYZ(5, 5, 21)), cube(v3.XYZ(-20, -10, 20), v3.XYZ(20, 10, 24))...)
	fins := solidOf(meshFins(tris, FinOptions{}))
	if fins == nil {
		t.Fatal("a tee mesh got no fins")
	}
	part := tee()
	if d, at := closest(part, fins, 0.1); d < 0.2-0.01 || d > 0.2+0.1 {
		t.Errorf("mesh fins come within %.3f mm of the part at %v, want the 0.2 gap", d, at)
	}
	if runs := insideRuns(fins, v3.XYZ(-22, 0, 10), v3.X(0.01), 4400); len(runs) != 4 {
		t.Errorf("%d fins along the cap, want 4", len(runs))
	}
}

func TestSTLFileKeepsThePartAndAddsSupportsOnce(t *testing.T) {
	for name, part := range map[string]*solid.Solid{"tee": tee(), "slab": slab()} {
		dir := t.TempDir()
		in, out := filepath.Join(dir, "part.stl"), filepath.Join(dir, "part-fins.stl")
		part.STL(in, 4)
		before, err := render.LoadSTL(in)
		if err != nil {
			t.Fatal(err)
		}
		if err := STLFile(in, out, FinOptions{}); err != nil {
			t.Fatal(err)
		}
		after, err := render.LoadSTL(out)
		if err != nil {
			t.Fatal(err)
		}
		if len(after) <= len(before) {
			t.Fatalf("%s: %d triangles in, %d out: no supports were added", name, len(before), len(after))
		}
		for i, tri := range before {
			if *after[i] != *tri {
				t.Fatalf("%s: triangle %d of the part changed: %v became %v", name, i, *tri, *after[i])
			}
		}
		added := make([]sdf.Triangle3, 0, len(after)-len(before))
		for _, tri := range after[len(before):] {
			added = append(added, *tri)
		}
		if n := render.CountBoundaryEdges(added); n != 0 {
			t.Errorf("%s: the support shells have %d open edges, want closed shells", name, n)
		}

		// Run on its own output, in place: nothing more to support.
		if err := STLFile(out, out, FinOptions{}); err != nil {
			t.Fatal(err)
		}
		again, err := render.LoadSTL(out)
		if err != nil {
			t.Fatal(err)
		}
		if len(again) != len(after) {
			t.Errorf("%s: a second run changed %d triangles to %d, want no change", name, len(after), len(again))
		}
	}
	if err := STLFile(filepath.Join(t.TempDir(), "missing.stl"), filepath.Join(t.TempDir(), "out.stl"), FinOptions{}); err == nil {
		t.Errorf("a missing input file gave no error")
	}
}

func TestSaveFinsSTLWritesOnlyTheSupports(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fins.stl")
	if SaveFinsSTL(solid.Box(v3.XYZ(20, 20, 10), 0).ZeroZ(), path, FinOptions{}) {
		t.Errorf("a box on the plate needs no supports and a file was written")
	}
	if !SaveFinsSTL(tee(), path, FinOptions{}) {
		t.Fatal("no supports written for a tee")
	}
	tris, err := render.LoadSTL(path)
	if err != nil {
		t.Fatal(err)
	}
	// Four fins and their four feet, each a box: 12 triangles apiece.
	if len(tris) != 8*12 {
		t.Errorf("%d triangles, want 96: four fins and four feet", len(tris))
	}
}

func TestWithFinsLeavesASupportedPartAlone(t *testing.T) {
	box := solid.Box(v3.XYZ(20, 20, 10), 0).ZeroZ()
	if WithFins(box, FinOptions{}) != box {
		t.Errorf("a part with no overhang came back changed")
	}
	part := tee()
	both := WithFins(part, FinOptions{})
	if !validate.Inside(both, v3.XYZ(0, 0, 10)) || !validate.Inside(both, v3.XYZ(19, 0, 10)) {
		t.Errorf("WithFins is missing the part or its fins")
	}
}

func TestCurvedUndersideGetsSpokesThatKeepTheGap(t *testing.T) {
	// A ball on the plate: everything below its 45 degree line overhangs,
	// and the fins radiate from under it, following the curve.
	part := solid.Sphere(10).ZeroZ()
	pieces := partFins(part, FinOptions{TinePitch: -1, PadMargin: -1})
	fins := solidOf(pieces)
	if fins == nil {
		t.Fatal("a ball on the plate got no fins")
	}
	if n := count(pieces, isWall); n < 4 {
		t.Errorf("%d fins under a ball, want at least 4 spokes", n)
	}
	if d, at := closest(part, fins, 0.1); d < 0.2-0.02 || d > 0.2+0.1 {
		t.Errorf("fins come within %.3f mm of the ball at %v, want the 0.2 gap", d, at)
	}
	// A fin may carry on past the 45 degree line while the face still leans
	// within 10 degrees of it: up to 10*(1 - cos 55) = 4.26.
	if z := fins.Bounds().Max.Z; z > 4.26 {
		t.Errorf("fins reach z=%.2f, above where the ball leans less than 35 degrees (4.26)", z)
	}
}

func TestMeshColumnReadsShellsThatShareAPlane(t *testing.T) {
	// A fin and its foot both start on the plate: two shells, one plane. The
	// line through both is material up to the taller one's top.
	tris := append(cube(v3.XYZ(0, 0, 0), v3.XYZ(1, 10, 20)), cube(v3.XYZ(-2, 0, 0), v3.XYZ(3, 10, 0.6))...)
	spans := newMeshGrid(tris).column(0.5, 5)
	if len(spans) != 1 || spans[0].lo != 0 || spans[0].hi != 20 {
		t.Errorf("read %v through a fin on its foot, want one span 0..20", spans)
	}
}
