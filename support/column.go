package support

import (
	"math"
	"sort"

	"github.com/snowbldr/fluent-sdfx/solid"
	"github.com/snowbldr/fluent-sdfx/validate"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	"github.com/snowbldr/sdfx/sdf"
)

// span is one stretch of material on a vertical line.
type span struct {
	lo, hi float64 // z where the line enters and leaves material
	nz     float64 // z of the unit outward normal at lo: -1 a flat ceiling, 0 a vertical wall
}

// column reports the material a vertical line through (x, y) passes
// through, ascending in z. It is the only thing fin generation asks of a
// part, so a field and a triangle mesh are supported the same way.
type column func(x, y float64) []span

// fieldColumn walks the field of part upward from just below its bounding
// box. It strides by the field value, which is safe because the field never
// overstates a distance, and by zStep at least, so a floor or a slot thinner
// than zStep can be stepped over.
func fieldColumn(part *solid.Solid, zStep float64) column {
	b := part.Bounds()
	z0, z1 := b.Min.Z-zStep, b.Max.Z+zStep
	return func(x, y float64) []span {
		at := func(z float64) float64 { return validate.At(part, v3.XYZ(x, y, z)) }
		var out []span
		var cur span
		z, d := z0, at(z0)
		inside := d < 0
		if inside {
			cur = span{lo: z0, nz: -1}
		}
		for z < z1 {
			zn := z + math.Max(0.9*math.Abs(d), zStep)
			dn := at(zn)
			if (dn < 0) != inside {
				a, b := z, zn
				for i := 0; i < 40 && b-a > 1e-5; i++ {
					m := (a + b) / 2
					if (at(m) < 0) == inside {
						a = m
					} else {
						b = m
					}
				}
				c := (a + b) / 2
				if inside {
					cur.hi = c
					out = append(out, cur)
				} else {
					cur = span{lo: c, nz: validate.Gradient(part, v3.XYZ(x, y, c)).Z}
				}
				inside = !inside
			}
			z, d = zn, dn
		}
		if inside {
			cur.hi = z1
			out = append(out, cur)
		}
		return out
	}
}

// meshGrid buckets the triangles of a closed mesh by their XY footprint so a
// vertical line only tests the few triangles it can hit.
type meshGrid struct {
	tris     []*sdf.Triangle3
	nz       []float64 // unit normal z of each triangle
	shell    []int32   // which closed surface each triangle belongs to
	minX     float64
	minY     float64
	cell     float64
	nx, ny   int
	buckets  [][]int32
	zLo, zHi float64
}

// meshMaxGrid bounds the bucket grid per axis: a guard on memory for a huge
// mesh, far past the point where buckets stop getting shorter.
const meshMaxGrid = 2048

func newMeshGrid(tris []*sdf.Triangle3) *meshGrid {
	bb := tris[0].BoundingBox()
	for _, t := range tris {
		bb = bb.Extend(t.BoundingBox())
	}
	size := bb.Size()
	// About two triangles' worth of footprint per cell.
	cell := 2 * math.Sqrt(math.Max(size.X*size.Y, 1e-12)/float64(len(tris)))
	g := &meshGrid{tris: tris, nz: make([]float64, len(tris)), minX: bb.Min.X, minY: bb.Min.Y, zLo: bb.Min.Z, zHi: bb.Max.Z}
	g.nx = clampInt(int(math.Ceil(size.X/cell)), 1, meshMaxGrid)
	g.ny = clampInt(int(math.Ceil(size.Y/cell)), 1, meshMaxGrid)
	g.cell = math.Max(math.Max(size.X/float64(g.nx), size.Y/float64(g.ny)), 1e-9)
	g.buckets = make([][]int32, g.nx*g.ny)
	g.shell = shells(tris)
	for i, t := range tris {
		n := t[1].Sub(t[0]).Cross(t[2].Sub(t[0]))
		l := n.Length()
		if l == 0 || math.Abs(n.Z/l) < 1e-9 {
			continue // degenerate or vertical: a vertical line never crosses it
		}
		g.nz[i] = n.Z / l
		tb := t.BoundingBox()
		i0, i1 := g.ix(tb.Min.X), g.ix(tb.Max.X)
		j0, j1 := g.iy(tb.Min.Y), g.iy(tb.Max.Y)
		for j := j0; j <= j1; j++ {
			for k := i0; k <= i1; k++ {
				g.buckets[j*g.nx+k] = append(g.buckets[j*g.nx+k], int32(i))
			}
		}
	}
	return g
}

func (g *meshGrid) ix(x float64) int { return clampInt(int((x-g.minX)/g.cell), 0, g.nx-1) }
func (g *meshGrid) iy(y float64) int { return clampInt(int((y-g.minY)/g.cell), 0, g.ny-1) }

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// shells labels each triangle with the connected surface it is part of:
// triangles that share a vertex, to within a micron, are one shell.
func shells(tris []*sdf.Triangle3) []int32 {
	type key [3]int64
	parent := make([]int32, 0, len(tris)/2)
	var find func(i int32) int32
	find = func(i int32) int32 {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	ids := make(map[key]int32, len(tris)/2)
	vert := func(x, y, z float64) int32 {
		k := key{int64(math.Round(x * 1e6)), int64(math.Round(y * 1e6)), int64(math.Round(z * 1e6))}
		id, ok := ids[k]
		if !ok {
			id = int32(len(parent))
			ids[k] = id
			parent = append(parent, id)
		}
		return id
	}
	first := make([]int32, len(tris))
	for i, t := range tris {
		a, b, c := find(vert(t[0].X, t[0].Y, t[0].Z)), find(vert(t[1].X, t[1].Y, t[1].Z)), find(vert(t[2].X, t[2].Y, t[2].Z))
		parent[b], parent[c] = a, a
		first[i] = a
	}
	out := make([]int32, len(tris))
	for i := range tris {
		out[i] = find(first[i])
	}
	return out
}

// column is the exact crossing of a vertical line with the mesh. Each
// crossing counts in or out by its triangle's facing, so shells that overlap
// (a part with fins already appended) read as one body.
func (g *meshGrid) column(x, y float64) []span {
	type hit struct {
		z, nz float64
		shell int32
	}
	var hits []hit
	for _, ti := range g.buckets[g.iy(y)*g.nx+g.ix(x)] {
		t := g.tris[ti]
		a, b, c := t[0], t[1], t[2]
		den := (b.X-a.X)*(c.Y-a.Y) - (c.X-a.X)*(b.Y-a.Y)
		if den == 0 {
			continue
		}
		w1 := ((x-a.X)*(c.Y-a.Y) - (c.X-a.X)*(y-a.Y)) / den
		w2 := ((b.X-a.X)*(y-a.Y) - (x-a.X)*(b.Y-a.Y)) / den
		if w1 < 0 || w2 < 0 || w1+w2 > 1 {
			continue
		}
		hits = append(hits, hit{a.Z + w1*(b.Z-a.Z) + w2*(c.Z-a.Z), g.nz[ti], g.shell[ti]})
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].z < hits[j].z })
	var out []span
	var cur span
	depth := 0
	for i, h := range hits {
		// A line through a shared edge hits both neighbours at one point.
		// Two shells that meet in one plane (a fin and its foot, both on the
		// plate) are two crossings.
		if i > 0 && h.z-hits[i-1].z < 1e-7 && (h.nz < 0) == (hits[i-1].nz < 0) && h.shell == hits[i-1].shell {
			continue
		}
		if h.nz < 0 {
			if depth == 0 {
				cur = span{lo: h.z, nz: h.nz}
			}
			depth++
			continue
		}
		if depth == 0 {
			continue // an exit with no entry: the mesh is open here
		}
		depth--
		if depth == 0 && h.z-cur.lo > 1e-6 {
			cur.hi = h.z
			out = append(out, cur)
		}
	}
	return out
}
