package solid

import (
	"fmt"
	"math"
	"regexp"
	"sort"

	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	"github.com/snowbldr/sdfx/sdf"
	v3sdf "github.com/snowbldr/sdfx/vec/v3"
)

// Material is what a solid, or a region of it, is printed in. The zero
// Material is an unpainted part.
type Material struct {
	Name string `json:"name,omitempty"` // what a slicer lists it as: skin, grip
	// Color is #RRGGBB, or empty for no preference.
	Color string `json:"color,omitempty"`
	// Plastic is the filament: PLA, TPU 95A. strength.Named finds its figures.
	Plastic string `json:"plastic,omitempty"`
}

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func (m Material) check(fn string) {
	if m == (Material{}) {
		panic(fn + ": an empty material; give it a Name, a Color or a Plastic")
	}
	if m.Color != "" && !hexColor.MatchString(m.Color) {
		panic(fmt.Sprintf("%s: color %q; write it as #RRGGBB", fn, m.Color))
	}
}

// Label is the material's name, or else its plastic, or its color.
func (m Material) Label() string {
	for _, s := range []string{m.Name, m.Plastic, m.Color} {
		if s != "" {
			return s
		}
	}
	return "unpainted"
}

// Share is how much of one material there is at a point.
type Share struct {
	Material Material
	// Weight is its part of the mix there; the weights add up to 1. It is
	// all one material but in a blend or a fade.
	Weight float64
	// Dist says whose the point is: the material with the least Dist. Only
	// differences count. Where two are equal is the border between them.
	Dist float64
}

// PaintField is the materials of a solid at every point of space. Every
// point gets the same materials in the same order, some with no weight. The
// slice is the caller's to change.
type PaintField interface {
	SharesAt(p v3.Vec) []Share
}

// painted is a distance field with its paint beside it. The distance is the
// one it wraps, untouched.
type painted struct {
	sdf.SDF3
	paint PaintField
}

// Paint makes all of s one material, over any paint it had. The shape does
// not change. The paint follows s through every later operation: a union
// has each part's own, a smooth union mixes them across the blend, and a
// cut or an intersection keeps those of the solid it is called on.
func (s *Solid) Paint(material Material) *Solid {
	material.check("solid.Paint")
	return s.WithPaintField(onePaint{material})
}

// PaintIn paints the part of s that is inside region, and leaves the rest
// as it is. The shape does not change; region is only a place. A fade is
// the width in mm over which the two mix; the border stays where region
// ends. For a flush inlay paint it this way, not by a union of two solids
// whose surfaces coincide.
func (s *Solid) PaintIn(region *Solid, material Material, fade ...float64) *Solid {
	material.check("solid.PaintIn")
	w := firstOr0(fade)
	if w < 0 {
		panic(fmt.Sprintf("solid.PaintIn: fade %g is negative", w))
	}
	return s.WithPaintField(regionPaint{under: s.paintOrNone(), region: region.SDF3, m: material, fade: w})
}

// WithPaintField returns s with f as its paint, or with none when f is nil.
// It is for code that makes its own fields; Paint and PaintIn cover parts.
func (s *Solid) WithPaintField(f PaintField) *Solid {
	bare := s.SDF3
	if p, ok := bare.(*painted); ok {
		bare = p.SDF3
	}
	if f == nil {
		return &Solid{bare}
	}
	return &Solid{&painted{bare, f}}
}

// PaintField returns the paint of s, or nil when it has none.
func (s *Solid) PaintField() PaintField {
	if p, ok := s.SDF3.(*painted); ok {
		return p.paint
	}
	return nil
}

func (s *Solid) paintOrNone() PaintField {
	if f := s.PaintField(); f != nil {
		return f
	}
	return onePaint{}
}

// Materials returns the materials of s, in the order they came to it. An
// unpainted part of a painted solid is the zero Material; a solid with no
// paint at all has none.
func (s *Solid) Materials() []Material {
	f := s.PaintField()
	if f == nil {
		return nil
	}
	var out []Material
	for _, sh := range f.SharesAt(s.Bounds().Center()) {
		out = append(out, sh.Material)
	}
	return out
}

// MaterialAt returns the material at p, inside s or on its surface: the
// zero Material where it is unpainted.
func (s *Solid) MaterialAt(p v3.Vec) Material {
	return nearestShare(s.paintOrNone().SharesAt(p)).Material
}

// SharesAt returns the mix of materials at p, the largest first and none
// without weight.
func (s *Solid) SharesAt(p v3.Vec) []Share {
	var out []Share
	for _, sh := range s.paintOrNone().SharesAt(p) {
		if sh.Weight > 0 {
			out = append(out, sh)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Weight > out[j].Weight })
	return out
}

// Only returns the part of s that is the given material, as a solid that fits
// against the rest: one body per filament. Its bounds are those of s.
func (s *Solid) Only(material Material) *Solid {
	m := material
	for _, have := range s.Materials() {
		if have == m {
			return (&Solid{&onlySDF3{s: s.SDF3, paint: s.PaintField(), m: m}}).WithPaintField(onePaint{m})
		}
	}
	panic(fmt.Sprintf("solid.Only: nothing is painted %s", m.Label()))
}

func nearestShare(shares []Share) Share {
	best := shares[0]
	for _, sh := range shares[1:] {
		if sh.Dist < best.Dist {
			best = sh
		}
	}
	return best
}

// margin is how far a point is from m's border: negative where it is m.
func margin(shares []Share, m Material) float64 {
	own, other := math.Inf(1), math.Inf(1)
	for _, sh := range shares {
		if sh.Material == m {
			own = sh.Dist
		} else {
			other = math.Min(other, sh.Dist)
		}
	}
	return (own - other) / 2
}

type onlySDF3 struct {
	s     sdf.SDF3
	paint PaintField
	m     Material
}

func (o *onlySDF3) BoundingBox() sdf.Box3 { return o.s.BoundingBox() }
func (o *onlySDF3) Evaluate(p v3sdf.Vec) float64 {
	return math.Max(o.s.Evaluate(p), margin(o.paint.SharesAt(v3.Vec(p)), o.m))
}

// --- The fields ---

type onePaint struct{ m Material }

func (o onePaint) SharesAt(v3.Vec) []Share { return []Share{{Material: o.m, Weight: 1}} }

// movedPaint reads another field at the point that ended up at p.
type movedPaint struct {
	from  PaintField
	back  func(p v3.Vec) v3.Vec
	scale float64 // of its distances
}

func (m movedPaint) SharesAt(p v3.Vec) []Share {
	shares := m.from.SharesAt(m.back(p))
	for i := range shares {
		shares[i].Dist *= m.scale
	}
	return shares
}

type regionPaint struct {
	under  PaintField
	region sdf.SDF3
	m      Material
	fade   float64
}

func (r regionPaint) SharesAt(p v3.Vec) []Share {
	shares := r.under.SharesAt(p)
	d := r.region.Evaluate(p.Raw())
	w := 0.0
	switch {
	case r.fade > 0:
		t := math.Min(math.Max(0.5-d/r.fade, 0), 1)
		w = t * t * (3 - 2*t)
	case d < 0:
		w = 1
	}
	dist := nearestShare(shares).Dist + d
	for i := range shares {
		shares[i].Weight *= 1 - w
	}
	return addShare(shares, Share{r.m, w, dist})
}

// addShare puts a share in, joined with the one of the same material.
func addShare(shares []Share, sh Share) []Share {
	for i := range shares {
		if shares[i].Material == sh.Material {
			shares[i].Weight += sh.Weight
			shares[i].Dist = math.Min(shares[i].Dist, sh.Dist)
			return shares
		}
	}
	return append(shares, sh)
}

// joinedPaint is the paint of a union: at each point that of the nearest
// solid, or a mix when blend is a smooth minimum.
type joinedPaint struct {
	solids []*Solid
	blend  MinFunc
}

func (j joinedPaint) SharesAt(p v3.Vec) []Share {
	raw := p.Raw()
	dist := make([]float64, len(j.solids))
	weight := make([]float64, len(j.solids))
	near := 0
	for i, s := range j.solids {
		dist[i] = s.Evaluate(raw)
		if dist[i] < dist[near] {
			near = i
		}
	}
	weight[near] = 1
	if j.blend != nil {
		// A solid's part of the blend is how much the blended distance moves
		// when its own does, which holds for any smooth minimum.
		const e = 1e-5
		clear(weight)
		weight[0] = 1
		d := dist[0]
		for i := 1; i < len(dist); i++ {
			da := math.Max(j.blend(d+e, dist[i])-j.blend(d-e, dist[i]), 0)
			db := math.Max(j.blend(d, dist[i]+e)-j.blend(d, dist[i]-e), 0)
			if sum := da + db; sum > 0 {
				da, db = da/sum, db/sum
				// Out of the blend's reach one of them is rounding, not paint.
				if db < 1e-6 {
					da, db = 1, 0
				} else if da < 1e-6 {
					da, db = 0, 1
				}
			} else if da, db = 1, 0; dist[i] < d {
				da, db = 0, 1
			}
			for k := range i {
				weight[k] *= da
			}
			weight[i] = db
			d = j.blend(d, dist[i])
		}
	}
	var out []Share
	for i, s := range j.solids {
		shares := s.paintOrNone().SharesAt(p)
		off := dist[i] - nearestShare(shares).Dist
		for _, sh := range shares {
			sh.Weight *= weight[i]
			sh.Dist += off
			out = addShare(out, sh)
		}
	}
	return out
}

// --- Carrying paint through an operation ---

// Each takes the result of an operation and gives it the paint of what went
// in. With nothing painted the result comes back as it is, so an unpainted
// solid is exactly the field it always was.

func (s *Solid) samePaint(out *Solid) *Solid {
	if f := s.PaintField(); f != nil {
		return out.WithPaintField(f)
	}
	return out
}

func (s *Solid) warpedPaint(out *Solid, scale float64, back func(p v3.Vec) v3.Vec) *Solid {
	if f := s.PaintField(); f != nil {
		return out.WithPaintField(movedPaint{f, back, scale})
	}
	return out
}

// transformed applies m, paint and all.
func (s *Solid) transformed(m sdf.M44) *Solid {
	out := &Solid{sdf.Transform3D(s.SDF3, m)}
	if s.PaintField() == nil {
		return out
	}
	inv := m.Inverse()
	return s.warpedPaint(out, 1, func(p v3.Vec) v3.Vec { return v3.Vec(inv.MulPosition(p.Raw())) })
}

func joinPaint(out *Solid, blend MinFunc, solids []*Solid) *Solid {
	for _, s := range solids {
		if s.PaintField() != nil {
			return out.WithPaintField(joinedPaint{append([]*Solid{}, solids...), blend})
		}
	}
	return out
}

// copiedPaint is for a result made of copies of s, each s under a matrix.
func (s *Solid) copiedPaint(out *Solid, blend MinFunc, copies func(add func(m sdf.M44))) *Solid {
	if s.PaintField() == nil {
		return out
	}
	var solids []*Solid
	copies(func(m sdf.M44) { solids = append(solids, s.transformed(m)) })
	return joinPaint(out, blend, solids)
}

func (s *Solid) aroundZ(out *Solid, n int) *Solid {
	return s.copiedPaint(out, nil, func(add func(sdf.M44)) {
		for i := range n {
			add(sdf.RotateZ(2 * math.Pi * float64(i) / float64(n)))
		}
	})
}

func (s *Solid) arrayed(out *Solid, blend MinFunc, nx, ny, nz int, step v3.Vec) *Solid {
	return s.copiedPaint(out, blend, func(add func(sdf.M44)) {
		for x := range nx {
			for y := range ny {
				for z := range nz {
					add(sdf.Translate3d(v3sdf.Vec{X: float64(x) * step.X, Y: float64(y) * step.Y, Z: float64(z) * step.Z}))
				}
			}
		}
	})
}

func (s *Solid) stepped(out *Solid, blend MinFunc, n int, step M44) *Solid {
	return s.copiedPaint(out, blend, func(add func(sdf.M44)) {
		m := sdf.Identity3d()
		for range n {
			add(m)
			m = m.Mul(sdf.M44(step))
		}
	})
}
