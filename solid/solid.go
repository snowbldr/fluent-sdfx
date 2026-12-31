package solid

import (
	"fmt"
	"math"
	"sort"
	"sync/atomic"

	"github.com/snowbldr/fluent-sdfx/plane"
	flrender "github.com/snowbldr/fluent-sdfx/render"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	"github.com/snowbldr/sdfx/render"
	"github.com/snowbldr/sdfx/sdf"
	v3sdf "github.com/snowbldr/sdfx/vec/v3"
	v3isdf "github.com/snowbldr/sdfx/vec/v3i"
)

// requireSDF3 panics with a fluent context if s is nil. CAD-geometry SDFs
// must never be nil: this catches programming errors at the wrap site
// rather than letting them surface later as a nil-pointer dereference deep
// in a render call.
func requireSDF3(name string, s sdf.SDF3) {
	if s == nil {
		panic(name + ": nil sdf.SDF3 (likely a programming error)")
	}
}

// Solid is an immutable 3D solid: a signed distance field (sdf.SDF3) plus
// the fluent API. Every method returns a new *Solid and leaves the receiver
// unchanged, so a chain can be branched and reused freely. Coordinates are
// world space in whatever unit the model uses (mm by convention): +X right,
// +Y back, +Z up.
type Solid struct {
	sdf.SDF3
}

func v3Slice(pts []v3.Vec) []v3sdf.Vec {
	out := make([]v3sdf.Vec, len(pts))
	for i, p := range pts {
		out[i] = v3sdf.Vec(p)
	}
	return out
}

// New wraps a raw SDF3 (with optional error) into a Solid. Panics if
// err is non-nil OR if the SDF3 is nil: both are programming errors.
func New(sdf sdf.SDF3, err error) *Solid {
	if err != nil {
		panic(err)
	}
	requireSDF3("solid.New", sdf)
	return &Solid{sdf}
}

// Wrap wraps a raw SDF3 into a Solid (no error). Panics on nil: letting
// a nil through here would surface later as a nil-pointer dereference
// inside the renderer, far from where the bug was introduced.
func Wrap(sdf sdf.SDF3) *Solid {
	requireSDF3("solid.Wrap", sdf)
	return &Solid{sdf}
}

// --- Constructors ---

// Cylinder returns a cylinder of the given height and radius, centered at
// the origin and oriented along Z. round adds a fillet of that radius
// where the cylindrical surface meets the end caps; pass 0 for sharp edges.
// Panics on negative dimensions.
func Cylinder(height, radius, round float64) *Solid {
	return New(sdf.Cylinder3D(height, radius, round))
}

// Box returns an axis-aligned box of the given size, centered at the origin.
// round adds a fillet of that radius on every edge; pass 0 for sharp edges.
// Panics if any size component is negative or if round exceeds half the
// smallest dimension.
func Box(size v3.Vec, round float64) *Solid {
	if half := math.Min(size.X, math.Min(size.Y, size.Z)) / 2; round > half {
		panic(fmt.Sprintf("solid.Box: round %g exceeds half the smallest dimension (%g); the fillets would overlap", round, half))
	}
	return New(sdf.Box3D(v3sdf.Vec(size), round))
}

// Sphere returns a sphere of the given radius, centered at the origin.
// Panics on negative radius.
func Sphere(radius float64) *Solid {
	return New(sdf.Sphere3D(radius))
}

// Cone returns a truncated cone of the given height with bottom radius r0
// and top radius r1, centered at the origin and oriented along Z. Pass r1=0
// for a tip; r0==r1 reduces to a cylinder. round adds a fillet of that
// radius at the base/top edges.
func Cone(height, r0, r1, round float64) *Solid {
	return New(sdf.Cone3D(height, r0, r1, round))
}

// Extrude linearly extrudes a 2D profile to a solid of the given height.
//
// The profile argument accepts any sdf.SDF2: notably *shape.Shape, which
// embeds sdf.SDF2. This keeps the package free of a back-reference to
// shape so the shape package can import solid and attach fluent methods.
func Extrude(profile sdf.SDF2, height float64) *Solid {
	return &Solid{sdf.Extrude3D(profile, height)}
}

// Slice cuts a planar cross-section through a solid and returns it as a
// raw sdf.SDF2. Wrap with shape.Wrap2D for the full *shape.Shape fluent
// API, or use shape.Slice / solid.SliceShape helpers.
func Slice(s *Solid, origin, normal v3.Vec) sdf.SDF2 {
	return sdf.Slice2D(s.SDF3, v3sdf.Vec(origin), v3sdf.Vec(normal))
}

// TwistExtrude linearly extrudes a 2D profile to the given height while
// rotating it twistDeg degrees from bottom to top, useful for twisted
// columns, fluted bars, and helical decorative shapes.
func TwistExtrude(profile sdf.SDF2, height, twistDeg float64) *Solid {
	return &Solid{sdf.TwistExtrude3D(profile, height, twistDeg*math.Pi/180)}
}

// Screw sweeps a 2D thread profile along a helical path. height is the axial
// length, start is the starting Z, pitch is the axial advance per
// revolution, and num is the number of starts (parallel helices). Pair with
// sdfx's thread-profile constructors (e.g. obj.Thread*) to build a screw or nut.
func Screw(profile sdf.SDF2, height, start, pitch float64, num int) *Solid {
	return New(sdf.Screw3D(profile, height, start, pitch, num))
}

// UnionAll combines multiple solids into one. Panics on zero arguments:
// there's no sensible result for "union of nothing"; pass at least one solid.
func UnionAll(solids ...*Solid) *Solid {
	if len(solids) == 0 {
		panic("solid.UnionAll: at least one solid required")
	}
	if len(solids) == 1 {
		return solids[0]
	}
	sdf3s := make([]sdf.SDF3, len(solids))
	for i, s := range solids {
		sdf3s[i] = s.SDF3
	}
	return joinPaint(&Solid{sdf.Union3D(sdf3s...)}, nil, solids)
}

// Bounds returns the solid's 3D axis-aligned bounding box as a fluent v3.Box.
// Use this instead of BoundingBox when you want the fluent box API
// (BoundingBox returns sdfx's raw sdf.Box3).
func (s *Solid) Bounds() Box3 {
	return wrapBox3(v3.FromSDF(s.SDF3.BoundingBox()))
}

// --- Transform methods ---

// ZeroZ translates the solid along Z so its bounding box minimum Z lands at 0.
// X and Y are untouched. This is the "sit it on the print bed" move: a solid
// spanning Z 4..10 comes back spanning 0..6.
func (s *Solid) ZeroZ() *Solid {
	return s.transformed(sdf.Translate3d(v3sdf.Vec{Z: -s.SDF3.BoundingBox().Min.Z}))
}

// Translate moves the solid by v, adding v.X, v.Y and v.Z to every point.
func (s *Solid) Translate(v v3.Vec) *Solid {
	return s.transformed(sdf.Translate3d(v3sdf.Vec(v)))
}

// TranslateX moves the solid x along X; Y and Z are unchanged.
func (s *Solid) TranslateX(x float64) *Solid { return s.Translate(v3.X(x)) }

// TranslateY moves the solid y along Y; X and Z are unchanged.
func (s *Solid) TranslateY(y float64) *Solid { return s.Translate(v3.Y(y)) }

// TranslateZ moves the solid z along Z; X and Y are unchanged.
func (s *Solid) TranslateZ(z float64) *Solid { return s.Translate(v3.Z(z)) }

// TranslateXY moves the solid x along X and y along Y; Z is unchanged.
func (s *Solid) TranslateXY(x, y float64) *Solid { return s.Translate(v3.XY(x, y)) }

// TranslateXZ moves the solid x along X and z along Z; Y is unchanged.
func (s *Solid) TranslateXZ(x, z float64) *Solid { return s.Translate(v3.XZ(x, z)) }

// TranslateYZ moves the solid y along Y and z along Z; X is unchanged.
func (s *Solid) TranslateYZ(y, z float64) *Solid { return s.Translate(v3.YZ(y, z)) }

// TranslateXYZ moves the solid x along X, y along Y and z along Z.
func (s *Solid) TranslateXYZ(x, y, z float64) *Solid { return s.Translate(v3.XYZ(x, y, z)) }

// RotateX rotates the solid angleDeg degrees about the world X axis, by the
// right-hand rule: RotateX(90) sends +Y to +Z and +Z to -Y. The rotation is
// about the axis through the origin, so an off-axis solid swings around it
// rather than spinning in place.
func (s *Solid) RotateX(angleDeg float64) *Solid {
	return s.transformed(sdf.RotateX(angleDeg * math.Pi / 180))
}

// RotateY rotates the solid angleDeg degrees about the world Y axis, by the
// right-hand rule: RotateY(90) sends +Z to +X and +X to -Z. The rotation is
// about the axis through the origin, so an off-axis solid swings around it
// rather than spinning in place.
func (s *Solid) RotateY(angleDeg float64) *Solid {
	return s.transformed(sdf.RotateY(angleDeg * math.Pi / 180))
}

// RotateZ rotates the solid angleDeg degrees about the world Z axis, by the
// right-hand rule: RotateZ(90) sends +X to +Y and +Y to -X. The rotation is
// about the axis through the origin, so an off-axis solid swings around it
// rather than spinning in place.
func (s *Solid) RotateZ(angleDeg float64) *Solid {
	return s.transformed(sdf.RotateZ(angleDeg * math.Pi / 180))
}

// RotateAxis rotates the solid angleDeg degrees about the line through the
// origin along axis, by the right-hand rule. axis is normalized internally,
// so it need not be a unit vector, but it must be non-zero.
func (s *Solid) RotateAxis(axis v3.Vec, angleDeg float64) *Solid {
	return s.transformed(sdf.Rotate3d(v3sdf.Vec(axis), angleDeg*math.Pi/180))
}

// RotateToVector rotates the solid so that the 'from' direction aligns with the 'to' direction.
func (s *Solid) RotateToVector(from, to v3.Vec) *Solid {
	return s.transformed(sdf.RotateToVector(v3sdf.Vec(from), v3sdf.Vec(to)))
}

// Scale multiplies each coordinate by the matching component of v, about the
// world origin. A solid away from the origin therefore moves as well as
// grows: a 2x2x2 box centered at x=10 scaled by (2,1,1) ends up 4 wide and
// centered at x=20. Non-uniform scaling also breaks the exact-distance
// property of the field; use ScaleUniform when distance must be preserved.
func (s *Solid) Scale(v v3.Vec) *Solid {
	return s.transformed(sdf.Scale3d(v3sdf.Vec(v)))
}

// ScaleUniform scales uniformly on all axes. Unlike Scale, distance is preserved.
func (s *Solid) ScaleUniform(k float64) *Solid {
	return s.warpedPaint(&Solid{sdf.ScaleUniform3D(s.SDF3, k)}, k, func(p v3.Vec) v3.Vec { return p.DivScalar(k) })
}

// Transform applies the 4x4 homogeneous matrix m to the solid in world space.
// Build m with the package helpers (Translate3d, RotateXMatrix, Scale3d,
// MirrorXY, Rotate3dMatrix, ...) and compose them with M44.Mul.
func (s *Solid) Transform(m M44) *Solid {
	return s.transformed(sdf.M44(m))
}

// MirrorXY mirrors across the XY plane (negates Z).
func (s *Solid) MirrorXY() *Solid {
	return s.transformed(sdf.MirrorXY())
}

// MirrorXZ mirrors across the XZ plane (negates Y).
func (s *Solid) MirrorXZ() *Solid {
	return s.transformed(sdf.MirrorXZ())
}

// MirrorYZ mirrors across the YZ plane (negates X).
func (s *Solid) MirrorYZ() *Solid {
	return s.transformed(sdf.MirrorYZ())
}

// MirrorXeqY mirrors across the X==Y plane (swaps X and Y).
func (s *Solid) MirrorXeqY() *Solid {
	return s.transformed(sdf.MirrorXeqY())
}

// Center translates the solid so its bounding box center is at the origin.
func (s *Solid) Center() *Solid {
	bb := s.Bounds()
	center := bb.Center()
	return s.Translate(center.Neg())
}

// --- Boolean methods ---

// Union returns the union of s and any number of other solids. With no
// arguments, returns s unchanged.
func (s *Solid) Union(other ...*Solid) *Solid {
	if len(other) == 0 {
		return s
	}
	sdf3s := make([]sdf.SDF3, len(other)+1)
	sdf3s[0] = s.SDF3
	for i, o := range other {
		sdf3s[i+1] = o.SDF3
	}
	return joinPaint(&Solid{sdf.Union3D(sdf3s...)}, nil, append([]*Solid{s}, other...))
}

// Add is an alias for Union.
func (s *Solid) Add(other ...*Solid) *Solid {
	return s.Union(other...)
}

// Intersect returns the intersection of s with any number of other solids.
// With no arguments, returns s unchanged.
func (s *Solid) Intersect(other ...*Solid) *Solid {
	if len(other) == 0 {
		return s
	}
	sdf3s := make([]sdf.SDF3, len(other))
	for i, o := range other {
		sdf3s[i] = o.SDF3
	}
	return s.samePaint(&Solid{sdf.Intersect3D(s.SDF3, sdf.Union3D(sdf3s...))})
}

// Cut subtracts the union of any number of other solids from s. With no
// arguments, returns s unchanged.
func (s *Solid) Cut(other ...*Solid) *Solid {
	if len(other) == 0 {
		return s
	}
	sdf3s := make([]sdf.SDF3, len(other))
	for i, o := range other {
		sdf3s[i] = o.SDF3
	}
	return s.samePaint(&Solid{sdf.Difference3D(s.SDF3, sdf.Union3D(sdf3s...))})
}

// Difference is an alias for Cut.
func (s *Solid) Difference(other ...*Solid) *Solid {
	return s.Cut(other...)
}

// --- Smooth boolean methods ---

// SmoothUnion blends s with other solids using the given MinFunc.
func (s *Solid) SmoothUnion(min MinFunc, other ...*Solid) *Solid {
	all := make([]*Solid, 0, len(other)+1)
	all = append(all, s)
	all = append(all, other...)
	return SmoothUnion(min, all...)
}

// SmoothAdd is an alias for SmoothUnion.
func (s *Solid) SmoothAdd(min MinFunc, other ...*Solid) *Solid {
	return s.SmoothUnion(min, other...)
}

// SmoothCut subtracts the union of tools from s, blended with the given MaxFunc.
func (s *Solid) SmoothCut(max MaxFunc, tools ...*Solid) *Solid {
	return SmoothDifference(max, s, tools...)
}

// SmoothDifference is an alias for SmoothCut.
func (s *Solid) SmoothDifference(max MaxFunc, tools ...*Solid) *Solid {
	return SmoothDifference(max, s, tools...)
}

// SmoothIntersect intersects s with the union of others, blended with the given MaxFunc.
func (s *Solid) SmoothIntersect(max MaxFunc, other ...*Solid) *Solid {
	return SmoothIntersection(max, s, other...)
}

// --- 3D → 2D cross-section methods ---

// Slice2D cuts a planar cross-section through the solid and returns it as a
// raw sdf.SDF2. Wrap with shape.Wrap2D (or use shape.SliceOf) for the fluent
// *shape.Shape API.
func (s *Solid) Slice2D(origin, normal v3.Vec) sdf.SDF2 {
	return sdf.Slice2D(s.SDF3, v3sdf.Vec(origin), v3sdf.Vec(normal))
}

// SliceAt cuts a cross-section at the given plane. Wrap with shape.Wrap2D
// (or use shape.SliceAt) for the fluent *shape.Shape API.
func (s *Solid) SliceAt(p plane.Plane) sdf.SDF2 {
	return s.Slice2D(p.Origin, p.Normal)
}

// --- Modification methods ---

// Shrink returns a new solid inset by the given amount on all surfaces.
func (s *Solid) Shrink(amount float64) *Solid {
	return s.samePaint(&Solid{&offsetSDF3{s.SDF3, amount}})
}

// Grow returns a new solid expanded by the given amount on all surfaces.
func (s *Solid) Grow(amount float64) *Solid {
	return s.samePaint(&Solid{&offsetSDF3{s.SDF3, -amount}})
}

// Correct scales an SDF's distance values without changing the shape.
// Factor < 1 makes the octree renderer explore more cells, fixing holes
// caused by operations like TwistExtrude3D that overestimate distances.
func (s *Solid) Correct(factor float64) *Solid {
	return s.samePaint(&Solid{&correctedSDF3{s.SDF3, factor}})
}

// CutPlane cuts the solid along a plane. The solid on the normal side remains.
func (s *Solid) CutPlane(point, normal v3.Vec) *Solid {
	return s.samePaint(&Solid{sdf.Cut3D(s.SDF3, v3sdf.Vec(point), v3sdf.Vec(normal))})
}

// Split cuts the solid along a plane and returns both halves.
// The first result is the half on the plane's normal side; the second
// is the opposite side.
func (s *Solid) Split(p plane.Plane) (*Solid, *Solid) {
	return s.CutPlane(p.Origin, p.Normal), s.CutPlane(p.Origin, p.Normal.Neg())
}

// Elongate stretches the solid by the given amounts along each axis.
func (s *Solid) Elongate(h v3.Vec) *Solid {
	half := v3.XYZ(math.Abs(h.X)/2, math.Abs(h.Y)/2, math.Abs(h.Z)/2)
	return s.warpedPaint(&Solid{sdf.Elongate3D(s.SDF3, v3sdf.Vec(h))}, 1, func(p v3.Vec) v3.Vec { return p.Sub(p.Clamp(half.Neg(), half)) })
}

// Shell hollows out the solid, leaving a shell of the given thickness.
func (s *Solid) Shell(thickness float64) *Solid {
	return s.samePaint(New(sdf.Shell3D(s.SDF3, thickness)))
}

// Offset expands (positive) or contracts (negative) the solid by the given
// distance along its surface normal.
func (s *Solid) Offset(distance float64) *Solid {
	return s.samePaint(Wrap(sdf.Offset3D(s.SDF3, distance)))
}

// --- Pattern/array methods ---

// Array creates an XYZ grid array of the solid.
func (s *Solid) Array(numX, numY, numZ int, step v3.Vec) *Solid {
	return s.arrayed(&Solid{sdf.Array3D(s.SDF3, v3isdf.Vec{X: numX, Y: numY, Z: numZ}, v3sdf.Vec(step))}, nil, numX, numY, numZ, step)
}

// SmoothArray creates an XYZ grid array using min for blending adjacent copies.
// Pair with PolyMin / RoundMin etc.
func (s *Solid) SmoothArray(numX, numY, numZ int, step v3.Vec, min sdf.MinFunc) *Solid {
	arr := sdf.Array3D(s.SDF3, v3isdf.Vec{X: numX, Y: numY, Z: numZ}, v3sdf.Vec(step))
	arr.(*sdf.ArraySDF3).SetMin(min)
	return s.arrayed(&Solid{arr}, min, numX, numY, numZ, step)
}

// RotateCopyZ creates N copies of the solid evenly spaced around the Z axis.
//
// The underlying sdfx fold maps every query point into a single canonical
// sector (about Z) centered at angle 0 with half-width 180°/n. Two
// practical constraints follow:
//
//   - The source's angular extent in XY must be < 360°/n. Wider sources
//     alias onto themselves; use RotateUnionZ for those.
//   - The source must sit inside the canonical sector. RotateCopyZ
//     auto-recenters by inferring the source's angle from the XY of its
//     bounding-box center and rotating about Z to canonical before the
//     fold. Use RotateCopyAtZ for an explicit, intent-preserving variant.
//
// Panics if n <= 0 or if the source's angular extent (estimated from its
// bounding-box corners projected to XY) exceeds 360°/n; recentering
// can't save those, and RotateUnionZ is the right tool.
func (s *Solid) RotateCopyZ(n int) *Solid {
	if n <= 0 {
		panic(fmt.Errorf("solid.RotateCopyZ: n must be > 0, got %d", n))
	}
	bb := s.Bounds()
	c := bb.Center()
	// Bbox center on the Z axis: assume the source is rotationally
	// symmetric about Z (a ring, a centered cylinder): the inferred
	// angle is meaningless and the bbox-based extent check would
	// falsely panic on rotationally symmetric solids whose XY bbox
	// spans 270°. Skip both recenter and check.
	if isNearAxisZ(c, bb.Size()) {
		return s.aroundZ(&Solid{sdf.RotateCopy3D(s.SDF3, n)}, n)
	}
	// Validate angular extent on the incoming bbox. Extent is invariant
	// under rotation about Z, so checking before the recenter rotation
	// avoids the AABB-of-rotated-AABB growth that compounds every
	// Transform3D and would otherwise produce false positives at the
	// sector boundary.
	checkAngularExtentZ("RotateCopyZ", bb.Box, n)
	atDeg := math.Atan2(c.Y, c.X) * 180 / math.Pi
	flat := s.RotateZ(-atDeg)
	folded := flat.aroundZ(&Solid{sdf.RotateCopy3D(flat.SDF3, n)}, n)
	return folded.RotateZ(atDeg)
}

// RotateCopyAtZ creates N copies of the solid evenly spaced around the Z
// axis, with the first copy centered at angle atDeg (degrees, CCW about
// +Z). The solid is assumed to already sit in the canonical sector
// centered at angle 0, typically because the caller built it that way
// (e.g., a wedge symmetric about the +X half-plane). The fold is
// performed at canonical 0 and the resulting union is rotated about Z to
// atDeg.
//
// Prefer this over RotateCopyZ when expressing "N copies, first one at
// angle X": it documents intent and avoids relying on the auto-recenter
// inferring it from the bounding-box center.
//
// Panics if n <= 0 or if the source's angular extent (estimated from its
// bounding-box corners projected to XY) exceeds 360°/n; see RotateCopyZ
// for the constraint.
func (s *Solid) RotateCopyAtZ(n int, atDeg float64) *Solid {
	if n <= 0 {
		panic(fmt.Errorf("solid.RotateCopyAtZ: n must be > 0, got %d", n))
	}
	bb := s.Bounds()
	// Bbox-on-Z-axis sources are assumed rotationally symmetric (see
	// RotateCopyZ for the same reasoning): skip the extent check.
	if !isNearAxisZ(bb.Center(), bb.Size()) {
		checkAngularExtentZ("RotateCopyAtZ", bb.Box, n)
	}
	out := s.aroundZ(&Solid{sdf.RotateCopy3D(s.SDF3, n)}, n)
	if atDeg == 0 {
		return out
	}
	return out.RotateZ(atDeg)
}

func checkAngularExtentZ(fn string, bb v3.Box, n int) {
	if n <= 1 {
		return
	}
	sectorWidth := 360.0 / float64(n)
	extent := angularExtentZDeg(bb)
	if extent > sectorWidth*(1+1e-9)+1e-12 {
		panic(fmt.Errorf("solid.%s: source angular extent %.3f° exceeds sector width %.3f° (n=%d); use RotateUnionZ for wider sources", fn, extent, sectorWidth, n))
	}
}

// angularExtentZDeg returns the angular extent (in degrees) of the bbox's
// 8 corners projected to the XY plane and seen from the Z axis: the
// width of the smallest arc that covers all of them. Robust across the
// ±π wrap: angles are sorted and the largest empty gap is removed from
// the full circle.
//
// Returns 0 when every projected corner sits on the Z axis (extent is
// meaningless for those, handled separately by isNearAxisZ).
func angularExtentZDeg(bb v3.Box) float64 {
	verts := bb.Vertices()
	angles := make([]float64, 0, len(verts))
	for _, v := range verts {
		if v.X == 0 && v.Y == 0 {
			continue
		}
		angles = append(angles, math.Atan2(v.Y, v.X))
	}
	if len(angles) == 0 {
		return 0
	}
	sort.Float64s(angles)
	largestGap := 2*math.Pi + angles[0] - angles[len(angles)-1]
	for i := 1; i < len(angles); i++ {
		if g := angles[i] - angles[i-1]; g > largestGap {
			largestGap = g
		}
	}
	return (2*math.Pi - largestGap) * 180 / math.Pi
}

// isNearAxisZ reports whether the bbox center's XY projection is close
// enough to the origin that atan2 of its position is meaningless: for
// symmetric rings or solids already centered on Z, the inferred angle
// would oscillate on floating-point noise. Threshold is relative to the
// bbox size.
func isNearAxisZ(center, size v3.Vec) bool {
	const eps = 1e-9
	scale := size.MaxComponent()
	if scale < 1 {
		scale = 1
	}
	xy := math.Hypot(center.X, center.Y)
	return xy <= eps*scale
}

// RotateUnionZ creates a union of the solid rotated N times by the given step matrix.
// Useful for creating patterns with custom rotation + translation per step.
func (s *Solid) RotateUnionZ(n int, step M44) *Solid {
	return s.stepped(&Solid{sdf.RotateUnion3D(s.SDF3, n, sdf.M44(step))}, nil, n, step)
}

// SmoothRotateUnionZ creates N rotated copies blended with min.
func (s *Solid) SmoothRotateUnionZ(n int, step M44, min sdf.MinFunc) *Solid {
	ru := sdf.RotateUnion3D(s.SDF3, n, sdf.M44(step))
	ru.(*sdf.RotateUnionSDF3).SetMin(min)
	return s.stepped(&Solid{ru}, min, n, step)
}

// Multi creates a union of the solid at the given positions. Variadic so
// you can write `hole.Multi(v3.X(5), v3.X(-5))` directly; pass a slice
// with `hole.Multi(positions...)`. With no positions, returns s unchanged,
// useful when feeding from a layout helper that may produce zero
// positions for an edge-case parameter (e.g., layout.Polar(r, 0)).
func (s *Solid) Multi(positions ...v3.Vec) *Solid {
	if len(positions) == 0 {
		return s
	}
	return s.copiedPaint(&Solid{sdf.Multi3D(s.SDF3, v3Slice(positions))}, nil, func(add func(sdf.M44)) {
		for _, p := range positions {
			add(sdf.Translate3d(p.Raw()))
		}
	})
}

// LineOf creates a union of the solid along a line from p0 to p1.
// The pattern string controls placement: 'x' places a copy, any other char
// skips. With an empty or all-skip pattern, returns s unchanged.
func (s *Solid) LineOf(p0, p1 v3.Vec, pattern string) *Solid {
	hasCopy := false
	for _, c := range pattern {
		if c == 'x' {
			hasCopy = true
			break
		}
	}
	if !hasCopy {
		return s
	}
	return s.copiedPaint(&Solid{sdf.LineOf3D(s.SDF3, v3sdf.Vec(p0), v3sdf.Vec(p1), pattern)}, nil, func(add func(sdf.M44)) {
		x, dx := p0, p1.Sub(p0).DivScalar(float64(len(pattern)))
		for _, c := range pattern {
			if c == 'x' {
				add(sdf.Translate3d(x.Raw()))
			}
			x = x.Add(dx)
		}
	})
}

// Orient creates a union of the solid oriented along each direction vector.
// base is the original orientation vector of the solid.
func (s *Solid) Orient(base v3.Vec, directions []v3.Vec) *Solid {
	return s.copiedPaint(&Solid{sdf.Orient3D(s.SDF3, v3sdf.Vec(base), v3Slice(directions))}, nil, func(add func(sdf.M44)) {
		for _, d := range directions {
			add(sdf.RotateToVector(base.Raw(), d.Raw()))
		}
	})
}

// --- Sampling methods ---

// Voxel samples the solid into a voxel grid and returns an SDF3 that trilinearly interpolates it.
// meshCells is the resolution on the longest axis; progress receives 0-1 sampling progress (may be nil).
func (s *Solid) Voxel(meshCells int, progress chan float64) *Solid {
	return s.samePaint(&Solid{sdf.NewVoxelSDF3(s.SDF3, meshCells, progress)})
}

// Benchmark reports the evaluation speed of the solid's SDF3.
func (s *Solid) Benchmark(description string) {
	sdf.BenchmarkSDF3(description, s.SDF3)
}

// Normal returns the surface normal at point p, computed via finite
// differences with sample step eps. p does not need to lie on the surface.
func (s *Solid) Normal(p v3.Vec, eps float64) v3.Vec {
	return v3.Vec(sdf.Normal3(s.SDF3, v3sdf.Vec(p), eps))
}

// Raycast sphere-traces a ray from `from` in direction `dir` until it hits
// the solid's surface. scaleAndSigmoid > 0 enables sigmoid scaling for
// non-Lipschitz SDFs, stepScale < 1 trades evaluations for precision,
// epsilon is the surface-hit threshold, maxDist caps the trace length, and
// maxSteps caps iteration count. Returns the collision point, the distance
// traveled (negative if no hit), and the number of steps taken.
func (s *Solid) Raycast(from, dir v3.Vec, scaleAndSigmoid, stepScale, epsilon, maxDist float64, maxSteps int) (v3.Vec, float64, int) {
	hit, t, steps := sdf.Raycast3(s.SDF3, v3sdf.Vec(from), v3sdf.Vec(dir), scaleAndSigmoid, stepScale, epsilon, maxDist, maxSteps)
	return v3.Vec(hit), t, steps
}

// --- Render methods ---

// MinCells is the floor applied by CellsFor so sub-mm parts (e.g. a 1 mm
// sphere at 3 cells/mm, which would otherwise give 3 cells and render as
// an empty mesh) still produce a recognizable shape.
//
// Set this once at program startup. It's a plain int with no synchronization,
// so concurrent writes from different goroutines are racy: use SetMinCells
// for in-flight changes if you really need them, but the typical usage is
// "set in main(), never touched again."
var MinCells = 32

// SetMinCells atomically updates the MinCells floor used by CellsFor.
// Safe to call from any goroutine. Reading via plain MinCells is also safe
// when no concurrent writer is running; SetMinCells exists for the rare
// case of dynamic re-tuning during a render pipeline.
func SetMinCells(n int) { atomic.StoreInt64(&minCellsAtomic, int64(n)); MinCells = n }

var minCellsAtomic int64 = 32

func minCells() int {
	if v := atomic.LoadInt64(&minCellsAtomic); v != int64(MinCells) {
		return int(v)
	}
	return MinCells
}

// STL renders the solid to an STL file using the parallel octree renderer.
//
// cellsPerMM is a mesh density, cells per millimeter along the longest
// bounding-box axis, so the same value gives proportional detail across
// parts of different sizes. Examples:
//
//	500 mm enclosure, preview        → 0.2   (100 cells)
//	500 mm enclosure, final          → 2.0   (1000 cells)
//	50 mm bracket, typical           → 5.0   (250 cells)
//	10 mm gear, detailed             → 20.0  (200 cells)
//	1 mm sphere                      → 12.0  (floored to MinCells=32)
//
// Render time scales roughly with cells³, so halving cellsPerMM is ~8×
// faster: drop it low for iteration, crank it for final output. Tiny
// parts are floored at MinCells cells (see MinCells) so they don't
// render as empty.
//
// Optional decimate values: decimate[0] (0-1) enables decimation and sets
// per-pass aggressiveness (passes repeat to a fixed point, so decimate[1]
// (the max surface deviation in mm, default flrender.DefaultDecimateMaxError)
// is what determines the final size, not the ratio). Flat faces are
// detected, snapped exactly planar (undoing marching-cubes ripple), and
// collapse to a handful of triangles regardless of how tight the deviation
// cap is; the cap only limits how far curved detail can be simplified.
func (s *Solid) STL(path string, cellsPerMM float64, decimate ...float64) {
	flrender.ToSTL(s, path, render.NewMarchingCubesOctree(CellsFor(s, cellsPerMM)), decimate...)
}

// ThreeMF renders the solid to a 3MF file using the parallel octree renderer.
//
// cellsPerMM is a mesh density, cells per millimeter along the longest
// bounding-box axis, so the same value gives proportional detail across
// parts of different sizes. See STL for a table of typical values and
// notes on the MinCells floor.
//
// A painted solid (Paint, PaintIn) is written with a material on every
// triangle, which slicers with several filaments offer to assign.
func (s *Solid) ThreeMF(path string, cellsPerMM float64) {
	if s.PaintField() != nil {
		s.painted3MF(path, CellsFor(s, cellsPerMM))
		return
	}
	flrender.To3MF(s, path, CellsFor(s, cellsPerMM))
}

// CellsFor returns the cell count along the longest bounding-box axis
// for a given mesh density, floored at MinCells.
//
// The result is ceil(longestAxis_mm * cellsPerMM), clamped up to MinCells
// so sub-mm parts don't collapse to zero or single-cell renders that
// marching cubes emits as empty meshes.
func CellsFor(s *Solid, cellsPerMM float64) int {
	size := s.SDF3.BoundingBox().Size()
	longest := math.Max(math.Max(size.X, size.Y), size.Z)
	cells := int(math.Ceil(longest * cellsPerMM))
	if min := minCells(); cells < min {
		cells = min
	}
	return cells
}

type offsetSDF3 struct {
	sdf    sdf.SDF3
	offset float64
}

func (o *offsetSDF3) Evaluate(p v3sdf.Vec) float64 {
	return o.sdf.Evaluate(p) + o.offset
}

func (o *offsetSDF3) BoundingBox() sdf.Box3 {
	bb := o.sdf.BoundingBox()
	d := v3sdf.Vec{X: o.offset, Y: o.offset, Z: o.offset}
	return sdf.Box3{Min: bb.Min.Add(d), Max: bb.Max.Sub(d)}
}

type correctedSDF3 struct {
	s      sdf.SDF3
	factor float64
}

func (c *correctedSDF3) Evaluate(p v3sdf.Vec) float64 {
	return c.s.Evaluate(p) * c.factor
}

func (c *correctedSDF3) BoundingBox() sdf.Box3 {
	return c.s.BoundingBox()
}
