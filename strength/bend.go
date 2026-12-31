package strength

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"testing"

	"github.com/snowbldr/fluent-sdfx/internal/voxel"
	"github.com/snowbldr/fluent-sdfx/mesh"
	"github.com/snowbldr/fluent-sdfx/render"
	"github.com/snowbldr/fluent-sdfx/solid"
	"github.com/snowbldr/fluent-sdfx/validate"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

const (
	bendCells = 150_000
	// bendGrid bounds the box round the part, for a long thin diagonal part
	// whose box is mostly air. A guard on memory.
	bendGrid = 6_000_000
	// Stress right where a part is held or pushed is the grip's and not the
	// part's: it grows without end as the cells shrink. It is left out for
	// this many cells round.
	bendGrip = 2
	// One corner of the grid can read high on its own, at a sharp inside
	// edge. The worst is the bendRank-th highest.
	bendRank = 8
)

var (
	// ErrOpen is a mesh with no inside.
	ErrOpen = errors.New("strength: the mesh is not watertight")
	// ErrNotHeld is a load whose Held misses the part.
	ErrNotHeld = errors.New("strength: nothing of the part is where it should be held")
	// ErrNotPushed is a load whose Pushed misses the part, or only touches
	// what is held.
	ErrNotPushed = errors.New("strength: nothing of the part is where it should be pushed")
	// ErrLoose is a push on a piece that is not one body with the held one.
	ErrLoose = errors.New("strength: the piece being pushed is not joined to the piece being held")
)

// Load is something holding a part still and something pushing on it.
type Load struct {
	Held   []v3.Box // the material in these boxes does not move
	Pushed v3.Box   // the material in this box shares the force
	Force  v3.Vec   // N; a kilogram hanging is 9.8 down
}

// BendOptions tunes the solver. Zero fields take their defaults.
type BendOptions struct {
	// Cells is about how many cells the part is cut into (default 150,000).
	// More is finer and slower. A wall wants three cells or more through it.
	Cells int
}

// Bent is a part under a load: how each point of it moved and how hard it is
// stressed. It holds for any material; the methods that take one say what the
// numbers mean in it. Everything grows in step with the force.
type Bent struct {
	Cell  v3.Vec // size of a grid cell, mm
	Cells int    // filled cells
	Steps int    // solver steps taken
	// N is the grid's corners along each axis and Min the first one's place.
	N   [3]int
	Min v3.Vec

	at     []int32      // corner number by place, -1 in air
	node   [][3]int32   // each corner's place
	move   []float64    // three a corner, mm for a stiffness of 1 MPa
	stress [][6]float64 // MPa: xx, yy, zz, xy, yz, zx
	grip   []bool       // too near where it is held or pushed to judge
}

// Bend meshes s and solves it under the load, in the current frame with the
// layers lying flat in Z.
func Bend(s *solid.Solid, l Load, o BendOptions) (*Bent, error) {
	b := s.Bounds()
	size := b.Max.Sub(b.Min)
	d := 200 / math.Max(size.X, math.Max(size.Y, size.Z))
	return BendMesh(mesh.CollectTriangles(s, render.NewMarchingCubesOctreeParallel(solid.CellsFor(s, d))), l, o)
}

// BendMesh is Bend for a mesh that is already rendered.
func BendMesh(tris []mesh.Triangle3, l Load, o BendOptions) (*Bent, error) {
	if ok, _ := validate.IsWatertight(tris); !ok || len(tris) == 0 {
		return nil, ErrOpen
	}
	if f := l.Force.Length(); !(f > 0) || math.IsInf(f, 0) {
		return nil, fmt.Errorf("strength: the force must be more than nothing, got %v", l.Force)
	}
	if o.Cells <= 0 {
		o.Cells = bendCells
	}
	size := voxel.Bounds(tris)
	s := size.Max.Sub(size.Min)
	h := math.Max(math.Cbrt(validate.Volume(tris)/float64(o.Cells)), math.Cbrt(s.X*s.Y*s.Z/bendGrid))
	g := voxel.Fill(tris, h, 0)

	r := &Bent{Cell: g.Cell, Min: g.Min, N: [3]int{g.N[0] + 1, g.N[1] + 1, g.N[2] + 1}}
	in := func(p [3]int32, boxes ...v3.Box) bool {
		q := r.point(p)
		e := 1e-6 * h
		for _, b := range boxes {
			if q.X >= b.Min.X-e && q.Y >= b.Min.Y-e && q.Z >= b.Min.Z-e && q.X <= b.Max.X+e && q.Y <= b.Max.Y+e && q.Z <= b.Max.Z+e {
				return true
			}
		}
		return false
	}
	touches := func(c [3]int32, boxes ...v3.Box) bool {
		for a := int32(0); a < 8; a++ {
			if in([3]int32{c[0] + a&1, c[1] + a>>1&1, c[2] + a>>2&1}, boxes...) {
				return true
			}
		}
		return false
	}

	// Only what is joined to the held side, face to face, can carry anything.
	// The rest would fly off, and leaving it in would leave no answer.
	var cells [][3]int32
	joined := make([]bool, len(g.In))
	held, pushed := false, false
	for i, full := range g.In {
		if !full {
			continue
		}
		c := [3]int32{int32(i % g.N[0]), int32(i / g.N[0] % g.N[1]), int32(i / (g.N[0] * g.N[1]))}
		pushed = pushed || touches(c, l.Pushed)
		if touches(c, l.Held...) {
			held, joined[i] = true, true
			cells = append(cells, c)
		}
	}
	if !held {
		return nil, ErrNotHeld
	}
	if !pushed {
		return nil, ErrNotPushed
	}
	for q := 0; q < len(cells); q++ {
		c := cells[q]
		for k := 0; k < 6; k++ {
			n := c
			n[k/2] += int32(k%2*2 - 1)
			if n[k/2] < 0 || int(n[k/2]) >= g.N[k/2] {
				continue
			}
			if i := g.Index(int(n[0]), int(n[1]), int(n[2])); g.In[i] && !joined[i] {
				joined[i] = true
				cells = append(cells, n)
			}
		}
	}
	// In grid order, so that neighbours sit near each other in memory.
	sort.Slice(cells, func(i, j int) bool {
		a, b := cells[i], cells[j]
		if a[2] != b[2] {
			return a[2] < b[2]
		}
		if a[1] != b[1] {
			return a[1] < b[1]
		}
		return a[0] < b[0]
	})

	br := newBrick([3]float64{g.Cell.X, g.Cell.Y, g.Cell.Z})
	ks := make([]*mat, len(cells))
	for i := range ks {
		ks[i] = &br.k
	}
	lv := newLevel(g.N, cells, ks)
	var push []int
	free := 0
	for i, p := range lv.node {
		switch {
		case in(p, l.Held...):
			lv.fixed[i] = true
		case in(p, l.Pushed):
			push = append(push, i)
		}
		if !lv.fixed[i] {
			free++
		}
	}
	if len(push) == 0 {
		// Either it is all on a loose piece, or all of it is held still.
		for _, p := range lv.node {
			if in(p, l.Pushed) {
				return nil, ErrNotPushed
			}
		}
		return nil, ErrLoose
	}
	f := make([]float64, 3*len(lv.node))
	// A corner on the rim of the pushed patch has less of the part behind it
	// than one in the middle, and takes that much less of the force.
	share, all := make([]float64, len(push)), 0.0
	for k, i := range push {
		for _, e := range lv.in[i] {
			if e >= 0 {
				share[k]++
				all++
			}
		}
	}
	for k, i := range push {
		w := share[k] / all
		f[3*i], f[3*i+1], f[3*i+2] = l.Force.X*w, l.Force.Y*w, l.Force.Z*w
	}
	u, steps, err := solve(lv, f)
	if err != nil {
		return nil, err
	}
	r.Cells, r.Steps, r.at, r.node, r.move = len(cells), steps, lv.id, lv.node, u

	// Each cell has its own idea of the stress at a shared corner; the corner
	// takes the average, which also evens out the steps of a sloped face.
	r.stress = make([][6]float64, len(lv.node))
	each(len(lv.node), func(i int) {
		n := 0.0
		for a, e := range lv.in[i] {
			if e < 0 {
				continue
			}
			n++
			for c := 0; c < 6; c++ {
				row := &br.stress[a][c]
				for b, j := range lv.el[e] {
					r.stress[i][c] += row[3*b]*u[3*j] + row[3*b+1]*u[3*j+1] + row[3*b+2]*u[3*j+2]
				}
			}
		}
		for c := range r.stress[i] {
			r.stress[i][c] /= n
		}
	})
	r.grip = append([]bool(nil), lv.fixed...)
	for _, i := range push {
		r.grip[i] = true
	}
	for s := 0; s < bendGrip; s++ {
		was := append([]bool(nil), r.grip...)
		for _, el := range lv.el {
			any := false
			for _, i := range el {
				any = any || was[i]
			}
			if any {
				for _, i := range el {
					r.grip[i] = true
				}
			}
		}
	}
	return r, nil
}

func (b *Bent) point(p [3]int32) v3.Vec {
	return v3.XYZ(b.Min.X+float64(p[0])*b.Cell.X, b.Min.Y+float64(p[1])*b.Cell.Y, b.Min.Z+float64(p[2])*b.Cell.Z)
}

// spread is the stress at a corner as one number that can be held against the
// strength along the layers (von Mises), and pull is the part of it that peels
// the layers apart.
func (b *Bent) spread(i int) (all, pull float64) {
	s := b.stress[i]
	x, y, z := s[0]-s[1], s[1]-s[2], s[2]-s[0]
	return math.Sqrt((x*x+y*y+z*z)/2 + 3*(s[3]*s[3]+s[4]*s[4]+s[5]*s[5])), math.Max(0, s[2])
}

// Weakest is where a part gives first.
type Weakest struct {
	Use    float64 // share of the strength in use there: over 1 it is likely to break
	At     v3.Vec
	Layers bool // the layers peel apart, rather than the plastic tearing
	// Thin is how many cells the part is thick there. Under 3 the numbers are
	// rough: ask for more cells.
	Thin int
}

// Weakest finds the most used point of the part in a material, away from where
// it is held and pushed. Tension between the layers is held against the
// strength between them.
func (b *Bent) Weakest(m Material) Weakest {
	type spot struct {
		i      int
		use    float64
		layers bool
	}
	var top []spot
	for i := range b.stress {
		if b.grip[i] {
			continue
		}
		all, pull := b.spread(i)
		s := spot{i, all / m.Strength, false}
		if p := pull / m.LayerStrength; p > s.use {
			s.use, s.layers = p, true
		}
		if len(top) == bendRank && s.use <= top[bendRank-1].use {
			continue
		}
		k := sort.Search(len(top), func(k int) bool { return top[k].use < s.use })
		top = append(top, spot{})
		copy(top[k+1:], top[k:])
		top[k] = s
		top = top[:min(len(top), bendRank)]
	}
	if len(top) == 0 {
		return Weakest{}
	}
	s := top[len(top)-1]
	return Weakest{Use: s.use, At: b.point(b.node[s.i]), Layers: s.layers, Thin: b.thin(s.i)}
}

// thin is the fewest cells across the part at a corner, along any axis.
func (b *Bent) thin(i int) int {
	least := math.MaxInt
	for k := 0; k < 3; k++ {
		n := 0
		for _, d := range [2]int32{-1, 1} {
			p := b.node[i]
			for {
				p[k] += d
				if p[k] < 0 || int(p[k]) >= b.N[k] || b.at[b.place(p)] < 0 {
					break
				}
				n++
			}
		}
		least = min(least, n)
	}
	return least
}

func (b *Bent) place(p [3]int32) int {
	return int(p[0]) + b.N[0]*(int(p[1])+b.N[1]*int(p[2]))
}

// Most is how far the point that moves most goes, in mm, and where it is. Past
// a tenth of the part's length the real one bends less than this.
func (b *Bent) Most(m Material) (float64, v3.Vec) {
	far, at := 0.0, 0
	for i := range b.node {
		x, y, z := b.move[3*i], b.move[3*i+1], b.move[3*i+2]
		if d := x*x + y*y + z*z; d > far {
			far, at = d, i
		}
	}
	return math.Sqrt(far) / m.Stiffness, b.point(b.node[at])
}

// Corner is one corner of the grid inside the part, for drawing a map of it.
type Corner struct {
	Place  [3]int32 // its place in the grid, under N
	Move   v3.Vec   // mm for a stiffness of 1 MPa: divide by a material's
	Stress float64  // MPa, to hold against Strength
	Pull   float64  // MPa of pull between the layers, to hold against LayerStrength
	Grip   bool     // where it is held or pushed, which Weakest leaves out
}

// Corners is every corner of the grid inside the part.
func (b *Bent) Corners() []Corner {
	out := make([]Corner, len(b.node))
	for i, p := range b.node {
		all, pull := b.spread(i)
		out[i] = Corner{p, v3.XYZ(b.move[3*i], b.move[3*i+1], b.move[3*i+2]), all, pull, b.grip[i]}
	}
	return out
}

// Summary is one line on how the part takes the load in a material.
func (b *Bent) Summary(m Material) string {
	w := b.Weakest(m)
	d, at := b.Most(m)
	how := "in the plastic"
	if w.Layers {
		how = "between the layers"
	}
	s := fmt.Sprintf("strength: %s uses %.0f%% of its strength %s at (%.2f, %.2f, %.2f), bends %.2f mm at (%.2f, %.2f, %.2f); %d cells of %.2f mm",
		m.Name, w.Use*100, how, w.At.X, w.At.Y, w.At.Z, d, at.X, at.Y, at.Z, b.Cells, b.Cell.Z)
	if w.Thin < 3 {
		s += fmt.Sprintf("; only %d thick at the weakest point, so rough", w.Thin)
	}
	return s
}

// RequireStrong fails the test if s uses more than maxUse of the material's
// strength anywhere under the load, or bends further than maxBend mm (zero to
// allow any). The solver takes the part as printed solid and loaded once: ask
// for 0.3 or less where it matters, and test a print before trusting it with
// anything that can hurt.
func RequireStrong(t testing.TB, s *solid.Solid, l Load, m Material, maxUse, maxBend float64) {
	t.Helper()
	b, err := Bend(s, l, BendOptions{})
	if err != nil {
		t.Errorf("%v", err)
		return
	}
	t.Logf("%s (want <= %.0f%%)", b.Summary(m), maxUse*100)
	if w := b.Weakest(m); w.Use > maxUse {
		t.Errorf("weakest at (%.2f, %.2f, %.2f): %.0f%% of the strength of %s, want <= %.0f%%", w.At.X, w.At.Y, w.At.Z, w.Use*100, m.Name, maxUse*100)
	}
	if d, at := b.Most(m); maxBend > 0 && d > maxBend {
		t.Errorf("bends %.2f mm at (%.2f, %.2f, %.2f), want <= %.2f", d, at.X, at.Y, at.Z, maxBend)
	}
}
