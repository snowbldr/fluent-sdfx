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

// Fins returns the supports for part as one solid separate from it: its
// fins and, where it touches the plate over little area, its bed pad. It
// returns nil when the part needs none. Tines are one layer tall, so a
// render of this solid needs about 20 cells per mm to keep them: to write a
// file, use SaveSTL or SaveFinsSTL, which write the supports exactly.
func Fins(part *solid.Solid, o FinOptions) *solid.Solid {
	return solidOf(partFins(part, o))
}

func partFins(part *solid.Solid, o FinOptions) []piece {
	o = o.resolved()
	return build(fieldColumn(part, o.Resolution/5), part.Bounds().Box, o)
}

// WithFins returns part with its supports added, or part itself when it
// needs none. The gap between fin and part only survives a render whose
// cells are smaller than half the gap; SaveSTL keeps the supports a
// separate shell at any density.
func WithFins(part *solid.Solid, o FinOptions) *solid.Solid {
	fins := Fins(part, o)
	if fins == nil {
		return part
	}
	return part.Union(fins)
}

// MeshFins returns the supports for a closed triangle mesh, or nil when it
// needs none. The mesh is read directly (a vertical line against its
// triangles), never turned into a field, so the fins follow the mesh
// exactly. The mesh's minimum Z is the build plate.
func MeshFins(tris []*mesh.Triangle3, o FinOptions) *solid.Solid {
	raw := make([]*sdf.Triangle3, len(tris))
	for i, t := range tris {
		st := t.SDF()
		raw[i] = &st
	}
	return solidOf(meshFins(raw, o))
}

func meshFins(tris []*sdf.Triangle3, o FinOptions) []piece {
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

// SaveSTL renders part to an STL file at cellsPerMM with its supports
// beside it as separate closed shells, which the slicer joins. The supports
// are written as exact triangles, so the gap and the one-layer tines are
// what the options say whatever the density.
func SaveSTL(part *solid.Solid, path string, cellsPerMM float64, o FinOptions) {
	tris := render.ToTriangles(part.SDF3, flrender.NewMarchingCubesOctreeParallel(solid.CellsFor(part, cellsPerMM)))
	tris = append(tris, trisOf(partFins(part, o))...)
	if err := writeSTL(path, tris); err != nil {
		panic(err)
	}
}

// SaveFinsSTL writes the supports for part on their own, exactly, to load
// beside the part as a second object in the slicer. It writes nothing and
// returns false when the part needs none.
func SaveFinsSTL(part *solid.Solid, path string, o FinOptions) bool {
	tris := trisOf(partFins(part, o))
	if len(tris) == 0 {
		return false
	}
	if err := writeSTL(path, tris); err != nil {
		panic(err)
	}
	return true
}

// STLFile reads the STL at in, adds supports under its overhangs and writes
// both to out. The part's own triangles are written back untouched and the
// supports follow as separate closed shells. The file's minimum Z is the
// build plate: orient it before calling. out may be the same path as in,
// and a file that already has its supports gets no more.
func STLFile(in, out string, o FinOptions) error {
	tris, err := render.LoadSTL(in)
	if err != nil {
		return fmt.Errorf("support: read %s: %w", in, err)
	}
	if len(tris) == 0 {
		return fmt.Errorf("support: %s has no triangles", in)
	}
	return writeSTL(out, append(tris, trisOf(meshFins(tris, o))...))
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
