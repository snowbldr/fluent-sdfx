// Trapped air and liquid: the useful part of "flow" for a printed part, and
// all of it is geometry.
//
// The space round a part is cut into cells and flooded from outside. A cell
// the flood never reaches is in a sealed hollow. For the rest the question is
// how high liquid in that cell has to rise before it can run out: higher than
// the cell itself, and it stays. That one rule, with the part as it stands,
// finds the cup that holds water, the hollow that will not drain resin, and
// the shape that pulls suction against a resin printer's film (each of its
// layers closes a cup against the film until the rim is reached). Turned
// upside down it finds where air stays when the part goes under liquid, and
// run inside a pattern it finds where a mold keeps air when it is poured.
//
// Openings narrower than Passage count as closed: resin and silicone do not
// find their way through a pinhole. The same rule leaves out engraving, layer
// texture and the gaps of print-in-place joints.

package validate

import (
	"fmt"
	"math"
	"sort"
	"testing"

	"github.com/snowbldr/fluent-sdfx/internal/voxel"
	"github.com/snowbldr/fluent-sdfx/mesh"
	"github.com/snowbldr/fluent-sdfx/render"
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

const (
	trapPassage   = 1.0 // mm
	trapMinVolume = 10  // mm³, a few drops
	// trapCells bounds the grid: about 200 cells a side for a cube, a second
	// or so. A guard, and what sets the cell on a large part.
	trapCells = 8e6
)

// TrapOptions tunes the trapped air and liquid checks. Zero fields take their
// defaults.
type TrapOptions struct {
	// Passage is the narrowest opening that still lets liquid or air through,
	// in mm (default 1; thick resin wants 2 or 3). On a part too large for
	// that resolution it is raised to two cells; the report says what was used.
	Passage float64
	// MinVolume is the smallest pocket reported, in mm³ (default 10).
	MinVolume float64
	// Cell is the grid cell in mm (default a third of Passage, larger on a
	// part that would need more than eight million cells).
	Cell float64
	// OnPlate closes the part's underside with the plate it stands on. Set it
	// for resin printing straight on the build plate: a tube open at both
	// ends is a suction cup there.
	OnPlate bool
}

// Pocket is one place that keeps air or liquid.
type Pocket struct {
	Volume float64 // mm³
	Depth  float64 // mm from its lowest to its highest point, as far as it stays full
	Box    v3.Box
	At     v3.Vec           // a point inside it: the deepest for liquid, the highest for air
	Tris   []mesh.Triangle3 // its outline in blocks, for a picture
}

// TrapReport is what stays where, in the solid's current frame with Z up.
type TrapReport struct {
	Sealed  []Pocket // hollows with no way out at all
	Narrow  []Pocket // hollows whose every way out is narrower than Passage
	Liquid  []Pocket // open, but liquid stays in; also a suction cup when resin printed in this pose
	Air     []Pocket // open, but air stays in when it goes under liquid
	Passage float64  // the narrowest opening that counted as open, mm
	Cell    float64  // grid cell, mm
}

// String renders the report as one test-log line.
func (r TrapReport) String() string {
	return fmt.Sprintf("traps: %d sealed hollows %.1f mm³, %d behind a narrow opening %.1f mm³, %d pockets hold liquid %.1f mm³, %d hold air %.1f mm³ (openings under %.2f mm count as closed)",
		len(r.Sealed), PocketVolume(r.Sealed), len(r.Narrow), PocketVolume(r.Narrow), len(r.Liquid), PocketVolume(r.Liquid), len(r.Air), PocketVolume(r.Air), r.Passage)
}

// PocketVolume is the pockets' volume together, in mm³.
func PocketVolume(ps []Pocket) float64 {
	v := 0.0
	for _, p := range ps {
		v += p.Volume
	}
	return v
}

// Traps meshes s at cellsPerMM and finds its sealed hollows and the pockets
// that keep liquid or air in the current frame, Z up. Turn the part into the
// pose that matters first: as it prints, as it is used, as it is washed.
func Traps(s *solid.Solid, cellsPerMM float64, o TrapOptions) TrapReport {
	return TrapsMesh(mesh.CollectTriangles(s, render.NewMarchingCubesOctreeParallel(solid.CellsFor(s, cellsPerMM))), o)
}

// TrapsMesh is Traps for a mesh that is already rendered, which must be
// watertight.
func TrapsMesh(tris []mesh.Triangle3, o TrapOptions) TrapReport {
	if len(tris) == 0 {
		return TrapReport{}
	}
	f, passage := trapGrid(tris, o)
	r := TrapReport{Passage: passage, Cell: o.cell(tris)}
	g, n := f.g, f.g.N
	if o.OnPlate {
		for i := 0; i < f.pad*n[0]*n[1]; i++ {
			g.In[i] = true
		}
	}
	// Liquid travels through cells with clear room round them, and fills the
	// ones beside those.
	d := g.Distance2()
	for i, in := range g.In {
		x, y, z := i%n[0], i/n[0]%n[1], i/(n[0]*n[1])
		f.free[i] = !in
		f.wide[i] = !in && d[i] > passage*passage/4
		f.out[i] = x == 0 || y == 0 || z == 0 || x == n[0]-1 || y == n[1]-1 || z == n[2]-1
	}
	var shut []Pocket
	shut, r.Liquid = f.pockets(false)
	_, r.Air = f.pockets(true)
	r.Sealed, r.Narrow = trapSealed(tris, shut)
	return r
}

// AirTraps finds where a mold keeps air when it is poured. pattern is the
// shape of the cavity, in the pose it is poured in, with its opening at the
// top: everything within a cell of its highest point is open. Each pocket is a
// high point that needs a vent, a tilt, or a different pour. A second pattern
// that never reaches the top comes back whole.
func AirTraps(pattern *solid.Solid, cellsPerMM float64, o TrapOptions) []Pocket {
	return AirTrapsMesh(mesh.CollectTriangles(pattern, render.NewMarchingCubesOctreeParallel(solid.CellsFor(pattern, cellsPerMM))), o)
}

// AirTrapsMesh is AirTraps for a mesh that is already rendered, which must be
// watertight.
func AirTrapsMesh(tris []mesh.Triangle3, o TrapOptions) []Pocket {
	if len(tris) == 0 {
		return nil
	}
	// A thin tip is where air stays, so inside a cavity nothing is too narrow.
	f, _ := trapGrid(tris, o)
	f.reach = 1
	n := f.g.N
	top := n[2] - 1 - f.pad
	for i, in := range f.g.In {
		f.free[i], f.wide[i] = in, in
		f.out[i] = in && i/(n[0]*n[1]) == top
	}
	shut, air := f.pockets(true)
	return append(air, shut...)
}

// RequireDrains fails the test if s has a sealed hollow, or a pocket that
// keeps more than maxLiquid mm³ of liquid in the current frame. It is the
// check for a hollow resin part, in the pose it prints in and in the pose it
// is left to drain in.
func RequireDrains(t testing.TB, s *solid.Solid, cellsPerMM float64, o TrapOptions, maxLiquid float64) {
	t.Helper()
	tris := mesh.CollectTriangles(s, render.NewMarchingCubesOctreeParallel(solid.CellsFor(s, cellsPerMM)))
	if ok, open := IsWatertight(tris); !ok || len(tris) == 0 {
		t.Errorf("traps: needs a closed mesh, got %d triangles with %d boundary edges", len(tris), open)
		return
	}
	r := TrapsMesh(tris, o)
	t.Logf("%s", r)
	for _, p := range r.Sealed {
		t.Errorf("sealed hollow of %.1f mm³ at (%.2f, %.2f, %.2f): nothing in it can get out", p.Volume, p.At.X, p.At.Y, p.At.Z)
	}
	stays := append(append([]Pocket(nil), r.Liquid...), r.Narrow...)
	if v := PocketVolume(stays); v > maxLiquid {
		p := stays[0]
		for _, q := range stays {
			if q.Volume > p.Volume {
				p = q
			}
		}
		t.Errorf("%.1f mm³ of liquid stays in, want <= %.1f; the largest pocket is %.1f mm³ and wants a drain at (%.2f, %.2f, %.2f)",
			v, maxLiquid, p.Volume, p.At.X, p.At.Y, p.At.Z)
	}
}

// trapSealed sorts the pockets no flood reached into the truly sealed ones and
// those with an opening too narrow to count, which the grid cannot tell apart.
// The mesh can: a sealed hollow is a surface of its own that faces inward. Its
// volume and outline are then exact too.
func trapSealed(tris []mesh.Triangle3, shut []Pocket) (sealed, narrow []Pocket) {
	if len(shut) == 0 {
		return nil, nil
	}
	bodies := map[int][]mesh.Triangle3{}
	for i, c := range couponBodies(tris) {
		bodies[c] = append(bodies[c], tris[i])
	}
	type shell struct {
		tris []mesh.Triangle3
		box  v3.Box
		vol  float64
		used bool
	}
	var shells []*shell
	for c := 0; c < len(bodies); c++ {
		// Volume drops the sign; the sign is the point here.
		vol := 0.0
		o := bodies[c][0][0]
		for _, t := range bodies[c] {
			vol -= t[0].Sub(o).Dot(t[1].Sub(o).Cross(t[2].Sub(o))) / 6
		}
		if vol > 0 {
			shells = append(shells, &shell{tris: bodies[c], box: voxel.Bounds(bodies[c]), vol: vol})
		}
	}
	for _, p := range shut {
		var in *shell
		for _, s := range shells {
			a, b := p.At.Sub(s.box.Min), s.box.Max.Sub(p.At)
			if math.Min(a.X, math.Min(a.Y, a.Z)) >= 0 && math.Min(b.X, math.Min(b.Y, b.Z)) >= 0 && (in == nil || s.vol < in.vol) {
				in = s
			}
		}
		switch {
		case in == nil:
			narrow = append(narrow, p)
		case !in.used:
			in.used = true
			sealed = append(sealed, Pocket{Volume: in.vol, Depth: in.box.Max.Z - in.box.Min.Z, Box: in.box, At: p.At, Tris: in.tris})
		}
	}
	return sealed, narrow
}

// trapFlood is the grid a flood runs through.
type trapFlood struct {
	g         *voxel.Grid
	pad       int    // empty cells round the part
	reach     int    // cells from a wall to the nearest cell in wide
	free      []bool // cells the fluid can fill
	wide      []bool // cells it can travel through
	out       []bool // where it gets out
	minVolume float64
}

// cell is the grid cell for a mesh, in mm.
func (o TrapOptions) cell(tris []mesh.Triangle3) float64 {
	if o.Cell > 0 {
		return o.Cell
	}
	if o.Passage <= 0 {
		o.Passage = trapPassage
	}
	b := voxel.Bounds(tris)
	s := b.Max.Sub(b.Min)
	return math.Max(o.Passage/3, math.Cbrt(s.X*s.Y*s.Z/trapCells))
}

func trapGrid(tris []mesh.Triangle3, o TrapOptions) (*trapFlood, float64) {
	if o.Passage <= 0 {
		o.Passage = trapPassage
	}
	if o.MinVolume <= 0 {
		o.MinVolume = trapMinVolume
	}
	h := o.cell(tris)
	passage := math.Max(o.Passage, 2*h)
	reach := int(passage/2/h) + 1
	// Room for the outside to stay connected all the way round.
	pad := reach + 2
	g := voxel.Fill(tris, h, pad)
	n := len(g.In)
	return &trapFlood{
		g: g, pad: pad, reach: reach, minVolume: o.MinVolume,
		free: make([]bool, n), wide: make([]bool, n), out: make([]bool, n),
	}, passage
}

// pockets floods the grid from its outlets and returns the pockets the flood
// never reaches, and those it reaches only by rising above them. flip turns
// up and down over, which is how air behaves under liquid.
func (f *trapFlood) pockets(flip bool) (shut, held []Pocket) {
	n := f.g.N
	plane := n[0] * n[1]
	step := [6]int{-1, 1, -n[0], n[0], -plane, plane}
	height := func(i int) int {
		if flip {
			return n[2] - 1 - i/plane
		}
		return i / plane
	}
	// near calls fn on the cells beside i.
	near := func(i int, fn func(int)) {
		x, y, z := i%n[0], i/n[0]%n[1], i/plane
		for k, ok := range [6]bool{x > 0, x < n[0]-1, y > 0, y < n[1]-1, z > 0, z < n[2]-1} {
			if ok {
				fn(i + step[k])
			}
		}
	}
	// level is how high the fluid in a cell must rise to get out: the lowest
	// high point of any way out. Going through the levels in order gives each
	// cell its lowest first.
	level := make([]int32, len(f.wide))
	at := make([][]int32, n[2])
	for i := range level {
		level[i] = -1
		if f.wide[i] && f.out[i] {
			h := height(i)
			level[i] = int32(h)
			at[h] = append(at[h], int32(i))
		}
	}
	for l := range at {
		for q := 0; q < len(at[l]); q++ {
			near(int(at[l][q]), func(j int) {
				if !f.wide[j] || level[j] >= 0 {
					return
				}
				up := max(l, height(j))
				level[j] = int32(up)
				at[up] = append(at[up], int32(j))
			})
		}
		at[l] = nil // done with; large grids are a few million cells
	}

	owner := make([]int32, len(f.wide)) // which pocket a cell is in, from 1
	id := int32(0)
	for i := range f.wide {
		if !f.wide[i] || owner[i] != 0 || (level[i] >= 0 && int(level[i]) <= height(i)) {
			continue
		}
		id++
		owner[i] = id
		cells := []int{i}
		low := height(i)
		for q := 0; q < len(cells); q++ {
			low = min(low, height(cells[q]))
			near(cells[q], func(j int) {
				if f.wide[j] && owner[j] == 0 && (level[j] < 0 || int(level[j]) > height(j)) {
					owner[j] = id
					cells = append(cells, j)
				}
			})
		}
		// One cell deep is how a slope or a bevel looks in cells.
		if level[i] >= 0 && int(level[i])-low < 2 {
			continue
		}
		top := n[2]
		if level[i] >= 0 {
			top = int(level[i]) - f.reach
		}
		p := f.pocket(cells, owner, id, height, low, top)
		if p.Volume < f.minVolume {
			continue
		}
		if level[i] < 0 {
			shut = append(shut, p)
		} else {
			held = append(held, p)
		}
	}
	for _, ps := range [][]Pocket{shut, held} {
		sort.SliceStable(ps, func(i, j int) bool { return ps[i].Volume > ps[j].Volume })
	}
	return shut, held
}

// pocket measures one pocket: the cells the fluid travels through, grown back
// out to the walls, up to and including the height it stands at.
func (f *trapFlood) pocket(wide []int, owner []int32, id int32, height func(int) int, low, top int) Pocket {
	g, n := f.g, f.g.N
	var cells []int
	r := f.reach - 1
	for _, i := range wide {
		x, y, z := i%n[0], i/n[0]%n[1], i/(n[0]*n[1])
		if height(i) <= top {
			cells = append(cells, i)
		}
		for c := max(0, z-r); c <= min(n[2]-1, z+r); c++ {
			for b := max(0, y-r); b <= min(n[1]-1, y+r); b++ {
				for a := max(0, x-r); a <= min(n[0]-1, x+r); a++ {
					j := g.Index(a, b, c)
					if f.free[j] && !f.wide[j] && owner[j] == 0 && height(j) <= top {
						owner[j] = id
						cells = append(cells, j)
					}
				}
			}
		}
	}
	p := Pocket{Volume: float64(len(cells)) * g.Cell.X * g.Cell.Y * g.Cell.Z}
	if len(cells) == 0 {
		return p
	}
	in := make(map[int]bool, len(cells))
	for _, i := range cells {
		in[i] = true
	}
	for _, i := range cells {
		x, y, z := i%n[0], i/n[0]%n[1], i/(n[0]*n[1])
		p.Tris = append(p.Tris, trapFaces(g, x, y, z, func(a, b, c int) bool { return in[g.Index(a, b, c)] })...)
	}
	p.Box = voxel.Bounds(p.Tris)
	p.Depth = p.Box.Max.Z - p.Box.Min.Z
	// The end of the pocket: the cell nearest the middle of its last layer.
	var mid v3.Vec
	var last []v3.Vec
	for _, i := range wide {
		if height(i) == low {
			c := g.Center(i%n[0], i/n[0]%n[1], i/(n[0]*n[1]))
			last, mid = append(last, c), mid.Add(c)
		}
	}
	mid = mid.MulScalar(1 / float64(len(last)))
	p.At = last[0]
	for _, c := range last {
		if c.Sub(mid).Length() < p.At.Sub(mid).Length() {
			p.At = c
		}
	}
	return p
}

// trapFaces is the sides of one cell that have no neighbour in the pocket.
func trapFaces(g *voxel.Grid, x, y, z int, in func(x, y, z int) bool) []mesh.Triangle3 {
	c := g.Center(x, y, z)
	var out []mesh.Triangle3
	for ax := 0; ax < 3; ax++ {
		for _, s := range [2]int{-1, 1} {
			var d [3]int
			d[ax] = s
			if in(x+d[0], y+d[1], z+d[2]) {
				continue
			}
			// The two directions across the face, ordered so that it winds
			// counter-clockwise seen from outside.
			u, v := (ax+1)%3, (ax+2)%3
			if s < 0 {
				u, v = v, u
			}
			corner := func(a, b float64) v3.Vec {
				var o [3]float64
				o[ax], o[u], o[v] = float64(s)/2, a/2, b/2
				return c.Add(v3.XYZ(o[0]*g.Cell.X, o[1]*g.Cell.Y, o[2]*g.Cell.Z))
			}
			p, q, r, t := corner(-1, -1), corner(1, -1), corner(1, 1), corner(-1, 1)
			out = append(out, mesh.Triangle3{p, q, r}, mesh.Triangle3{p, r, t})
		}
	}
	return out
}
