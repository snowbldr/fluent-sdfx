package support

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/snowbldr/fluent-sdfx/solid"
	"github.com/snowbldr/fluent-sdfx/validate"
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

func TestTeeGetsFinsUnderBothArms(t *testing.T) {
	part := tee()
	fins := Fins(part, FinOptions{})
	if fins == nil {
		t.Fatal("a tee's arms overhang at 90 degrees and got no fins")
	}

	// Across one arm, half way up: 20 mm of overhang at 5 mm spacing is four
	// fins, each 0.8 thick, none further than 5 apart or 2.5 from the edge.
	for _, x := range []float64{-12, 12} {
		runs := insideRuns(fins, v3.XYZ(x, -12, 10), v3.Y(0.01), 2400)
		if len(runs) != 4 {
			t.Fatalf("x=%v: %d fins across the arm, want 4: %v", x, len(runs), runs)
		}
		prev := -10.0
		for _, r := range runs {
			lo, hi := r[0]-12, r[1]-12
			if w := hi - lo; math.Abs(w-0.8) > 0.03 {
				t.Errorf("x=%v: fin at y=%.2f is %.3f thick, want 0.8", x, (lo+hi)/2, w)
			}
			if c := (lo + hi) / 2; c-prev > 5.01 {
				t.Errorf("x=%v: %.2f mm between fins at y=%.2f, want at most 5", x, c-prev, c)
			}
			prev = (lo + hi) / 2
		}
		if 10-prev > 2.51 {
			t.Errorf("x=%v: last fin is %.2f from the arm's edge, want at most 2.5", x, 10-prev)
		}
	}

	// Every point under an arm has a fin within half the spacing across,
	// reaching up to just under the gap.
	for x := 5.5; x <= 19.5; x += 1 {
		for y := -9.5; y <= 9.5; y += 1 {
			for _, sx := range []float64{-1, 1} {
				found := false
				for dy := -3.0; dy <= 3.0 && !found; dy += 0.05 {
					found = validate.Inside(fins, v3.XYZ(sx*x, y+dy, 19.7))
				}
				if !found {
					t.Errorf("no fin within 3 mm across of (%.1f, %.1f) just under the arm", sx*x, y)
				}
			}
		}
	}

	// Nothing below the plate, above the overhang or outside the cap.
	b, pb := fins.Bounds(), part.Bounds()
	if b.Min.Z < -1e-6 || b.Max.Z > 20+tinePoke+1e-3 {
		t.Errorf("fins span z %.3f..%.3f, want inside 0..%.2f", b.Min.Z, b.Max.Z, 20+tinePoke)
	}
	if b.Min.X < pb.Min.X || b.Max.X > pb.Max.X || b.Min.Y < pb.Min.Y || b.Max.Y > pb.Max.Y {
		t.Errorf("fins %v reach outside the part's footprint %v", b, pb)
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
	part := tee()
	// Without tines nothing may come nearer the part than the gap: not the
	// cap above, not the stem beside.
	free := Fins(part, FinOptions{TinePitch: -1})
	d, at := closest(part, free, 0.1)
	if d < 0.2-0.01 {
		t.Errorf("a fin without tines comes within %.3f mm of the part at %v, want at least the 0.2 gap", d, at)
	}
	if d > 0.2+0.1 {
		t.Errorf("fins stop %.3f mm short of the part, want the 0.2 gap", d)
	}

	// With tines the fin fuses into the part, and only at the tines: each
	// 14.6 mm fin gets three, 0.6 wide.
	fins := Fins(part, FinOptions{})
	ys := insideRuns(fins, v3.XYZ(12, -12, 10), v3.Y(0.01), 2400)
	y := (ys[0][0]+ys[0][1])/2 - 12
	tines := insideRuns(fins, v3.XYZ(4, y, 20.02), v3.X(0.01), 1700)
	if len(tines) != 3 {
		t.Fatalf("%d tines reach into the part along one fin, want 3: %v", len(tines), tines)
	}
	for _, r := range tines {
		if w := r[1] - r[0]; math.Abs(w-0.6) > 0.03 {
			t.Errorf("tine at x=%.2f is %.3f wide, want 0.6", 4+(r[0]+r[1])/2, w)
		}
	}
}

func TestFootOnlyOnThePlate(t *testing.T) {
	part := tee()
	fins := Fins(part, FinOptions{})
	ys := insideRuns(fins, v3.XYZ(12, -12, 10), v3.Y(0.01), 2400)
	y := (ys[0][0]+ys[0][1])/2 - 12
	beside := v3.XYZ(12, y+1.5, 0.3)
	if !validate.Inside(fins, beside) {
		t.Errorf("no foot 1.5 mm beside the fin at the plate")
	}
	if validate.Inside(fins, v3.XYZ(12, y+1.5, 0.8)) {
		t.Errorf("the foot is taller than 0.6 mm")
	}
	if validate.Inside(Fins(part, FinOptions{Foot: -1}), beside) {
		t.Errorf("Foot: -1 still made a foot")
	}
}

func TestNoOverhangNoFins(t *testing.T) {
	for name, part := range map[string]*solid.Solid{
		"box on the plate":         solid.Box(v3.XYZ(20, 20, 10), 0).ZeroZ(),
		"cone, point up":           solid.Cone(10, 10, 0.5, 0).ZeroZ(),
		"cone at 45, point down":   solid.Cone(10, 2, 12, 0).ZeroZ(),
		"chamfer on the first lay": solid.Box(v3.XYZ(20, 20, 10), 0.4).ZeroZ(),
	} {
		if fins := Fins(part, FinOptions{}); fins != nil {
			t.Errorf("%s: got fins %v, want none", name, fins.Bounds())
		}
	}
}

func TestDirectionTurnsTheFins(t *testing.T) {
	fins := Fins(tee(), FinOptions{Direction: 90})
	// Fins along Y cross a line along X: 15 mm of arm is three of them.
	runs := insideRuns(fins, v3.XYZ(5, 0, 10), v3.X(0.01), 1600)
	if len(runs) != 3 {
		t.Fatalf("%d fins along the arm, want 3: %v", len(runs), runs)
	}
	for _, r := range runs {
		if w := r[1] - r[0]; math.Abs(w-0.8) > 0.03 {
			t.Errorf("fin is %.3f thick along X, want 0.8", w)
		}
	}
}

func TestTiltedFaceGetsWedges(t *testing.T) {
	// A plate leaning 60 degrees from vertical: its underside needs
	// support all the way up, and the fins under it follow the slope.
	part := solid.Box(v3.XYZ(40, 20, 4), 0).RotateY(-30).ZeroZ()
	fins := Fins(part, FinOptions{TinePitch: -1})
	if fins == nil {
		t.Fatal("a face 60 degrees from vertical got no fins")
	}
	if d, at := closest(part, fins, 0.1); d < 0.2-0.01 || d > 0.2+0.1 {
		t.Errorf("fins come within %.3f mm of the sloped face at %v, want the 0.2 gap", d, at)
	}
	if fins.Bounds().Min.Z < -1e-6 {
		t.Errorf("fins go below the plate: %v", fins.Bounds())
	}
}

func TestFinStandsOnThePartBelow(t *testing.T) {
	// A shelf over a wider base: the fin under the shelf lands on the base,
	// a gap above it, and has no foot there.
	base := solid.Box(v3.XYZ(40, 20, 5), 0).Translate(v3.Z(2.5))
	post := solid.Box(v3.XYZ(10, 20, 10), 0).Translate(v3.XYZ(-15, 0, 10))
	shelf := solid.Box(v3.XYZ(40, 20, 3), 0).Translate(v3.Z(16.5))
	part := base.Union(post, shelf)
	fins := Fins(part, FinOptions{TinePitch: -1})
	if fins == nil {
		t.Fatal("a shelf over a base got no fins")
	}
	b := fins.Bounds()
	if math.Abs(b.Min.Z-5.2) > 0.01 || math.Abs(b.Max.Z-14.8) > 0.01 {
		t.Errorf("fins span z %.3f..%.3f, want 5.2..14.8 (a gap off the base and the shelf)", b.Min.Z, b.Max.Z)
	}
}

func TestLayFinsReachesEveryCell(t *testing.T) {
	// A C: a spine with two thin arms, the lines through the middle of the
	// whole patch miss both arms.
	const nu, nv, h, spacing = 40, 40, 0.5, 5.0
	need := make([]bool, nu*nv)
	for j := 0; j < nv; j++ {
		for i := 0; i < nu; i++ {
			need[j*nu+i] = i < 6 || j < 3 || j >= nv-3
		}
	}
	covered := make([]bool, nu*nv)
	for _, l := range layFins(need, nu, nv, h, spacing) {
		j := int(l.v / h)
		for i := l.i0; i <= l.i1; i++ {
			if !l.on[i-l.i0] {
				continue
			}
			for _, step := range []int{1, -1} {
				for d := 0; float64(d)*h <= spacing/2+h; d++ {
					jj := j + d*step
					if jj < 0 || jj >= nv || !need[jj*nu+i] {
						break
					}
					covered[jj*nu+i] = true
				}
			}
		}
	}
	for c, on := range need {
		if on && !covered[c] {
			t.Fatalf("cell (%d, %d) overhangs and is further than %.1f mm across from any fin", c%nu, c/nu, spacing/2+h)
		}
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
	fins := meshFins(tris, FinOptions{TinePitch: -1})
	if fins == nil {
		t.Fatal("a tee mesh got no fins")
	}
	part := tee()
	if d, at := closest(part, fins, 0.1); d < 0.2-0.01 || d > 0.2+0.1 {
		t.Errorf("mesh fins come within %.3f mm of the part at %v, want the 0.2 gap", d, at)
	}
	for _, x := range []float64{-12, 12} {
		if runs := insideRuns(fins, v3.XYZ(x, -12, 10), v3.Y(0.01), 2400); len(runs) != 4 {
			t.Errorf("x=%v: %d fins across the arm, want 4", x, len(runs))
		}
	}
}

func TestSTLFileKeepsThePartAndAddsFinsOnce(t *testing.T) {
	dir := t.TempDir()
	in, out := filepath.Join(dir, "tee.stl"), filepath.Join(dir, "tee-fins.stl")
	tee().STL(in, 4)
	before, err := render.LoadSTL(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := STLFile(in, out, 8, FinOptions{}); err != nil {
		t.Fatal(err)
	}
	after, err := render.LoadSTL(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) <= len(before) {
		t.Fatalf("%d triangles in, %d out: no fins were added", len(before), len(after))
	}
	for i, tri := range before {
		if *after[i] != *tri {
			t.Fatalf("triangle %d of the part changed: %v became %v", i, *tri, *after[i])
		}
	}
	added := make([]sdf.Triangle3, 0, len(after)-len(before))
	for _, tri := range after[len(before):] {
		added = append(added, *tri)
	}
	if n := render.CountBoundaryEdges(added); n != 0 {
		t.Errorf("the fin shell has %d open edges, want a closed shell", n)
	}

	// Run on its own output, in place: nothing more to support.
	if err := STLFile(out, out, 8, FinOptions{}); err != nil {
		t.Fatal(err)
	}
	again, err := render.LoadSTL(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != len(after) {
		t.Errorf("a second run changed %d triangles to %d, want no change", len(after), len(again))
	}

	if err := STLFile(filepath.Join(dir, "missing.stl"), out, 8, FinOptions{}); err == nil {
		t.Errorf("a missing input file gave no error")
	}
}

func TestWithFinsLeavesASupportedPartAlone(t *testing.T) {
	box := solid.Box(v3.XYZ(20, 20, 10), 0).ZeroZ()
	if WithFins(box, FinOptions{}) != box {
		t.Errorf("a part with no overhang came back changed")
	}
	part := tee()
	both := WithFins(part, FinOptions{})
	if !validate.Inside(both, v3.XYZ(0, 0, 10)) || !validate.Inside(both, v3.XYZ(12, -7.5, 10)) {
		t.Errorf("WithFins is missing the part or its fins")
	}
}

func TestCurvedUndersideKeepsTheGap(t *testing.T) {
	// A ball on the plate: everything below its 45 degree line overhangs,
	// and the fins follow the curve.
	part := solid.Sphere(10).ZeroZ()
	fins := Fins(part, FinOptions{TinePitch: -1})
	if fins == nil {
		t.Fatal("a ball on the plate got no fins")
	}
	if d, at := closest(part, fins, 0.1); d < 0.2-0.02 || d > 0.2+0.1 {
		t.Errorf("fins come within %.3f mm of the ball at %v, want the 0.2 gap", d, at)
	}
	// Above the 45 degree line (z > 10 - 10*sin45 = 2.93) the ball holds
	// itself up.
	if z := fins.Bounds().Max.Z; z > 2.93 {
		t.Errorf("fins reach z=%.2f, above where the ball stops overhanging (2.93)", z)
	}
}
