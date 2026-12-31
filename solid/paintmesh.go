package solid

import (
	"image/color"
	"strconv"

	"github.com/snowbldr/fluent-sdfx/internal/threemf"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	"github.com/snowbldr/sdfx/render"
	v3sdf "github.com/snowbldr/sdfx/vec/v3"
)

// PaintedTriangle is a triangle of one material.
type PaintedTriangle struct {
	v3.Triangle3
	Material Material
}

// PaintMesh gives every triangle of a mesh of s its material. A triangle
// over a border is cut along it, so the border is a clean line and the mesh
// is as closed as it was. The border is found from the corners: a mesh much
// coarser than the paint (a decimated one) loses the detail of the paint.
func (s *Solid) PaintMesh(tris []v3.Triangle3) []PaintedTriangle {
	f := s.paintOrNone()
	type corner struct {
		shares []Share
		m      Material
	}
	seen := map[v3.Vec]corner{}
	at := func(p v3.Vec) corner {
		c, ok := seen[p]
		if !ok {
			sh := f.SharesAt(p)
			c = corner{sh, nearestShare(sh).Material}
			seen[p] = c
		}
		return c
	}
	dist := func(shares []Share, m Material) float64 {
		for _, sh := range shares {
			if sh.Material == m {
				return sh.Dist
			}
		}
		return 0
	}
	// border is where the edge a b crosses from one's material to the
	// other's. Its two triangles must find the very same point, so it is
	// worked out from the same end whichever way round it is asked.
	border := func(a, b v3.Vec) v3.Vec {
		if b.X < a.X || b.X == a.X && (b.Y < a.Y || b.Y == a.Y && b.Z < a.Z) {
			a, b = b, a
		}
		ca, cb := at(a), at(b)
		da := dist(ca.shares, cb.m) - dist(ca.shares, ca.m)
		db := dist(cb.shares, ca.m) - dist(cb.shares, cb.m)
		t := 0.5
		if da+db > 0 {
			t = da / (da + db)
		}
		return a.Add(b.Sub(a).MulScalar(t))
	}
	out := make([]PaintedTriangle, 0, len(tris))
	add := func(m Material, a, b, c v3.Vec) {
		if a != b && b != c && c != a {
			out = append(out, PaintedTriangle{v3.Triangle3{a, b, c}, m})
		}
	}
	for _, t := range tris {
		m := [3]Material{at(t[0]).m, at(t[1]).m, at(t[2]).m}
		if m[0] == m[1] && m[1] == m[2] {
			add(m[0], t[0], t[1], t[2])
			continue
		}
		if m[0] != m[1] && m[1] != m[2] && m[2] != m[0] {
			mid := t[0].Add(t[1]).Add(t[2]).DivScalar(3)
			for i := range 3 {
				j, k := (i+1)%3, (i+2)%3
				add(m[i], t[i], border(t[i], t[j]), mid)
				add(m[i], t[i], mid, border(t[k], t[i]))
			}
			continue
		}
		i := 0 // the corner that differs from the other two
		for m[(i+1)%3] != m[(i+2)%3] {
			i++
		}
		j, k := (i+1)%3, (i+2)%3
		p, q := border(t[i], t[j]), border(t[k], t[i])
		add(m[i], t[i], p, q)
		add(m[j], p, t[j], t[k])
		add(m[j], p, t[k], q)
	}
	return out
}

// noColor is what a material without a color is shown in.
var noColor = color.RGBA{R: 0xB0, G: 0xB0, B: 0xB0, A: 0xFF}

// RGBA is the material's color, a light grey when it has none.
func (m Material) RGBA() color.RGBA {
	n, err := strconv.ParseUint(m.Color[min(1, len(m.Color)):], 16, 32)
	if err != nil {
		return noColor
	}
	return color.RGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 0xFF}
}

// painted3MF writes a painted solid: one closed mesh, a material on every
// triangle.
func (s *Solid) painted3MF(path string, cells int) {
	raw := render.ToTriangles(s, render.NewMarchingCubesOctree(cells))
	tris := make([]v3.Triangle3, len(raw))
	for i, t := range raw {
		tris[i] = v3.Triangle3{v3.Vec(t[0]), v3.Vec(t[1]), v3.Vec(t[2])}
	}
	faces := s.PaintMesh(tris)
	shown := map[Material]bool{}
	for _, t := range faces {
		shown[t.Material] = true
	}
	// Filament 1 is the first material the part was made of, and so on,
	// without those that show nowhere.
	index := map[Material]int{}
	var mats []threemf.Material
	for _, m := range s.Materials() {
		if !shown[m] {
			continue
		}
		index[m] = len(mats)
		name := m.Label()
		if p := m.Plastic; p != "" && p != name {
			name += " (" + p + ")"
		}
		mats = append(mats, threemf.Material{Name: name, Color: m.RGBA()})
	}
	out := make([]threemf.Triangle, len(faces))
	for i, t := range faces {
		out[i] = threemf.Triangle{Corners: [3]v3sdf.Vec{t.Triangle3[0].Raw(), t.Triangle3[1].Raw(), t.Triangle3[2].Raw()}, Material: index[t.Material]}
	}
	if err := threemf.Write(path, out, mats); err != nil {
		panic(err)
	}
}
