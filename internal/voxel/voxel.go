// Package voxel turns a closed mesh into a grid of filled cells, for the
// checks that need to walk through a part or the space round it: trapped air
// and liquid, stress and flex.
//
// It reads the mesh and not the field, so one rendered mesh serves every
// check, and a field that is off away from its surface (an uneven scale, a
// loose blend) cannot mislead it.
package voxel

import (
	"math"
	"runtime"
	"sort"
	"sync"

	"github.com/snowbldr/fluent-sdfx/mesh"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

// Grid is a box of cells, each filled or empty by its centre. Cells are
// numbered x first, then y, then z.
type Grid struct {
	N    [3]int
	Cell v3.Vec // size of one cell, mm
	Min  v3.Vec // the grid's lowest corner
	In   []bool
}

// Index is a cell's place in In.
func (g *Grid) Index(x, y, z int) int { return x + g.N[0]*(y+g.N[1]*z) }

// Center is the middle of a cell.
func (g *Grid) Center(x, y, z int) v3.Vec {
	return v3.XYZ(
		g.Min.X+(float64(x)+0.5)*g.Cell.X,
		g.Min.Y+(float64(y)+0.5)*g.Cell.Y,
		g.Min.Z+(float64(z)+0.5)*g.Cell.Z)
}

// Bounds is the tight box round a mesh.
func Bounds(tris []mesh.Triangle3) v3.Box {
	lo := v3.XYZ(math.Inf(1), math.Inf(1), math.Inf(1))
	hi := lo.Neg()
	for _, t := range tris {
		for _, p := range t {
			lo = v3.XYZ(math.Min(lo.X, p.X), math.Min(lo.Y, p.Y), math.Min(lo.Z, p.Z))
			hi = v3.XYZ(math.Max(hi.X, p.X), math.Max(hi.Y, p.Y), math.Max(hi.Z, p.Z))
		}
	}
	return v3.Box{Min: lo, Max: hi}
}

// Fill makes the grid for a watertight mesh: cells of about cell mm, stretched
// a little on each axis so that a whole number of them spans the mesh exactly
// (a 3 mm plate is 3 mm thick in the grid too), and pad empty cells round it.
func Fill(tris []mesh.Triangle3, cell float64, pad int) *Grid {
	b := Bounds(tris)
	size := b.Max.Sub(b.Min)
	fit := func(s float64) (int, float64) {
		n := int(math.Max(1, math.Round(s/cell)))
		return n, math.Max(s, 1e-9) / float64(n)
	}
	g := &Grid{}
	g.N[0], g.Cell.X = fit(size.X)
	g.N[1], g.Cell.Y = fit(size.Y)
	g.N[2], g.Cell.Z = fit(size.Z)
	for i := range g.N {
		g.N[i] += 2 * pad
	}
	p := float64(pad)
	g.Min = v3.XYZ(b.Min.X-p*g.Cell.X, b.Min.Y-p*g.Cell.Y, b.Min.Z-p*g.Cell.Z)
	g.In = make([]bool, g.N[0]*g.N[1]*g.N[2])
	g.fill(tris)
	return g
}

type crossing struct {
	z float64
	w int
}

// fill drops a vertical line through every column of cells and counts the
// mesh's surfaces along it: a cell is filled where the line is inside more
// surfaces than it has left.
func (g *Grid) fill(tris []mesh.Triangle3) {
	nx, ny := g.N[0], g.N[1]
	// A line through a shared edge must meet one of its two triangles, not
	// both or neither. Meshes sit on regular lattices that the columns could
	// line up with, so the lines stand a hair off centre.
	ox := g.Min.X + (0.5+1.3e-4)*g.Cell.X
	oy := g.Min.Y + (0.5+0.7e-4)*g.Cell.Y
	Parallel(ny, func(y0, y1 int) {
		cols := make([][]crossing, nx*(y1-y0))
		for i := range tris {
			t := &tris[i]
			lo := math.Min(t[0].Y, math.Min(t[1].Y, t[2].Y))
			hi := math.Max(t[0].Y, math.Max(t[1].Y, t[2].Y))
			j0 := max(y0, int(math.Ceil((lo-oy)/g.Cell.Y)))
			j1 := min(y1-1, int(math.Floor((hi-oy)/g.Cell.Y)))
			if j0 > j1 {
				continue
			}
			lo = math.Min(t[0].X, math.Min(t[1].X, t[2].X))
			hi = math.Max(t[0].X, math.Max(t[1].X, t[2].X))
			i0 := max(0, int(math.Ceil((lo-ox)/g.Cell.X)))
			i1 := min(nx-1, int(math.Floor((hi-ox)/g.Cell.X)))
			for j := j0; j <= j1; j++ {
				py := oy + float64(j)*g.Cell.Y
				for i := i0; i <= i1; i++ {
					px := ox + float64(i)*g.Cell.X
					a, b, c := side(t[1], t[2], px, py), side(t[2], t[0], px, py), side(t[0], t[1], px, py)
					up := a > 0 && b > 0 && c > 0
					if !up && !(a < 0 && b < 0 && c < 0) {
						continue
					}
					x := crossing{z: (a*t[0].Z + b*t[1].Z + c*t[2].Z) / (a + b + c), w: 1}
					if up {
						x.w = -1 // the surface faces up: the line leaves here
					}
					k := i + nx*(j-y0)
					cols[k] = append(cols[k], x)
				}
			}
		}
		for k, xs := range cols {
			sort.Slice(xs, func(i, j int) bool { return xs[i].z < xs[j].z })
			w, next := 0, 0
			for z := 0; z < g.N[2]; z++ {
				at := g.Min.Z + (float64(z)+0.5)*g.Cell.Z
				for next < len(xs) && xs[next].z <= at {
					w += xs[next].w
					next++
				}
				if w > 0 {
					g.In[k%nx+nx*(y0+k/nx+ny*z)] = true
				}
			}
		}
	})
}

// side is positive when (x, y) is left of a to b seen from above. The ends are
// always taken in the same order, so the two triangles on an edge get exactly
// opposite answers and a point cannot fall between them.
func side(a, b v3.Vec, x, y float64) float64 {
	if a.X > b.X || (a.X == b.X && a.Y > b.Y) {
		return -((a.X-b.X)*(y-b.Y) - (a.Y-b.Y)*(x-b.X))
	}
	return (b.X-a.X)*(y-a.Y) - (b.Y-a.Y)*(x-a.X)
}

// Distance2 is the squared distance in mm from each cell's centre to the
// nearest filled cell's centre, zero in a filled one (Felzenszwalb and
// Huttenlocher's transform, one axis at a time). Infinite when none is filled.
func (g *Grid) Distance2() []float64 {
	d := make([]float64, len(g.In))
	for i, in := range g.In {
		if !in {
			d[i] = math.Inf(1)
		}
	}
	h := [3]float64{g.Cell.X, g.Cell.Y, g.Cell.Z}
	step := [3]int{1, g.N[0], g.N[0] * g.N[1]}
	for ax := 0; ax < 3; ax++ {
		n, s, w := g.N[ax], step[ax], h[ax]*h[ax]
		u, v := (ax+1)%3, (ax+2)%3
		Parallel(g.N[u]*g.N[v], func(l0, l1 int) {
			f, z, at := make([]float64, n), make([]float64, n+1), make([]int, n)
			for l := l0; l < l1; l++ {
				o := (l%g.N[u])*step[u] + (l/g.N[u])*step[v]
				k := -1
				for q := 0; q < n; q++ {
					f[q] = d[o+q*s]
					if math.IsInf(f[q], 1) {
						continue
					}
					x := math.Inf(-1)
					for k >= 0 {
						p := at[k]
						x = ((f[q] + w*float64(q*q)) - (f[p] + w*float64(p*p))) / (2 * w * float64(q-p))
						if x > z[k] {
							break
						}
						k--
						x = math.Inf(-1)
					}
					k++
					at[k], z[k], z[k+1] = q, x, math.Inf(1)
				}
				if k < 0 {
					continue
				}
				for q, j := 0, 0; q < n; q++ {
					for z[j+1] < float64(q) {
						j++
					}
					e := float64(q - at[j])
					d[o+q*s] = w*e*e + f[at[j]]
				}
			}
		})
	}
	return d
}

// Parallel splits 0..n into a run per CPU and calls fn on each.
func Parallel(n int, fn func(from, to int)) {
	w := min(runtime.NumCPU(), n)
	if w <= 1 {
		fn(0, n)
		return
	}
	var wg sync.WaitGroup
	for i := 0; i < w; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn(n*i/w, n*(i+1)/w)
		}()
	}
	wg.Wait()
}
