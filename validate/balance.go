// Balance: where a part's weight acts, what it rests on, and how far it can
// lean before it goes over.
//
// A part standing on z = its lowest point falls over when its centre of
// gravity passes outside the outline of its contact points, stretched tight
// like a rubber band round them (their convex hull: a tripod is as steady as
// the triangle between its feet). Leaning tips the part about one edge of that
// outline, and it goes at atan(d/h), where d is how far inside the edge the
// centre of gravity sits and h is how high it is above the ground. The
// weakest edge decides. Meshing bevels a sharp base edge by a fraction of a
// cell, so the angle reads slightly low, never high.
//
// The material is taken as solid and even. Sparse infill moves the real
// centre of gravity toward the heavier skin and the solid layers, and a
// hollow or two-material part can sit well away from this answer.

package validate

import (
	"fmt"
	"math"
	"sort"
	"testing"

	"github.com/snowbldr/fluent-sdfx/mesh"
	"github.com/snowbldr/fluent-sdfx/render"
	"github.com/snowbldr/fluent-sdfx/solid"
	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

// contactTol is how far above the lowest point still counts as touching the
// ground, in mm. It is well above meshing noise on a flat base and well below
// one print layer, so a foot one layer short is not counted. A ball gets a
// small false footprint from it (a 20 mm radius reads as tipping at 4 degrees).
const contactTol = 0.05

// BalanceReport says how a part stands on its lowest point, in the solid's
// current frame with Z up. Rotate the part into the pose it will sit in first.
type BalanceReport struct {
	Center v3.Vec   // centre of gravity, for solid even material
	Volume float64  // mm³
	Base   []v2.Vec // outline of the ground contact, counter-clockwise; under 3 points when it rests on a point or an edge
	BaseZ  float64  // height of the ground, the part's lowest point
	TipDeg float64  // smallest lean that sends it over; 0 or less means it does not stand at all
	Toward v3.Vec   // unit horizontal direction it goes over most easily
}

// Stands reports whether the part stays up when let go: its centre of gravity
// is over its base.
func (r BalanceReport) Stands() bool { return r.TipDeg > 0 }

// String renders the report as one test-log line.
func (r BalanceReport) String() string {
	return fmt.Sprintf("balance: stands=%v tips at %.1f° toward (%.2f, %.2f), centre of gravity (%.3f, %.3f, %.3f), base %d points at z=%.3f, volume %.1f mm³",
		r.Stands(), r.TipDeg, r.Toward.X, r.Toward.Y, r.Center.X, r.Center.Y, r.Center.Z, len(r.Base), r.BaseZ, r.Volume)
}

// CenterOfGravity returns the centre of gravity of a closed mesh, taking the
// material as solid and even. Like Volume it is garbage for a mesh that is not
// watertight; it is the zero vector for one that encloses nothing.
func CenterOfGravity(tris []mesh.Triangle3) v3.Vec {
	if len(tris) == 0 {
		return v3.Vec{}
	}
	// Measured from a point on the mesh, so a part far from the origin does
	// not lose precision to large cancelling tetrahedra.
	o := tris[0][0]
	var vol float64
	var sum v3.Vec
	for _, t := range tris {
		a, b, c := t[0].Sub(o), t[1].Sub(o), t[2].Sub(o)
		v := a.Dot(b.Cross(c)) / 6
		vol += v
		sum = sum.Add(a.Add(b).Add(c).MulScalar(v / 4))
	}
	if vol == 0 {
		return v3.Vec{}
	}
	return o.Add(sum.MulScalar(1 / vol))
}

// Balance meshes s at cellsPerMM and reports its centre of gravity, the base
// it rests on and the smallest lean that tips it over, in the current frame
// with Z up.
func Balance(s *solid.Solid, cellsPerMM float64) BalanceReport {
	return BalanceMesh(mesh.CollectTriangles(s, render.NewMarchingCubesOctreeParallel(solid.CellsFor(s, cellsPerMM))))
}

// BalanceMesh is Balance for a mesh that is already rendered, which must be
// watertight.
func BalanceMesh(tris []mesh.Triangle3) BalanceReport {
	if len(tris) == 0 {
		return BalanceReport{}
	}
	r := BalanceReport{Center: CenterOfGravity(tris), Volume: Volume(tris), BaseZ: math.Inf(1)}
	pts := Vertices(tris)
	for _, p := range pts {
		r.BaseZ = math.Min(r.BaseZ, p.Z)
	}
	var feet []v2.Vec
	for _, p := range pts {
		if p.Z <= r.BaseZ+contactTol {
			feet = append(feet, v2.XY(p.X, p.Y))
		}
	}
	r.Base = balanceHull(feet)
	r.TipDeg, r.Toward = balanceTip(r.Base, r.Center, r.Center.Z-r.BaseZ)
	return r
}

// RequireStable fails the test unless s stands in its current frame and takes
// a lean of at least minTipDeg in every direction before it goes over. A desk
// object wants about 10; something that gets knocked wants 20 or more.
func RequireStable(t testing.TB, s *solid.Solid, cellsPerMM, minTipDeg float64) {
	t.Helper()
	tris := mesh.CollectTriangles(s, render.NewMarchingCubesOctreeParallel(solid.CellsFor(s, cellsPerMM)))
	if ok, open := IsWatertight(tris); !ok || len(tris) == 0 {
		t.Errorf("balance: needs a closed mesh, got %d triangles with %d boundary edges", len(tris), open)
		return
	}
	r := BalanceMesh(tris)
	t.Logf("%s (want >= %.1f°)", r, minTipDeg)
	if !r.Stands() {
		t.Errorf("falls over toward (%.2f, %.2f): the centre of gravity is not over the base", r.Toward.X, r.Toward.Y)
		return
	}
	if r.TipDeg < minTipDeg {
		t.Errorf("tips at %.1f° toward (%.2f, %.2f), want >= %.1f°", r.TipDeg, r.Toward.X, r.Toward.Y, minTipDeg)
	}
}

// balanceTip is the smallest lean, in degrees, that carries a centre of
// gravity h above the ground past an edge of base, and the direction it goes.
// Negative means it is already past.
func balanceTip(base []v2.Vec, c v3.Vec, h float64) (float64, v3.Vec) {
	if len(base) < 3 {
		// On a point or an edge there is always a direction with nothing
		// under it. Name the way the weight already leans.
		var mid v2.Vec
		for _, p := range base {
			mid = mid.Add(p.MulScalar(1 / float64(len(base))))
		}
		d := v3.XYZ(c.X-mid.X, c.Y-mid.Y, 0)
		if d.Length() < contactTol {
			d = v3.X(1)
			if len(base) == 2 {
				d = v3.XYZ(base[1].Y-base[0].Y, base[0].X-base[1].X, 0)
			}
		}
		return 0, d.Normalize()
	}
	worst, toward := math.Inf(1), v3.Vec{}
	for i, a := range base {
		b := base[(i+1)%len(base)]
		out := v3.XYZ(b.Y-a.Y, a.X-b.X, 0).Normalize()
		if d := (a.X-c.X)*out.X + (a.Y-c.Y)*out.Y; d < worst {
			worst, toward = d, out
		}
	}
	return math.Atan2(worst, h) * 180 / math.Pi, toward
}

// balanceHull is the convex hull of pts, counter-clockwise, without points in
// the middle of a straight edge (Andrew's monotone chain).
func balanceHull(pts []v2.Vec) []v2.Vec {
	pts = append([]v2.Vec(nil), pts...)
	sort.Slice(pts, func(i, j int) bool {
		if pts[i].X != pts[j].X {
			return pts[i].X < pts[j].X
		}
		return pts[i].Y < pts[j].Y
	})
	n := 0
	for i, p := range pts {
		if i == 0 || p != pts[n-1] {
			pts[n] = p
			n++
		}
	}
	pts = pts[:n]
	if n < 3 {
		return pts
	}
	half := func(at func(int) v2.Vec) []v2.Vec {
		var h []v2.Vec
		for i := 0; i < n; i++ {
			p := at(i)
			for len(h) >= 2 {
				a, b := h[len(h)-2], h[len(h)-1]
				if (b.X-a.X)*(p.Y-a.Y)-(b.Y-a.Y)*(p.X-a.X) > 1e-9 {
					break
				}
				h = h[:len(h)-1]
			}
			h = append(h, p)
		}
		return h[:len(h)-1]
	}
	return append(half(func(i int) v2.Vec { return pts[i] }), half(func(i int) v2.Vec { return pts[n-1-i] })...)
}
