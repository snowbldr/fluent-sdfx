// Package feature names the geometry a constructor knows: a cylinder's
// axis and the centres of its ends, a box's six faces, a torus's ring, a
// bolt's seat. A bounding-box anchor (Top, BottomFrontLeft) knows only the
// box round whatever a solid has become; a feature is the face or the axis
// itself, and it turns and moves with the solid.
//
//	boss := feature.Cylinder(20, 4, 0).RotateY(90).TranslateZ(12)
//	boss.Solid                // the solid, exactly as solid.Cylinder(20, 4, 0)... builds it
//	boss.At("Axis").Dir       // (1, 0, 0)
//	boss.At("TopFace").Pos    // (10, 0, 12)
//
// A Set starts from a constructor of the same name and arguments as the
// one in solid, obj or shape, and has the Solid methods that only
// transform: moves, turns, mirrors, scales. There is no method for
// anything else, because after a boolean, a blend or a shell the
// constructor no longer knows where the surface is. Names stay with the
// geometry: turn a box over and its TopFace faces down.
//
// Package history follows its steps with this package, and the Go a
// history exports calls it.
//
// Status: experimental, like anchor. Not in docs/llms.txt yet.
package feature

import (
	"fmt"
	"math"
	"strings"

	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

// Kind is what sort of geometry a feature is, which decides how its
// direction follows a scale.
type Kind string

const (
	Point Kind = "point" // a place, with no direction
	Face  Kind = "face"  // the centre of a flat end or side; Dir is its outward normal
	Axis  Kind = "axis"  // a line or a point on one; Pos is its middle, Dir runs along it
	Ring  Kind = "ring"  // a circle; Pos is its centre, Dir its axis, Radius its radius
)

// Feature is one piece of geometry a constructor knows, where the solid is
// now.
type Feature struct {
	Kind   Kind    `json:"kind"`
	Pos    v3.Vec  `json:"pos"`
	Dir    v3.Vec  `json:"dir"`              // unit; zero for a Point
	Radius float64 `json:"radius,omitempty"` // of a Ring, else 0
}

type named struct {
	name string
	f    Feature
	gone string // why a transform lost this one, "" while it is known
}

// Set is a solid and the features of the constructor that made it. Every
// method returns a new Set and leaves the receiver unchanged.
type Set struct {
	Solid *solid.Solid
	feats []named
}

// Names lists the features the set has, in the constructor's order.
func (s *Set) Names() []string {
	var out []string
	for _, n := range s.feats {
		if n.gone == "" {
			out = append(out, n.name)
		}
	}
	return out
}

// Lookup returns a feature by name, or an error saying what there is.
func (s *Set) Lookup(name string) (Feature, error) {
	for _, n := range s.feats {
		if n.name == name {
			if n.gone != "" {
				return Feature{}, fmt.Errorf("%s is lost: %s", name, n.gone)
			}
			return n.f, nil
		}
	}
	return Feature{}, fmt.Errorf("no feature %s; there are %s", name, strings.Join(s.Names(), ", "))
}

// At returns a feature by name. Panics when the set has none of that name.
func (s *Set) At(name string) Feature {
	f, err := s.Lookup(name)
	if err != nil {
		panic("feature.Set.At: " + err.Error())
	}
	return f
}

// --- Transforms, named and parameterised as on solid.Solid ---

// moved carries the features by v.
func (s *Set) moved(out *solid.Solid, v v3.Vec) *Set {
	r := &Set{Solid: out, feats: append([]named{}, s.feats...)}
	for i := range r.feats {
		r.feats[i].f.Pos = r.feats[i].f.Pos.Add(v)
	}
	return r
}

// Moved is the set after its solid was translated to become `to`, by
// whatever means: a placement on another solid's anchor, for example.
// Panics when `to` is not the same size, so not a translation of it.
func (s *Set) Moved(to *solid.Solid) *Set {
	a, b := s.Solid.Bounds().Box, to.Bounds().Box
	if tol := 1e-9 * (1 + a.Size().Length() + b.Min.Length()); !a.Size().Equals(b.Size(), tol) {
		panic(fmt.Sprintf("feature.Set.Moved: the solid was %v and is now %v; that is not a translation", a.Size(), b.Size()))
	}
	return s.moved(to, b.Min.Sub(a.Min))
}

// Translate moves by v.
func (s *Set) Translate(v v3.Vec) *Set { return s.moved(s.Solid.Translate(v), v) }

// TranslateX moves x along X.
func (s *Set) TranslateX(x float64) *Set { return s.Translate(v3.X(x)) }

// TranslateY moves y along Y.
func (s *Set) TranslateY(y float64) *Set { return s.Translate(v3.Y(y)) }

// TranslateZ moves z along Z.
func (s *Set) TranslateZ(z float64) *Set { return s.Translate(v3.Z(z)) }

// TranslateXY moves x along X and y along Y.
func (s *Set) TranslateXY(x, y float64) *Set { return s.Translate(v3.XY(x, y)) }

// TranslateXZ moves x along X and z along Z.
func (s *Set) TranslateXZ(x, z float64) *Set { return s.Translate(v3.XZ(x, z)) }

// TranslateYZ moves y along Y and z along Z.
func (s *Set) TranslateYZ(y, z float64) *Set { return s.Translate(v3.YZ(y, z)) }

// TranslateXYZ moves x along X, y along Y and z along Z.
func (s *Set) TranslateXYZ(x, y, z float64) *Set { return s.Translate(v3.XYZ(x, y, z)) }

// ZeroZ moves the solid's lowest point to Z 0.
func (s *Set) ZeroZ() *Set { return s.Moved(s.Solid.ZeroZ()) }

// Center moves the centre of the bounding box to the origin.
func (s *Set) Center() *Set { return s.Moved(s.Solid.Center()) }

// CenterAt moves the centre of the bounding box to p.
func (s *Set) CenterAt(p v3.Vec) *Set { return s.Moved(s.Solid.CenterAt(p)) }

// BottomAt moves along Z so the lowest point lies at z.
func (s *Set) BottomAt(z float64) *Set { return s.Moved(s.Solid.BottomAt(z)) }

// TopAt moves along Z so the highest point lies at z.
func (s *Set) TopAt(z float64) *Set { return s.Moved(s.Solid.TopAt(z)) }

// LeftAt moves along X so the minimum X lies at x.
func (s *Set) LeftAt(x float64) *Set { return s.Moved(s.Solid.LeftAt(x)) }

// RightAt moves along X so the maximum X lies at x.
func (s *Set) RightAt(x float64) *Set { return s.Moved(s.Solid.RightAt(x)) }

// FrontAt moves along Y so the minimum Y lies at y.
func (s *Set) FrontAt(y float64) *Set { return s.Moved(s.Solid.FrontAt(y)) }

// BackAt moves along Y so the maximum Y lies at y.
func (s *Set) BackAt(y float64) *Set { return s.Moved(s.Solid.BackAt(y)) }

// RotateX turns angleDeg degrees about the world X axis.
func (s *Set) RotateX(angleDeg float64) *Set {
	return s.mapped("RotateX", s.Solid.RotateX(angleDeg), solid.RotateXMatrix(angleDeg))
}

// RotateY turns angleDeg degrees about the world Y axis.
func (s *Set) RotateY(angleDeg float64) *Set {
	return s.mapped("RotateY", s.Solid.RotateY(angleDeg), solid.RotateYMatrix(angleDeg))
}

// RotateZ turns angleDeg degrees about the world Z axis.
func (s *Set) RotateZ(angleDeg float64) *Set {
	return s.mapped("RotateZ", s.Solid.RotateZ(angleDeg), solid.RotateZMatrix(angleDeg))
}

// RotateAxis turns angleDeg degrees about the line through the origin along axis.
func (s *Set) RotateAxis(axis v3.Vec, angleDeg float64) *Set {
	return s.mapped("RotateAxis", s.Solid.RotateAxis(axis, angleDeg), solid.Rotate3dMatrix(axis, angleDeg))
}

// RotateToVector turns so that direction from points along to.
func (s *Set) RotateToVector(from, to v3.Vec) *Set {
	return s.mapped("RotateToVector", s.Solid.RotateToVector(from, to), solid.RotateToVector(from, to))
}

// MirrorXY mirrors across the XY plane (negates Z).
func (s *Set) MirrorXY() *Set { return s.mapped("MirrorXY", s.Solid.MirrorXY(), solid.MirrorXY()) }

// MirrorXZ mirrors across the XZ plane (negates Y).
func (s *Set) MirrorXZ() *Set { return s.mapped("MirrorXZ", s.Solid.MirrorXZ(), solid.MirrorXZ()) }

// MirrorYZ mirrors across the YZ plane (negates X).
func (s *Set) MirrorYZ() *Set { return s.mapped("MirrorYZ", s.Solid.MirrorYZ(), solid.MirrorYZ()) }

// MirrorXeqY mirrors across the X==Y plane (swaps X and Y).
func (s *Set) MirrorXeqY() *Set {
	return s.mapped("MirrorXeqY", s.Solid.MirrorXeqY(), solid.MirrorXeqY())
}

// Scale multiplies each coordinate by the matching component of v. Face
// normals stay square to their faces; a ring that the scale makes an
// ellipse is lost, because it has no one radius any more.
func (s *Set) Scale(v v3.Vec) *Set { return s.mapped("Scale", s.Solid.Scale(v), solid.Scale3d(v)) }

// ScaleUniform scales by k on every axis. Panics unless k is positive.
func (s *Set) ScaleUniform(k float64) *Set {
	if !(k > 0) {
		panic(fmt.Sprintf("feature.Set.ScaleUniform: k must be positive, got %g", k))
	}
	return s.mapped("ScaleUniform", s.Solid.ScaleUniform(k), solid.Scale3d(v3.XYZ(k, k, k)))
}

// Transform applies the affine matrix m. Panics when m flattens the solid
// or is a projection.
func (s *Set) Transform(m solid.M44) *Set { return s.mapped("Transform", s.Solid.Transform(m), m) }

// Correct scales the field's values; the shape is the same.
func (s *Set) Correct(factor float64) *Set { return s.moved(s.Solid.Correct(factor), v3.Zero) }

// Paint changes what it is printed in; the shape is the same.
func (s *Set) Paint(material solid.Material) *Set { return s.moved(s.Solid.Paint(material), v3.Zero) }

// PaintIn paints the part inside region; the shape is the same.
func (s *Set) PaintIn(region *solid.Solid, material solid.Material, fade ...float64) *Set {
	return s.moved(s.Solid.PaintIn(region, material, fade...), v3.Zero)
}

// WithBounds changes the reported bounds; the shape is the same.
func (s *Set) WithBounds(bb solid.Box3) *Set { return s.moved(s.Solid.WithBounds(bb), v3.Zero) }

// mapped carries the features through an affine map.
func (s *Set) mapped(op string, out *solid.Solid, m solid.M44) *Set {
	a := m.Values() // row major
	if a[12] != 0 || a[13] != 0 || a[14] != 0 || a[15] != 1 {
		panic("feature.Set." + op + ": the matrix is a projection, not an affine map")
	}
	r0, r1, r2 := v3.XYZ(a[0], a[1], a[2]), v3.XYZ(a[4], a[5], a[6]), v3.XYZ(a[8], a[9], a[10])
	// The cofactor rows map normals: a face stays square to its normal
	// under a map that does not keep angles.
	c0, c1, c2 := r1.Cross(r2), r2.Cross(r0), r0.Cross(r1)
	det := r0.Dot(c0)
	if size := r0.Length() * r1.Length() * r2.Length(); math.Abs(det) <= 1e-12*size || size == 0 {
		panic("feature.Set." + op + ": the matrix flattens the solid")
	}
	along := func(v v3.Vec) v3.Vec { return v3.XYZ(r0.Dot(v), r1.Dot(v), r2.Dot(v)) }
	normal := func(v v3.Vec) v3.Vec {
		return v3.XYZ(c0.Dot(v), c1.Dot(v), c2.Dot(v)).MulScalar(math.Copysign(1, det)).Normalize()
	}
	r := &Set{Solid: out, feats: append([]named{}, s.feats...)}
	for i := range r.feats {
		n := &r.feats[i]
		if n.gone != "" {
			continue
		}
		n.f.Pos = m.MulPosition(n.f.Pos)
		switch n.f.Kind {
		case Axis:
			n.f.Dir = along(n.f.Dir).Normalize()
		case Face:
			n.f.Dir = normal(n.f.Dir)
		case Ring:
			// Still a circle only if its plane keeps its angles.
			u := n.f.Dir.Cross(v3.X(1))
			if math.Abs(n.f.Dir.X) > 0.9 {
				u = n.f.Dir.Cross(v3.Y(1))
			}
			u = u.Normalize()
			p, q := along(u), along(n.f.Dir.Cross(u))
			if l := p.Length(); math.Abs(l-q.Length()) > 1e-9*l || math.Abs(p.Dot(q)) > 1e-9*l*l {
				n.gone = op + " makes the ring an ellipse"
				continue
			}
			n.f.Radius *= p.Length()
			n.f.Dir = normal(n.f.Dir)
		}
	}
	return r
}
