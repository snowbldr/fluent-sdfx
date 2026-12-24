package support

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/snowbldr/fluent-sdfx/mesh"
	flrender "github.com/snowbldr/fluent-sdfx/render"
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	"github.com/snowbldr/sdfx/render"
	"github.com/snowbldr/sdfx/sdf"
)

// MeshFins returns the fins that support a closed triangle mesh, or nil
// when nothing overhangs past the threshold. The mesh is read directly (a
// vertical line against its triangles), never turned into a field, so the
// fins follow the mesh exactly. The mesh's minimum Z is the build plate.
func MeshFins(tris []*mesh.Triangle3, o FinOptions) *solid.Solid {
	raw := make([]*sdf.Triangle3, len(tris))
	for i, t := range tris {
		st := t.SDF()
		raw[i] = &st
	}
	return meshFins(raw, o)
}

func meshFins(tris []*sdf.Triangle3, o FinOptions) *solid.Solid {
	if len(tris) == 0 {
		panic("support: the mesh has no triangles")
	}
	g := newMeshGrid(tris)
	bb := tris[0].BoundingBox()
	for _, t := range tris {
		bb = bb.Extend(t.BoundingBox())
	}
	return build(g.column, v3.FromSDF(bb), o.resolved())
}

// SaveSTL renders part to an STL file with its fins as a separate shell
// beside it, each meshed at cellsPerMM. The slicer joins the shells, and
// the gap between them is exact whatever the density. Fins want at least 5
// cells per mm to keep their tines.
func SaveSTL(part *solid.Solid, path string, cellsPerMM float64, o FinOptions) {
	tris := render.ToTriangles(part.SDF3, flrender.NewMarchingCubesOctreeParallel(solid.CellsFor(part, cellsPerMM)))
	if fins := Fins(part, o); fins != nil {
		tris = append(tris, finMesh(fins, cellsPerMM)...)
	}
	if err := writeSTL(path, tris); err != nil {
		panic(err)
	}
}

// STLFile reads the STL at in, adds fins under its overhangs and writes
// both to out. The part's own triangles are written back untouched and the
// fins follow as a separate shell meshed at cellsPerMM. The file's minimum
// Z is the build plate: orient it before calling. out may be the same path
// as in, and a file that already has its fins gets no more.
func STLFile(in, out string, cellsPerMM float64, o FinOptions) error {
	tris, err := render.LoadSTL(in)
	if err != nil {
		return fmt.Errorf("support: read %s: %w", in, err)
	}
	if len(tris) == 0 {
		return fmt.Errorf("support: %s has no triangles", in)
	}
	if fins := meshFins(tris, o); fins != nil {
		tris = append(tris, finMesh(fins, cellsPerMM)...)
	}
	return writeSTL(out, tris)
}

// finDecimateMM is how far thinning the fin mesh may move its surface: a
// twentieth of the default gap, so flat walls collapse to a few triangles
// and neither the gap nor a tine's bite is eaten.
const finDecimateMM = 0.01

func finMesh(fins *solid.Solid, cellsPerMM float64) []*sdf.Triangle3 {
	tris := render.ToTriangles(fins.SDF3, flrender.NewMarchingCubesOctreeParallel(solid.CellsFor(fins, cellsPerMM)))
	return flrender.DecimateMesh(tris, 0.5, finDecimateMM)
}

// writeSTL writes to a temporary file beside path and renames it into
// place, so a run that dies leaves the old file whole.
func writeSTL(path string, tris []*sdf.Triangle3) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".stl-tmp-*")
	if err != nil {
		return fmt.Errorf("support: %w", err)
	}
	tmp.Close()
	if err := render.SaveSTL(tmp.Name(), tris); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("support: write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("support: %w", err)
	}
	return nil
}
