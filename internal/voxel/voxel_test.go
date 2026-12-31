package voxel

import (
	"math"
	"testing"

	"github.com/snowbldr/fluent-sdfx/mesh"
	"github.com/snowbldr/fluent-sdfx/render"
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	sv3 "github.com/snowbldr/sdfx/vec/v3"
)

func tris(s *solid.Solid, d float64) []mesh.Triangle3 {
	return mesh.CollectTriangles(s, render.NewMarchingCubesOctreeParallel(solid.CellsFor(s, d)))
}

// Every cell well clear of the surface has to agree with the field, on a part
// with a through hole, a hidden hollow and faces on the mesher's own lattice.
func TestFillMatchesTheField(t *testing.T) {
	s := solid.Box(v3.XYZ(20, 16, 12), 0).
		Cut(solid.Cylinder(30, 3, 0).TranslateX(-5)).
		Cut(solid.Sphere(3.5).TranslateX(5))
	g := Fill(tris(s, 4), 0.5, 2)
	wrong := 0
	for z := 0; z < g.N[2]; z++ {
		for y := 0; y < g.N[1]; y++ {
			for x := 0; x < g.N[0]; x++ {
				d := s.Evaluate(sv3.Vec(g.Center(x, y, z)))
				if math.Abs(d) > 0.3 && g.In[g.Index(x, y, z)] != (d < 0) {
					wrong++
				}
			}
		}
	}
	if wrong > 0 {
		t.Errorf("%d cells disagree with the field", wrong)
	}
}

// The grid spans the part exactly, so a thin plate keeps its thickness.
func TestFillSpansThePart(t *testing.T) {
	g := Fill(tris(solid.Box(v3.XYZ(20, 10, 1.7), 0), 10), 0.5, 1)
	n := 0
	for _, in := range g.In {
		if in {
			n++
		}
	}
	if v := float64(n) * g.Cell.X * g.Cell.Y * g.Cell.Z; math.Abs(v-340) > 2 {
		t.Errorf("filled volume %.2f mm³, want 340", v)
	}
}

func TestDistance2(t *testing.T) {
	g := &Grid{N: [3]int{7, 6, 5}, Cell: v3.XYZ(1, 2, 3), In: make([]bool, 7*6*5)}
	filled := [][3]int{{1, 1, 1}, {5, 4, 3}, {0, 5, 4}}
	for _, c := range filled {
		g.In[g.Index(c[0], c[1], c[2])] = true
	}
	d := g.Distance2()
	for z := 0; z < 5; z++ {
		for y := 0; y < 6; y++ {
			for x := 0; x < 7; x++ {
				want := math.Inf(1)
				for _, c := range filled {
					e := g.Center(x, y, z).Sub(g.Center(c[0], c[1], c[2]))
					want = math.Min(want, e.Dot(e))
				}
				if got := d[g.Index(x, y, z)]; math.Abs(got-want) > 1e-9 {
					t.Fatalf("cell %d %d %d: %g, want %g", x, y, z, got, want)
				}
			}
		}
	}
}
