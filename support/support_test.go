package support

import (
	"math"
	"os"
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

// shelf is a 10 x 24 x 20 post with a 40 x 24 x 4 cap out over one side of
// it: a level overhang 30 long and 24 wide, too broad to be a band.
func shelf() *solid.Solid {
	post := solid.Box(v3.XYZ(10, 24, 20), 0).Translate(v3.XYZ(-15, 0, 10))
	return post.Union(solid.Box(v3.XYZ(40, 24, 4), 0).Translate(v3.Z(22)))
}

// slab is a 40 x 20 x 4 plate leaning 30 degrees off level, one long edge on
// the plate: its underside overhangs at 60 degrees and slopes along X.
func slab() *solid.Solid {
	return solid.Box(v3.XYZ(40, 20, 4), 0).RotateY(-30).ZeroZ()
}

func TestLevelCeilingGetsFinsTheShortWayNineApart(t *testing.T) {
	part := shelf()
	fins := Fins(part, FinOptions{})
	if fins == nil {
		t.Fatal("a shelf overhangs at 90 degrees and got no fins")
	}
	// The overhang is level, 30 along X and 24 along Y, so fins run the 24
	// and stand along the 30: 1 mm inside each end and no more than 9 apart,
	// which is five places 7 apart.
	want := []float64{-9, -2, 5, 12, 19}
	for _, y := range []float64{0, -9.5} {
		runs := insideRuns(fins, v3.XYZ(-9.9, y, 10), v3.X(0.01), 3200)
		if len(runs) != len(want) {
			t.Fatalf("y=%v: %d fins along the cap, want %d: %v", y, len(runs), len(want), runs)
		}
		for i, r := range runs {
			lo, hi := r[0]-9.9, r[1]-9.9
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
	part := shelf()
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
func field(nx, ny int, h float64, height func(x, y float64) float64) (patch, func(int) float64) {
	at := func(i int) float64 { return (float64(i) + 0.5) * h }
	p := patch{face: map[int]cell{}}
	for k := range nx * ny {
		if z := height(at(k%nx), at(k/nx)); !math.IsNaN(z) {
			p.face[k] = cell{lo: z}
			p.cells = append(p.cells, k)
		}
	}
	return p, at
}

func TestPlanFollowsTheFace(t *testing.T) {
	const h = 0.5
	// Level, 40 along X by 10 along Y: fins run the short way, along Y.
	p, at := field(80, 20, h, func(x, y float64) float64 { return 10 })
	if l := plan(p, 80, h, at, at); l.spokes || math.Abs(math.Sin(l.ang)) < 0.999 {
		t.Errorf("a level 40 x 10 face: fins at %.0f degrees, want along Y", l.ang*180/math.Pi)
	}
	// Rising along X: fins run down it.
	p, at = field(80, 20, h, func(x, y float64) float64 { return 5 + 0.7*x })
	if l := plan(p, 80, h, at, at); l.spokes || math.Cos(l.ang) > -0.999 {
		t.Errorf("a face rising along X: fins at %.0f degrees, want 180 (down the slope)", l.ang*180/math.Pi)
	}
	// A dome: no one way down, every slope through the middle.
	p, at = field(60, 60, h, func(x, y float64) float64 {
		if r := math.Hypot(x-15, y-15); r < 12 {
			return 5 + 0.05*r*r
		}
		return math.NaN()
	})
	l := plan(p, 60, h, at, at)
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
		p, at := field(40, n, h, func(x, y float64) float64 { return 10 })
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

func TestMeshFinsMatchAHandBuiltShelf(t *testing.T) {
	// The shelf again, as two overlapping closed shells of triangles.
	tris := append(cube(v3.XYZ(-20, -12, 0), v3.XYZ(-10, 12, 21)), cube(v3.XYZ(-20, -12, 20), v3.XYZ(20, 12, 24))...)
	fins := solidOf(meshFins(tris, FinOptions{}))
	if fins == nil {
		t.Fatal("a shelf mesh got no fins")
	}
	part := shelf()
	if d, at := closest(part, fins, 0.1); d < 0.2-0.01 || d > 0.2+0.1 {
		t.Errorf("mesh fins come within %.3f mm of the part at %v, want the 0.2 gap", d, at)
	}
	if runs := insideRuns(fins, v3.XYZ(-9.9, 0, 10), v3.X(0.01), 3200); len(runs) != 5 {
		t.Errorf("%d fins along the cap, want 5", len(runs))
	}
}

func TestSTLFileKeepsThePartAndAddsSupportsOnce(t *testing.T) {
	for name, part := range map[string]*solid.Solid{"tee": tee(), "slab": slab(), "leaning": leaning(30), "ball": solid.Sphere(10).ZeroZ()} {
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
	if !SaveFinsSTL(shelf(), path, FinOptions{}) {
		t.Fatal("no supports written for a shelf")
	}
	tris, err := render.LoadSTL(path)
	if err != nil {
		t.Fatal(err)
	}
	// Five fins and four feet (the fin a millimetre off the post has no room
	// for one), each a box: 12 triangles apiece.
	if len(tris) != 9*12 {
		t.Errorf("%d triangles, want 108: five fins and four feet", len(tris))
	}
}

func TestWithFinsLeavesASupportedPartAlone(t *testing.T) {
	box := solid.Box(v3.XYZ(20, 20, 10), 0).ZeroZ()
	if WithFins(box, FinOptions{}) != box {
		t.Errorf("a part with no overhang came back changed")
	}
	part := shelf()
	both := WithFins(part, FinOptions{})
	if !validate.Inside(both, v3.XYZ(-15, 0, 10)) || !validate.Inside(both, v3.XYZ(19, 0, 10)) {
		t.Errorf("WithFins is missing the part or its fins")
	}
}

func TestCurvedUndersideGetsFinsThatKeepTheGap(t *testing.T) {
	// A ball on the plate: everything below its 45 degree line overhangs,
	// and the fins under it follow the curve.
	part := solid.Sphere(10).ZeroZ()
	pieces := partFins(part, FinOptions{TinePitch: -1, PadMargin: -1})
	fins := solidOf(pieces)
	if fins == nil {
		t.Fatal("a ball on the plate got no fins")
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

// walls returns the fin walls among pieces, and each one's ends in plan.
func walls(pieces []piece) (out []piece, ends [][2]v3.Vec) {
	for _, p := range pieces {
		if isWall(p) {
			out, ends = append(out, p), append(ends, [2]v3.Vec{p.at(0, false, 0), p.at(len(p.secs)-1, false, 0)})
		}
	}
	return out, ends
}

func TestNarrowLedgeGetsOneFinAlongItsMiddle(t *testing.T) {
	// A ledge 8 wide and 44 long, level, out of the side of a post. Across
	// it fins would be six stubs; a strip no wider than 10 takes one line of
	// fin down its middle instead, broken every 30 mm so it pulls out.
	post := solid.Box(v3.XYZ(10, 44, 20), 0).Translate(v3.XYZ(-5, 0, 10))
	part := post.Union(solid.Box(v3.XYZ(8, 44, 4), 0).Translate(v3.XYZ(4, 0, 18)))
	_, ends := walls(partFins(part, FinOptions{PadMargin: -1}))
	if len(ends) != 2 {
		t.Fatalf("%d fins under the ledge, want 2: one line, broken once", len(ends))
	}
	total := 0.0
	for _, e := range ends {
		if math.Abs(e[0].X-4) > 0.1 || math.Abs(e[1].X-4) > 0.1 {
			t.Errorf("a fin runs from x=%.2f to x=%.2f, want along the ledge's middle at x=4", e[0].X, e[1].X)
		}
		l := math.Abs(e[1].Y - e[0].Y)
		if l > 30.6 {
			t.Errorf("a fin is %.1f long, want no more than 30", l)
		}
		total += l
	}
	// 44 of ledge, less a gap at each end and the 1.5 break.
	if total < 40.5 || total > 42.2 {
		t.Errorf("the fins are %.1f long together, want about 42", total)
	}
}

func TestRingGetsFinsRoundThreeQuartersOfIt(t *testing.T) {
	// A disc of radius 20 on a stem of radius 5: the overhang is a ring 15
	// wide. Its fins follow the middle of it, which by area is at
	// (2/3)(20^3 - 5^3)/(20^2 - 5^2) = 14, round three quarters of the way:
	// a closed ring of fin could not be pulled out.
	part := solid.Cylinder(22, 5, 0).Translate(v3.Z(11)).Union(solid.Cylinder(3, 20, 0).Translate(v3.Z(20.5)))
	pieces := partFins(part, FinOptions{PadMargin: -1})
	ws, _ := walls(pieces)
	// Three quarters of 2 pi 14 is 66: two arcs of 30 with a 1.5 break, and
	// at most a short third. Each is one wall that turns with the ring.
	if len(ws) < 2 || len(ws) > 3 {
		t.Fatalf("%d walls under the disc, want 2 or 3 arcs", len(ws))
	}
	total := 0.0
	for _, w := range ws {
		long := 0.0
		for i := range w.secs {
			q := w.at(i, false, 0)
			if r := math.Hypot(q.X, q.Y); math.Abs(r-14) > 0.5 {
				t.Errorf("a fin passes %.2f from the stem's axis, want 14", r)
			}
			// The quarter left open is the last of the turn, from +Y to -X.
			if a := math.Atan2(q.Y, q.X) * 180 / math.Pi; a > 95 && a < 175 {
				t.Errorf("a fin stands at %.0f degrees, in the quarter left open", a)
			}
			if i > 0 {
				long += q.Sub(w.at(i-1, false, 0)).Length()
			}
		}
		if long > 30.6 {
			t.Errorf("an arc is %.1f long, want no more than 30", long)
		}
		total += long
	}
	if total < 58 || total > 66 {
		t.Errorf("the fins are %.1f long together, want about 63", total)
	}
	// One foot under each arc, turning with it. The fins are 18.8 tall, so
	// the foot reaches 0.12 x 18.8 = 2.26 each side: from 11.74 to 16.26 off
	// the axis, all the way along.
	var feet []piece
	for _, p := range pieces {
		if isFoot(p) {
			feet = append(feet, p)
		}
	}
	if len(feet) != len(ws) {
		t.Fatalf("%d feet under %d arcs, want one each", len(feet), len(ws))
	}
	for _, f := range feet {
		for i := range f.secs {
			in, out := f.at(i, false, 0), f.at(i, true, 0)
			ri, ro := math.Hypot(in.X, in.Y), math.Hypot(out.X, out.Y)
			if ri > ro {
				ri, ro = ro, ri
			}
			if math.Abs(ri-11.74) > 0.5 || math.Abs(ro-16.26) > 0.5 {
				t.Errorf("a foot's edges pass %.2f and %.2f from the axis, want 11.74 and 16.26", ri, ro)
			}
		}
	}
}

func TestBentPieceKeepsItsThicknessRoundCorners(t *testing.T) {
	// A wall 2 thick and 5 tall along a line that turns 90 degrees in three
	// steps of 30, each leg 10 long, and a foot 6 wide and 1 tall under it.
	// Mitred, a strip along a bent line covers its width times the line's
	// length exactly: 2 x 5 x 40 = 400 and 6 x 1 x 40 = 240.
	f := &finder{}
	path := [][2]float64{{0, 0}}
	for i := 0; i < 4; i++ {
		a := float64(i) * math.Pi / 6
		last := path[len(path)-1]
		path = append(path, [2]float64{last[0] + 10*math.Cos(a), last[1] + 10*math.Sin(a)})
	}
	f.follow(path)
	sts := []station{{rib{u: 0}, 0}, {rib{u: 10}, 1}, {rib{u: 20}, 2}, {rib{u: 30}, 3}, {rib{u: 40}, 0}}
	var wall, foot []section
	for _, s := range sts {
		wall = append(wall, section{s.u, 0, s.u, 5})
		foot = append(foot, section{s.u, -3, s.u, 3})
	}
	for _, c := range []struct {
		p    piece
		want float64
	}{
		{piece{secs: wall, half: 1, bend: f.frames(sts, 0)}, 400},
		{piece{secs: foot, flat: true, z0: 0, z1: 1, bend: f.frames(sts, 0)}, 240},
	} {
		tris := c.p.tris()
		vol := 0.0
		edges := map[[2][3]float64]int{}
		for _, tr := range tris {
			vol += tr[0].Dot(tr[1].Cross(tr[2])) / 6
			for k := 0; k < 3; k++ {
				a, b := tr[k], tr[(k+1)%3]
				edges[[2][3]float64{{a.X, a.Y, a.Z}, {b.X, b.Y, b.Z}}]++
				edges[[2][3]float64{{b.X, b.Y, b.Z}, {a.X, a.Y, a.Z}}]--
			}
		}
		if math.Abs(vol-c.want) > 1e-6 {
			t.Errorf("the shell holds %.4f mm3, want %v", vol, c.want)
		}
		for e, n := range edges {
			if n != 0 {
				t.Fatalf("the shell is open along %v", e)
			}
		}
		// The field is the same shape: inside at the outside of the second
		// corner, where straight blocks would leave a notch, and not past it.
		s := c.p.solid()
		o, n := c.p.bend[2].o, c.p.bend[2].n
		reach := 1.0
		if c.p.flat {
			reach = 3
		}
		z := 0.5
		in := v3.XYZ(o.X-0.98*reach*n.X, o.Y-0.98*reach*n.Y, z)
		out := v3.XYZ(o.X-1.02*reach*n.X, o.Y-1.02*reach*n.Y, z)
		if !validate.Inside(s, in) || validate.Inside(s, out) {
			t.Errorf("the field's outside corner is not where the shell's is: inside at %v %v, at %v %v", in, validate.Inside(s, in), out, validate.Inside(s, out))
		}
	}
}

// leaning is a 40 x wide x 4 plate tipped up to 30 degrees off upright, one
// edge on the plate: its underside leans without overhanging.
func leaning(wide float64) *solid.Solid {
	return solid.Box(v3.XYZ(40, wide, 4), 0).RotateY(-60).ZeroZ()
}

func isBlade(p piece) bool { return !p.flat && math.Abs(p.half-0.6) < 1e-9 }

func TestBroadLeaningFaceGetsAWedge(t *testing.T) {
	// The underside is 40 up the slope. 20 wide it is 800 mm2 but narrower
	// than 22: no wedge. 30 wide: one, in the middle. 90 wide: the wedges
	// stand 2 mm inside each side, 86 apart, and 86/55 rounds to two.
	for wide, want := range map[float64][]float64{20: nil, 30: {0}, 90: {-43, 43}} {
		part := leaning(wide)
		var got []piece
		for _, p := range partFins(part, FinOptions{PadMargin: -1}) {
			if isBlade(p) {
				got = append(got, p)
			}
		}
		if len(got) != len(want) {
			t.Fatalf("%v wide: %d wedges, want %d", wide, len(got), len(want))
		}
		for i, p := range got {
			if math.Abs(p.o.Y-want[i]) > 0.3 || math.Abs(math.Sin(p.ang)) > 0.01 {
				t.Errorf("%v wide: wedge %d at y=%.2f heading %.0f degrees, want y=%v up the slope along X", wide, i, p.o.Y, p.ang*180/math.Pi, want[i])
			}
			// On the plate, and up to a gap under the face: the face leans
			// 30 degrees, so 0.2 square to it is 0.4 straight down.
			last := p.secs[len(p.secs)-1]
			x := p.world(last.al, 0, 0)
			face := fieldColumn(part, 0.02)(x.X, x.Y)[0].lo
			if last.bl != 0 || math.Abs(face-last.bh-0.4) > 0.03 {
				t.Errorf("%v wide: the wedge's high end spans z %.2f..%.2f under a face at %.2f, want 0 to 0.4 under it", wide, last.bl, last.bh, face)
			}
		}
	}
}

func TestWedgeFootStopsShortOfThePart(t *testing.T) {
	part := leaning(30)
	col := fieldColumn(part, 0.02)
	for _, p := range partFins(part, FinOptions{PadMargin: -1, TinePitch: -1}) {
		if !p.flat || math.Abs(p.z1-p.z0-0.6) > 1e-9 || len(p.secs) != 2 || math.Abs(p.secs[0].bh-3.6) > 1e-9 {
			continue
		}
		// 3 mm past the blade each side, and 3 past its high end. At its low
		// end the part comes down to the plate, and the foot stops where the
		// part is still 0.8 clear of the plate over it.
		lowEnd := p.world(p.secs[0].al, 0, 0)
		if s := col(lowEnd.X, lowEnd.Y); len(s) > 0 && s[0].lo < 0.8 {
			t.Errorf("the foot's low end is under the part at z=%.2f, want at least 0.8 over it", s[0].lo)
		}
		return
	}
	t.Fatal("the wedge has no foot 3.6 mm either side of it")
}

func TestWedgeHeldOnlyByATinedFinNearbyThatGripsLow(t *testing.T) {
	// A face over x, y 0..20 that comes down to z=1.
	fin := func(x, top, tine float64, squat bool) laid {
		return laid{pts: [][3]float64{{x, 10, top}}, tineLow: tine, squat: squat}
	}
	inf := math.Inf(1)
	for name, c := range map[string]struct {
		built []laid
		low   float64
		want  bool
	}{
		"nothing built":                      {nil, 1, false},
		"a tined fin under it, gripping low": {[]laid{fin(10, 12, 3, false)}, 1, true},
		"within 8 mm of it":                  {[]laid{fin(27, 12, 3, false)}, 1, true},
		"further off":                        {[]laid{fin(29, 12, 3, false)}, 1, false},
		"a fin without tines":                {[]laid{fin(10, 12, inf, false)}, 1, false},
		"a squat fin":                        {[]laid{fin(10, 12, 3, true)}, 1, false},
		"gripped only high, face comes low":  {[]laid{fin(10, 12, 9, false)}, 1, false},
		"gripped only high, face stays high": {[]laid{fin(10, 12, 9, false)}, 7, true},
	} {
		if got := wedgeHeld(c.built, 0, 0, 20, 0, 20, c.low); got != c.want {
			t.Errorf("%s: held=%v, want %v", name, got, c.want)
		}
	}
}

func TestSmallBoreIsLeftToBridge(t *testing.T) {
	// A level bore through a block. Up to 6 mm across its ceiling bridges
	// and a fin in it could never be pulled out; wider, it gets its fin,
	// standing on the bore's own floor.
	for d, want := range map[float64]bool{4: false, 6: false, 7: true, 12: true} {
		part := solid.Box(v3.XYZ(20, 20, 20), 0).ZeroZ().Cut(solid.Cylinder(30, d/2, 0).RotateX(90).Translate(v3.Z(10)))
		ws, _ := walls(partFins(part, FinOptions{}))
		if (len(ws) > 0) != want {
			t.Errorf("a %v mm bore got %d fins, want fins: %v", d, len(ws), want)
		}
		for _, w := range ws {
			if w.secs[0].bl < 10-d/2 {
				t.Errorf("a %v mm bore's fin starts at z=%.2f, below the bore's floor", d, w.secs[0].bl)
			}
		}
	}
}

func TestSmallFootGetsTheThickPad(t *testing.T) {
	// A ball touches the plate at a point: its first layer, at z=0.1, is a
	// circle of radius 1.41, 8.9 mm round, under the 20 a one-layer pad
	// needs to hold on to. It gets the pad 0.5 thick that runs under it and
	// stops 0.05 inside its underside.
	ball := solid.Sphere(10).ZeroZ()
	pieces := partFins(ball, FinOptions{})
	if n := count(pieces, isPad); n != 0 {
		t.Fatalf("a ball got %d strips of one-layer pad, want the thick pad", n)
	}
	pad := solidOf(pieces)
	for _, c := range []struct {
		p    v3.Vec
		want bool
		why  string
	}{
		{v3.XYZ(2, 0, 0.2), true, "under the ball 2 mm out its underside is at 0.202, so the pad reaches 0.252"},
		{v3.XYZ(2, 0, 0.3), false, "and no higher"},
		{v3.XYZ(0, 0, 0.03), true, "under the point of contact it is still 0.05 thick"},
		{v3.XYZ(6, 0, 0.45), true, "beside the ball it is 0.5 thick"},
		{v3.XYZ(6, 0, 0.55), false, "and no thicker"},
		{v3.XYZ(7.3, 0, 0.2), false, "it stops 4 mm past the contact, which is 2.65 out"},
	} {
		if validate.Inside(pad, c.p) != c.want {
			t.Errorf("pad at %v: inside=%v, want %v: %s", c.p, !c.want, c.want, c.why)
		}
	}
}

func TestSmallPatchIsLeftToTheFillPass(t *testing.T) {
	// A nub out of the side of a post. 3 x 3 is 9 mm2: left to bridge.
	// 3.4 x 3.4 is 11.6: too small for rows, but the fill pass takes on 10
	// and up, with one short fin.
	for size, want := range map[float64]int{3: 0, 3.4: 1} {
		post := solid.Box(v3.XYZ(10, 10, 20), 0).Translate(v3.XYZ(-5, 0, 10))
		part := post.Union(solid.Box(v3.XYZ(size, size, 3), 0).Translate(v3.XYZ(size/2, 0, 15)))
		ws, ends := walls(partFins(part, FinOptions{}))
		if len(ws) != want {
			t.Fatalf("a %v mm nub got %d fins, want %d", size, len(ws), want)
		}
		for _, e := range ends {
			if l := math.Hypot(e[1].X-e[0].X, e[1].Y-e[0].Y); l < 2 {
				t.Errorf("the fill fin is %.2f long, want at least 2", l)
			}
		}
	}
}

func isRib(p piece) bool { return !p.flat && math.Abs(p.half-0.5) < 1e-9 }

func TestTallFinGetsAPairOfRibs(t *testing.T) {
	// A ledge 8 wide and 30 long high on a post: one fin along its middle,
	// 0.6 thick and as tall as the ledge is high.
	ledge := func(tall float64) *solid.Solid {
		post := solid.Box(v3.XYZ(10, 30, tall+4), 0).Translate(v3.XYZ(-5, 0, tall/2+2))
		return post.Union(solid.Box(v3.XYZ(8, 30, 4), 0).Translate(v3.XYZ(4, 0, tall+2)))
	}
	// Up to 100 mm it stands alone.
	if n := count(partFins(ledge(60), FinOptions{PadMargin: -1}), isRib); n != 0 {
		t.Errorf("a 60 mm fin got %d ribs, want none", n)
	}
	// 126 high, the fin is 125.8 tall and under 30 long: one pair of ribs at
	// its middle, to 85 percent of its height. The one away from the post
	// reaches 12 percent of the height, 15.1; the one toward it has 4 mm to
	// the post and is halved until it fits.
	var ribs []piece
	for _, p := range partFins(ledge(126), FinOptions{PadMargin: -1}) {
		if isRib(p) {
			ribs = append(ribs, p)
		}
	}
	if len(ribs) != 2 {
		t.Fatalf("a 125.8 mm fin got %d ribs, want 2", len(ribs))
	}
	for _, r := range ribs {
		in, out := r.secs[0], r.secs[1]
		if math.Abs(r.o.X-4) > 0.1 || math.Abs(r.o.Y) > 0.6 || math.Abs(math.Sin(r.ang)) > 0.01 {
			t.Errorf("a rib starts at (%.2f, %.2f) heading %.0f degrees, want off the fin's middle at (4, 0), square to it", r.o.X, r.o.Y, r.ang*180/math.Pi)
		}
		if math.Abs(in.bh-0.85*125.8) > 0.05 {
			t.Errorf("a rib rises to %.2f at the fin, want 85 percent of 125.8", in.bh)
		}
		away := math.Cos(r.ang) > 0
		if away && math.Abs(out.al-0.12*125.8) > 0.05 {
			t.Errorf("the rib away from the post reaches %.2f, want 15.1", out.al)
		}
		if !away && (out.al < 1.5 || out.al > 4-0.35) {
			t.Errorf("the rib toward the post reaches %.2f, want 1.5 to 3.65", out.al)
		}
	}
}

func isBrace(p piece) bool { return !p.flat && p.half > 0.7 && len(p.secs) == 2 }

func TestSwayBracesStandSquareToATallPartsSides(t *testing.T) {
	post := solid.Box(v3.XYZ(10, 30, 80), 0).ZeroZ()
	if got := Fins(post, FinOptions{}); got != nil {
		t.Fatalf("a plain post got supports without asking for braces")
	}
	pieces := partFins(post, FinOptions{SwayBraces: true})
	var braces []piece
	for _, p := range pieces {
		if isBrace(p) {
			braces = append(braces, p)
		}
	}
	if len(braces) != 4 {
		t.Fatalf("%d braces round a post, want one on each of its four sides", len(braces))
	}
	seen := map[int]bool{}
	for _, b := range braces {
		deg := (int(math.Round(b.ang*180/math.Pi)) + 360) % 360
		seen[deg] = true
		in, out := b.secs[0], b.secs[1]
		// The sides are 5 and 15 from the axis. A brace stops 1 mm under the
		// top, so it is 79 tall: 1.2 + 0.004 x 79 thick, its inner edge a gap
		// off the side, 15 percent of its height deep at the plate, 4 at its top.
		face := 5.0
		if deg == 90 || deg == 270 {
			face = 15
		}
		if math.Abs(2*b.half-1.516) > 1e-6 {
			t.Errorf("brace at %d degrees is %.3f thick, want 1.516", deg, 2*b.half)
		}
		if math.Abs(in.al-face-0.2) > 0.02 || math.Abs(in.ah-face-0.2) > 0.02 {
			t.Errorf("brace at %d degrees: inner edge %.3f..%.3f from the axis, want %.1f", deg, in.al, in.ah, face+0.2)
		}
		if math.Abs(in.bh-79) > 1e-6 || math.Abs(out.al-in.al-0.15*79) > 0.02 || math.Abs(out.ah-in.ah-4) > 0.02 {
			t.Errorf("brace at %d degrees: %.2f tall, %.2f deep at the plate and %.2f at the top, want 79, 11.85 and 4", deg, in.bh, out.al-in.al, out.ah-in.ah)
		}
	}
	for _, deg := range []int{0, 90, 180, 270} {
		if !seen[deg] {
			t.Errorf("no brace facing %d degrees", deg)
		}
	}
	// Tined every 6 mm from just over the foot to just under the top: 13
	// rows a brace, each one layer, ending on the post.
	tines := 0
	for _, p := range pieces {
		if isTine(p) {
			tines++
			end := p.world(p.secs[1].al-0.05, p.secs[0].bl+0.1, 0)
			past := p.world(p.secs[1].al+0.05, p.secs[0].bl+0.1, 0)
			if validate.Inside(post, end) || !validate.Inside(post, past) {
				t.Errorf("a brace tine's end at %v is not on the post's surface", end)
			}
		}
	}
	if tines != 4*13 {
		t.Errorf("%d tines on four braces, want 13 each", tines)
	}
	if got := Fins(solid.Box(v3.XYZ(10, 30, 25), 0).ZeroZ(), FinOptions{SwayBraces: true}); got != nil {
		t.Errorf("a part 25 mm tall got braces, want none under 30")
	}
}

func TestHighArmOutOfAnUprightGetsFinsFromThePlate(t *testing.T) {
	// An upside-down L: a 10 x 25 x 35 upright with a 20 x 25 x 5 arm out of
	// its top, the arm's underside 30 above the plate. Nothing hangs off the
	// upright: the arm's supports all stand on the plate. The underside is
	// level, 20 along X and 25 along Y, so fins run the 20 and stand along the
	// 25: 1 mm inside each edge and no more than 9 apart, four of them.
	part := solid.Box(v3.XYZ(10, 25, 35), 0).Translate(v3.XYZ(-5, 0, 17.5)).Union(solid.Box(v3.XYZ(20, 25, 5), 0).Translate(v3.XYZ(10, 0, 32.5)))
	pieces := partFins(part, FinOptions{PadMargin: -1})
	for _, p := range pieces {
		low := p.z0
		if !p.flat {
			low = math.Inf(1)
			for _, s := range p.secs {
				low = math.Min(low, math.Min(s.bl, s.bh))
			}
		}
		if math.Abs(low) > 1e-9 {
			t.Errorf("a support starts at z=%.2f, want every one on the plate", low)
		}
	}
	ws, ends := walls(pieces)
	want := []float64{-11.5, -11.5 + 23.0/3, 11.5 - 23.0/3, 11.5}
	if len(ws) != len(want) {
		t.Fatalf("%d fins under the arm, want %d", len(ws), len(want))
	}
	for i, e := range ends {
		if math.Abs(e[0].Y-want[i]) > 0.05 || math.Abs(e[1].Y-want[i]) > 0.05 {
			t.Errorf("fin %d runs from y=%.2f to y=%.2f, want along X at y=%.2f", i, e[0].Y, e[1].Y, want[i])
		}
		if top := ws[i].secs[0].bh; math.Abs(top-29.8) > 0.01 {
			t.Errorf("fin %d reaches z=%.2f, want a gap under the arm at 29.8", i, top)
		}
	}
}

// pocketed is a wall thick x 40 x 40 with a pocket 20 wide and tall high cut
// deep into its +X face, floor at z = 15.
func pocketed(thick, deep, tall float64) *solid.Solid {
	wall := solid.Box(v3.XYZ(thick, 40, 40), 0).ZeroZ()
	return wall.Cut(solid.Box(v3.XYZ(deep+1, 20, tall), 0).Translate(v3.XYZ(thick/2-deep/2+0.5, 0, 15+tall/2)))
}

func TestPocketCeilingGetsAFinOnThePocketFloor(t *testing.T) {
	// Without the option the ceiling's fin stands on the pocket's floor.
	fins := Fins(pocketed(10, 6, 10), FinOptions{PadMargin: -1})
	if fins == nil {
		t.Fatal("no fins under the pocket's ceiling")
	}
	if z := fins.Bounds().Min.Z; math.Abs(z-15.2) > 0.01 {
		t.Errorf("the fins start at z=%.2f, want a gap above the pocket's floor at 15", z)
	}
}

func TestOnPlateOnlyLeansAFinIntoAPocket(t *testing.T) {
	// The pocket is 6 deep and 10 tall: its mouth is at x = 5, its floor at
	// z = 15, its ceiling at z = 25. The fins stand on the plate in front of
	// the wall, 0.35 off its face, and lean in at 45 degrees, 0.35 clear of
	// the floor's front edge: underside at z = 15 + 0.35 sqrt 2 + (5 - x).
	part := pocketed(10, 6, 10)
	pieces := partFins(part, FinOptions{PadMargin: -1, OnPlateOnly: true})
	fins := solidOf(pieces)
	if fins == nil {
		t.Fatal("no fins under the pocket's ceiling")
	}
	// 20 wide: three fin lines, 1 inside each side and one between, at
	// y = -9, 0 and 9. The middle one stands on the plate; the two beside it
	// are its branches (TestOnPlateOnlyForksOneFinUnderAWidePocket).
	ws, _ := walls(pieces)
	stand := 0
	for _, w := range ws {
		low := math.Inf(1)
		for _, s := range w.secs {
			low = math.Min(low, s.bl)
		}
		switch {
		case w.tilt == 0 && math.Abs(low) > 1e-6:
			t.Errorf("an upright fin starts at z=%.2f, want it on the plate", low)
		case w.tilt == 0:
			stand++
		}
	}
	if stand != 1 {
		t.Errorf("%d fins stand on the plate, want 1", stand)
	}
	for _, c := range []struct {
		at   v3.Vec
		want bool
		what string
	}{
		{v3.XYZ(7, 0, 1), true, "on the plate in front of the wall"},
		{v3.XYZ(5.5, 0, 20), true, "beside the wall's face"},
		{v3.XYZ(5.2, 0, 10), false, "within 0.35 of the wall's face"},
		{v3.XYZ(2, 0, 24.5), true, "under the ceiling"},
		{v3.XYZ(-0.5, 0, 24.5), true, "under the back of the ceiling"},
		{v3.XYZ(2, 0, 18.8), true, "just above the leaning underside (18.49)"},
		{v3.XYZ(2, 0, 18.2), false, "just below the leaning underside (18.49)"},
		{v3.XYZ(2, 0, 15.5), false, "on the pocket's floor"},
	} {
		if got := validate.Inside(fins, c.at); got != c.want {
			t.Errorf("fin at %v (%s): %v, want %v", c.at, c.what, got, c.want)
		}
	}
	if d, at := closest(part, fins, 0.1); d < 0.2-0.02 {
		t.Errorf("fins come within %.3f mm of the part at %v, want at least the 0.2 gap", d, at)
	}
}

func TestTiltedPieceIsTheSameAsAMeshAndAsAField(t *testing.T) {
	// A sheet 10 long, from z = 2 to z = 8, 0.6 thick, that moves 1 mm
	// across (+Y) for every mm of height from none at z = 2. Tilting does not
	// change a level cut, so its volume is 10 x 6 x 0.6 = 36.
	p := piece{secs: []section{{0, 2, 0, 8}, {10, 2, 10, 8}}, half: 0.3, tilt: 1, tiltAt: 2}
	tris := p.tris()
	edges := map[[2][3]float64]int{}
	vol := 0.0
	for _, tr := range tris {
		vol += tr[0].Dot(tr[1].Cross(tr[2])) / 6
		for k := 0; k < 3; k++ {
			a, b := tr[k], tr[(k+1)%3]
			edges[[2][3]float64{{a.X, a.Y, a.Z}, {b.X, b.Y, b.Z}}]++
			edges[[2][3]float64{{b.X, b.Y, b.Z}, {a.X, a.Y, a.Z}}]--
		}
	}
	for e, n := range edges {
		if n != 0 {
			t.Fatalf("the shell is open at edge %v", e)
		}
	}
	if math.Abs(vol-36) > 1e-6 {
		t.Errorf("mesh volume %.4f, want 36", vol)
	}
	field := p.solid()
	for _, c := range []struct {
		at   v3.Vec
		want bool
		what string
	}{
		{v3.XYZ(5, 0, 2.2), true, "at the foot of the tilt"},
		{v3.XYZ(5, 3, 5), true, "half way up, 3 across"},
		{v3.XYZ(5, 5.8, 7.8), true, "near the top, 5.8 across"},
		{v3.XYZ(5, 0, 5), false, "half way up, where an upright sheet would be"},
		{v3.XYZ(5, 3.45, 5), false, "0.45 off the sheet's middle"},
		{v3.XYZ(5, 2.55, 5), false, "0.45 off the sheet's middle, the other side"},
		{v3.XYZ(5, 3.2, 5), true, "0.2 off the sheet's middle"},
		{v3.XYZ(5, -3, 5), false, "tilted the other way"},
		{v3.XYZ(5, 6.2, 8.2), false, "above the top"},
		{v3.XYZ(-0.2, 3, 5), false, "past the end"},
	} {
		if got := validate.Inside(field, c.at); got != c.want {
			t.Errorf("field at %v (%s): %v, want %v", c.at, c.what, got, c.want)
		}
	}
}

func TestOnPlateOnlyForksOneFinUnderAWidePocket(t *testing.T) {
	// The pocket of the test above: mouth at x = 5, 20 wide, floor at 15,
	// ceiling at 25, fin lines at y = -9, 0 and 9. One fin stands on the
	// plate, at y = 0. A branch leaves it each side at 45 degrees and has its
	// top edge under the ceiling (24.8) on the line beside: so it crosses the
	// trunk at 24.8 - 9 = 15.8 and is at z = 15.8 + |y| between.
	part := pocketed(10, 6, 10)
	pieces := partFins(part, FinOptions{PadMargin: -1, OnPlateOnly: true})
	fins := solidOf(pieces)
	if fins == nil {
		t.Fatal("no fins under the pocket's ceiling")
	}
	for _, c := range []struct {
		at   v3.Vec
		want bool
		what string
	}{
		{v3.XYZ(7, 0, 1), true, "the trunk on the plate"},
		{v3.XYZ(7, 9, 1), false, "the plate under the +Y line"},
		{v3.XYZ(7, -9, 1), false, "the plate under the -Y line"},
		{v3.XYZ(5.5, 9, 10), false, "beside the wall under the +Y line"},
		{v3.XYZ(3, 9, 24.6), true, "under the ceiling on the +Y line"},
		{v3.XYZ(3, -9, 24.6), true, "under the ceiling on the -Y line"},
		{v3.XYZ(0.5, 9, 24.6), true, "under the ceiling on the +Y line, 4.5 in"},
		{v3.XYZ(4.5, 4.5, 20.3), true, "the +Y branch half way out"},
		{v3.XYZ(4.5, -4.5, 20.3), true, "the -Y branch half way out"},
		{v3.XYZ(4.5, 4.5, 21.2), false, "above the +Y branch half way out"},
		{v3.XYZ(4.5, 4.5, 19.4), false, "below the +Y branch half way out"},
		{v3.XYZ(4.5, 4.5, 24.6), false, "under the ceiling between the lines"},
		{v3.XYZ(3, 9, 15.5), false, "on the pocket's floor"},
		{v3.XYZ(6, 2, 17.8), true, "the branch's root on the trunk, in front of the wall"},
	} {
		if got := validate.Inside(fins, c.at); got != c.want {
			t.Errorf("fin at %v (%s): %v, want %v", c.at, c.what, got, c.want)
		}
	}
	// No sheet tilts flatter than 45 degrees, and each starts on the trunk.
	n := 0
	for _, p := range pieces {
		if p.tilt == 0 {
			continue
		}
		n++
		if math.Abs(math.Abs(p.tilt)-1) > 1e-9 {
			t.Errorf("a branch moves %.3f mm across per mm of height, want 1", p.tilt)
		}
		if math.Abs(p.tiltAt-15.8) > 0.01 {
			t.Errorf("a branch leaves the trunk at z=%.2f, want 15.8", p.tiltAt)
		}
	}
	if n < 2 {
		t.Errorf("%d branch sheets, want one each side at least", n)
	}
	if d, at := closest(part, fins, 0.1); d < 0.2-0.02 {
		t.Errorf("fins come within %.3f mm of the part at %v, want at least the 0.2 gap", d, at)
	}
}

func TestOnPlateOnlyForksToALineWithNoPlateOfItsOwn(t *testing.T) {
	// The same pocket, with a bar 3 tall on the plate from the wall 30 out
	// in front of the middle fin line. That line's own fin has nowhere to
	// stand: it is carried from a fin beside it, over the bar.
	bar := solid.Box(v3.XYZ(30, 6, 3), 0).Translate(v3.XYZ(20, 0, 1.5))
	part := pocketed(10, 6, 10).Union(bar)
	fins := Fins(part, FinOptions{PadMargin: -1, OnPlateOnly: true})
	if fins == nil {
		t.Fatal("no fins under the pocket's ceiling")
	}
	for _, c := range []struct {
		at   v3.Vec
		want bool
		what string
	}{
		{v3.XYZ(3, 0, 24.6), true, "under the ceiling on the middle line"},
		{v3.XYZ(3, 9, 24.6), true, "under the ceiling on the +Y line"},
		{v3.XYZ(3, -9, 24.6), true, "under the ceiling on the -Y line"},
		{v3.XYZ(7, 9, 1), true, "the +Y fin on the plate"},
		{v3.XYZ(7, 0, 3.5), false, "on the bar"},
		{v3.XYZ(7, 0, 10), false, "over the bar, where the middle fin would stand"},
		{v3.XYZ(3, 0, 15.5), false, "on the pocket's floor"},
	} {
		if got := validate.Inside(fins, c.at); got != c.want {
			t.Errorf("fin at %v (%s): %v, want %v", c.at, c.what, got, c.want)
		}
	}
	if d, at := closest(part, fins, 0.1); d < 0.2-0.02 {
		t.Errorf("fins come within %.3f mm of the part at %v, want at least the 0.2 gap", d, at)
	}
}

func TestOnPlateOnlyLeavesBareWhatItCannotReach(t *testing.T) {
	// A pocket 20 deep and 5 tall: from 0.35 in front of the mouth at
	// x = 12.5 the underside starts at 15.49 - 0.35 and climbs 1 per mm, and
	// the fin stops where less than 0.6 of wall is left under its top at
	// 24.8 - 5 = 19.8: 4.06 in from where it starts, about x = 8.8. Past
	// that the ceiling is bare, and nothing stands on the floor.
	part := pocketed(25, 20, 5)
	fins := Fins(part, FinOptions{PadMargin: -1, OnPlateOnly: true})
	if fins == nil {
		t.Fatal("no fins at the pocket's mouth")
	}
	for _, c := range []struct {
		at   v3.Vec
		want bool
		what string
	}{
		{v3.XYZ(11.5, 0, 19.5), true, "under the ceiling near the mouth"},
		{v3.XYZ(7, 0, 19.5), false, "under the ceiling past the fin's reach"},
		{v3.XYZ(0, 0, 19.5), false, "under the ceiling deep in the pocket"},
		{v3.XYZ(0, 0, 15.5), false, "on the pocket's floor"},
	} {
		if got := validate.Inside(fins, c.at); got != c.want {
			t.Errorf("fin at %v (%s): %v, want %v", c.at, c.what, got, c.want)
		}
	}
	// A pocket with no way out to the plate gets nothing at all.
	closed := solid.Box(v3.XYZ(30, 40, 40), 0).ZeroZ().Cut(solid.Box(v3.XYZ(10, 20, 10), 0).Translate(v3.Z(20)))
	if got := Fins(closed, FinOptions{PadMargin: -1, OnPlateOnly: true}); got != nil {
		t.Errorf("a closed pocket got supports with OnPlateOnly")
	}
}

func TestOnPlateOnlyChangesNothingWhereFinsAlreadyStandOnThePlate(t *testing.T) {
	for name, part := range map[string]*solid.Solid{"shelf": shelf(), "slab": slab(), "tee": tee()} {
		a := trisOf(partFins(part, FinOptions{}))
		b := trisOf(partFins(part, FinOptions{OnPlateOnly: true}))
		if len(a) != len(b) {
			t.Errorf("%s: %d triangles with OnPlateOnly, %d without", name, len(b), len(a))
		}
	}
}

// Two shelves off one post, one straight above the other. The upper one has
// the lower one's top under it, 11 mm down.
func TestAShelfAboveAShelfGetsFinsToo(t *testing.T) {
	post := solid.Box(v3.XYZ(10, 24, 36), 0).Translate(v3.XYZ(-15, 0, 18))
	shelf := solid.Box(v3.XYZ(40, 24, 4), 0)
	part := post.Union(shelf.Translate(v3.Z(22)), shelf.Translate(v3.Z(37)))
	fins := Fins(part, FinOptions{})
	if fins == nil {
		t.Fatal("no fins")
	}
	for _, z := range []float64{19, 34} {
		if runs := insideRuns(fins, v3.XYZ(5, -12, z), v3.Y(0.05), 480); len(runs) == 0 {
			t.Errorf("no fin under the shelf at z = %.0f", z+1)
		}
	}
}

func TestSavedFilesKeepOrdinaryPermissions(t *testing.T) {
	dir := t.TempDir()
	// What this process gives any new file, umask and all.
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	mode := func(path string) os.FileMode {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return st.Mode().Perm()
	}
	part, path := tee(), filepath.Join(dir, "part.stl")
	SaveSTL(part, path, 1, FinOptions{})
	if got, want := mode(path), mode(plain); got != want {
		t.Errorf("SaveSTL wrote a file with mode %o, want %o like any new file", got, want)
	}
	// Rewritten in place, a file keeps the mode it had.
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := STLFile(path, path, FinOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := mode(path); got != 0o640 {
		t.Errorf("STLFile in place changed the mode from 640 to %o", got)
	}
}

func TestNoFeetMeansNoneUnderRibsEither(t *testing.T) {
	part := solid.Box(v3.XYZ(10, 24, 110), 0).Translate(v3.XYZ(-15, 0, 55)).
		Union(solid.Box(v3.XYZ(40, 24, 4), 0).Translate(v3.Z(112)))
	pieces := partFins(part, FinOptions{Foot: -1, PadMargin: -1})
	if len(pieces) == 0 {
		t.Fatal("no fins")
	}
	if n := count(pieces, func(p piece) bool { return p.flat }); n != 0 {
		t.Errorf("Foot: -1 left %d flat pieces on the plate, want none", n)
	}
}
