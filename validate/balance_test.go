package validate_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/snowbldr/fluent-sdfx/solid"
	"github.com/snowbldr/fluent-sdfx/validate"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func atanDeg(d, h float64) float64 { return math.Atan2(d, h) * 180 / math.Pi }

func block(x, y, z float64, at v3.Vec) *solid.Solid {
	return solid.Box(v3.XYZ(x, y, z), 0).Translate(at)
}

// Every expected number here is worked out by hand from the dimensions.
func TestBalanceKnownShapes(t *testing.T) {
	post := block(20, 30, 40, v3.Z(20))
	// A 40x40x10 foot (16000 mm³, x 0) under a 10x10x40 mast (4000 mm³, x 15):
	// x = 4000*15/20000 = 3, z = (16000*5 + 4000*30)/20000 = 10.
	mast := block(40, 40, 10, v3.Z(5)).Union(block(10, 10, 40, v3.XYZ(15, 0, 30)))
	cases := []struct {
		name   string
		s      *solid.Solid
		center v3.Vec
		tip    float64
		toward v3.Vec
	}{
		{"post", post, v3.Z(20), atanDeg(10, 20), v3.Vec{}},
		{"post far from the origin", post.Translate(v3.XYZ(500, -300, 80)), v3.XYZ(500, -300, 100), atanDeg(10, 20), v3.Vec{}},
		{"cylinder", solid.Cylinder(40, 10, 0).Translate(v3.Z(20)), v3.Z(20), atanDeg(10, 20), v3.Vec{}},
		{"mast off to the right", mast, v3.XYZ(3, 0, 10), atanDeg(17, 10), v3.X(1)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := validate.Balance(c.s, 3)
			t.Log(r)
			if r.Center.Sub(c.center).Length() > 0.1 {
				t.Errorf("centre of gravity = %v, want %v", r.Center, c.center)
			}
			validate.RequireNear(t, "tip angle", r.TipDeg, c.tip, 1)
			if c.toward != (v3.Vec{}) && r.Toward.Dot(c.toward) < 0.99 {
				t.Errorf("tips toward %v, want %v", r.Toward, c.toward)
			}
		})
	}
}

// Four corner feet carry a part as if the ground between them were solid.
func TestBalanceBaseSpansSeparateFeet(t *testing.T) {
	table := block(40, 40, 4, v3.Z(12))
	for _, x := range []float64{-17, 17} {
		for _, y := range []float64{-17, 17} {
			table = table.Union(block(6, 6, 12, v3.XYZ(x, y, 6)))
		}
	}
	r := validate.Balance(table, 3)
	t.Log(r)
	validate.RequireNear(t, "tip angle", r.TipDeg, atanDeg(20, r.Center.Z), 1)
}

func TestBalanceFallsOver(t *testing.T) {
	// An arm reaching far past a small foot: x = 40*8000/(8000+1000) = 35.6,
	// and the foot ends at 5.
	crane := block(10, 10, 10, v3.Z(5)).Union(block(80, 10, 10, v3.XYZ(40, 0, 15)))
	r := validate.Balance(crane, 3)
	if r.Stands() || r.TipDeg >= 0 || r.Toward.X < 0.99 {
		t.Errorf("want it to fall toward +X, got %s", r)
	}
}

func TestBalanceBallIsNotStable(t *testing.T) {
	r := validate.Balance(solid.Sphere(20), 3)
	if r.TipDeg > 6 {
		t.Errorf("a ball rolls, but %s", r)
	}
}

func TestBalanceNothing(t *testing.T) {
	if r := validate.BalanceMesh(nil); r.Stands() {
		t.Errorf("nothing cannot stand: %s", r)
	}
}

// failures counts what a helper reported, without failing the real test.
type failures struct {
	testing.TB
	n int
}

func (f *failures) Helper()               {}
func (f *failures) Logf(string, ...any)   {}
func (f *failures) Errorf(string, ...any) { f.n++ }

func TestRequireStable(t *testing.T) {
	post := block(20, 20, 40, v3.Z(20)) // tips at 26.6°
	crane := block(10, 10, 10, v3.Z(5)).Union(block(80, 10, 10, v3.XYZ(40, 0, 15)))
	for _, c := range []struct {
		name string
		s    *solid.Solid
		min  float64
		fail bool
	}{
		{"steady enough", post, 20, false},
		{"not steady enough", post, 30, true},
		{"falls", crane, 0, true},
		{"ball", solid.Sphere(20), 10, true},
	} {
		f := &failures{TB: t}
		validate.RequireStable(f, c.s, 3, c.min)
		if (f.n > 0) != c.fail {
			t.Errorf("%s: reported %d failures, want failure = %v", c.name, f.n, c.fail)
		}
	}
}

func ExampleBalance() {
	// A 20 mm cube: the weight acts 10 mm up and 10 mm in from every edge.
	cube := solid.Box(v3.XYZ(20, 20, 20), 0).BottomAt(0)
	r := validate.Balance(cube, 8)
	fmt.Printf("stands: %v, centre of gravity at z = %.0f, tips at about %.0f degrees\n", r.Stands(), r.Center.Z, r.TipDeg)
	// Output: stands: true, centre of gravity at z = 10, tips at about 45 degrees
}
