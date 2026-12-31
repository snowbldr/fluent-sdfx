package feature

import (
	"fmt"
	"math"

	"github.com/snowbldr/fluent-sdfx/obj"
	"github.com/snowbldr/fluent-sdfx/shape"
	"github.com/snowbldr/fluent-sdfx/solid"
	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	"github.com/snowbldr/sdfx/sdf"
)

// Every constructor here takes what the constructor of the same name in
// solid, obj or shape takes, builds the same solid, and adds what that
// constructor knows. The names mean the same everywhere:
//
//   - Axis: the line the part is built round; Pos is the middle of it.
//   - CenterPoint: the middle of the part as constructed.
//   - TopFace, BottomFace, LeftFace, RightFace, FrontFace, BackFace: the
//     centre of the plane the part ends in on that side. A hole or an open
//     mouth may be there: the plane is still where the next part sits.
//
// An extruded or swept profile has no centre of its own, so there the
// profile's origin stands in for it.

func face(name string, pos, normal v3.Vec) named {
	return named{name: name, f: Feature{Kind: Face, Pos: pos, Dir: normal.Normalize()}}
}

func axis(name string, pos, dir v3.Vec) named {
	return named{name: name, f: Feature{Kind: Axis, Pos: pos, Dir: dir.Normalize()}}
}

func point(name string, pos v3.Vec) named {
	return named{name: name, f: Feature{Kind: Point, Pos: pos}}
}

func ring(name string, radius float64) named {
	return named{name: name, f: Feature{Kind: Ring, Dir: v3.Z(1), Radius: radius}}
}

func set(s *solid.Solid, feats ...named) *Set { return &Set{Solid: s, feats: feats} }

// alongZ is the axis from z0 to z1 and the faces at its ends.
func alongZ(z0, z1 float64) []named {
	mid := v3.Z((z0 + z1) / 2)
	return []named{
		axis("Axis", mid, v3.Z(1)), point("CenterPoint", mid),
		face("TopFace", v3.Z(z1), v3.Z(1)), face("BottomFace", v3.Z(z0), v3.Z(-1)),
	}
}

// upright is alongZ for a part of height h centred on the origin.
func upright(s *solid.Solid, h float64, more ...named) *Set {
	return set(s, append(alongZ(-h/2, h/2), more...)...)
}

// sides are the four faces round Z of a box centred on c, half wide.
func sides(c, half v3.Vec) []named {
	return []named{
		face("LeftFace", c.Sub(v3.X(half.X)), v3.X(-1)), face("RightFace", c.Add(v3.X(half.X)), v3.X(1)),
		face("FrontFace", c.Sub(v3.Y(half.Y)), v3.Y(-1)), face("BackFace", c.Add(v3.Y(half.Y)), v3.Y(1)),
	}
}

// boxed is the centre and the six faces of a box.
func boxed(s *solid.Solid, c, size v3.Vec) *Set {
	half := size.MulScalar(0.5)
	return set(s, append([]named{
		point("CenterPoint", c),
		face("TopFace", c.Add(v3.Z(half.Z)), v3.Z(1)), face("BottomFace", c.Sub(v3.Z(half.Z)), v3.Z(-1)),
	}, sides(c, half)...)...)
}

// slopes are the four sides of a pyramid at height z, where they are x and
// y from the axis and lean in by run for every rise.
func slopes(z, x, y, rise, run float64) []named {
	return []named{
		face("LeftFace", v3.XYZ(-x, 0, z), v3.XYZ(-rise, 0, run)), face("RightFace", v3.XYZ(x, 0, z), v3.XYZ(rise, 0, run)),
		face("FrontFace", v3.XYZ(0, -y, z), v3.XYZ(0, -rise, run)), face("BackFace", v3.XYZ(0, y, z), v3.XYZ(0, rise, run)),
	}
}

// hexFlats are the six flats of a hexagon with a corner on +X, counter
// clockwise from the one at 30 degrees.
func hexFlats(radius float64) []named {
	var out []named
	for i := 0; i < 6; i++ {
		sin, cos := math.Sincos(float64(30+60*i) * math.Pi / 180)
		n := v3.XY(cos, sin)
		out = append(out, face(fmt.Sprintf("Flat%d", i+1), n.MulScalar(radius*math.Cos(math.Pi/6)), n))
	}
	return out
}

// numbered are parallel upright axes, Hole1, Hole2 and so on.
func numbered(name string, at []v3.Vec) []named {
	var out []named
	for i, p := range at {
		out = append(out, axis(fmt.Sprintf("%s%d", name, i+1), p, v3.Z(1)))
	}
	return out
}

// --- solid ---

// Box is solid.Box: CenterPoint and the six faces.
func Box(size v3.Vec, round float64) *Set { return boxed(solid.Box(size, round), v3.Zero, size) }

// BoxOf is solid.Box3.Solid: CenterPoint and the six faces.
func BoxOf(b solid.Box3) *Set { return boxed(b.Solid(), b.Center(), b.Size()) }

// Capsule is solid.Capsule: Axis, CenterPoint, and TopEnd and BottomEnd,
// the poles of its round ends.
func Capsule(height, radius float64) *Set {
	return set(solid.Capsule(height, radius), axis("Axis", v3.Zero, v3.Z(1)), point("CenterPoint", v3.Zero),
		face("TopEnd", v3.Z(height/2), v3.Z(1)), face("BottomEnd", v3.Z(-height/2), v3.Z(-1)))
}

// Cone is solid.Cone: Axis, CenterPoint, and TopFace and BottomFace. An
// end of radius 0 is a Tip instead of a face; an end that round takes all
// of is neither.
func Cone(height, r0, r1, round float64) *Set {
	z := alongZ(-height/2, height/2)
	feats := z[:2]
	// What is left flat of each end after the fillet, as sdfx insets it.
	l := math.Hypot(r1-r0, height)
	flat := func(r, out float64) float64 { return r - (1+out*(r0-r1)/l)*round*l/height }
	end := func(r, out float64, f named) {
		switch {
		case r > 0 && flat(r, out) >= 0:
			feats = append(feats, f)
		case r == 0 && round == 0:
			feats = append(feats, axis("Tip", f.f.Pos, f.f.Dir))
		}
	}
	end(r1, -1, z[2])
	end(r0, 1, z[3])
	return set(solid.Cone(height, r0, r1, round), feats...)
}

// Cylinder is solid.Cylinder: Axis, CenterPoint, TopFace and BottomFace.
func Cylinder(height, radius, round float64) *Set {
	return upright(solid.Cylinder(height, radius, round), height)
}

// Sphere is solid.Sphere: CenterPoint.
func Sphere(radius float64) *Set {
	return set(solid.Sphere(radius), point("CenterPoint", v3.Zero))
}

// Torus is solid.Torus: Axis, CenterPoint, and Ring, the circle down the
// middle of the tube.
func Torus(majorR, minorR float64) *Set {
	return set(solid.Torus(majorR, minorR), axis("Axis", v3.Zero, v3.Z(1)), point("CenterPoint", v3.Zero), ring("Ring", majorR))
}

// PyramidFrustum is solid.PyramidFrustum: Axis, CenterPoint, TopFace,
// BottomFace and the four sloping sides, each at half height.
func PyramidFrustum(halfBase, halfTop, h float64) *Set {
	x := (halfBase + halfTop) / 2
	return set(solid.PyramidFrustum(halfBase, halfTop, h), append(alongZ(0, h), slopes(h/2, x, x, h, halfBase-halfTop)...)...)
}

// Extrude is solid.Extrude: Axis, CenterPoint, TopFace and BottomFace, all
// on the line of the profile's origin.
func Extrude(profile sdf.SDF2, height float64) *Set {
	return upright(solid.Extrude(profile, height), height)
}

// ExtrudeRounded is solid.ExtrudeRounded, with the features of Extrude.
func ExtrudeRounded(profile sdf.SDF2, height, round float64) *Set {
	return upright(solid.ExtrudeRounded(profile, height, round), height)
}

// TwistExtrude is solid.TwistExtrude, with the features of Extrude.
func TwistExtrude(profile sdf.SDF2, height, twistDeg float64) *Set {
	return upright(solid.TwistExtrude(profile, height, twistDeg), height)
}

// ScaleExtrude is solid.ScaleExtrude, with the features of Extrude.
func ScaleExtrude(profile sdf.SDF2, height float64, scale v2.Vec) *Set {
	return upright(solid.ScaleExtrude(profile, height, scale), height)
}

// ScaleTwistExtrude is solid.ScaleTwistExtrude, with the features of Extrude.
func ScaleTwistExtrude(profile sdf.SDF2, height, twistDeg float64, scale v2.Vec) *Set {
	return upright(solid.ScaleTwistExtrude(profile, height, twistDeg, scale), height)
}

// Loft is solid.Loft, with the features of Extrude.
func Loft(bottom, top sdf.SDF2, height, round float64) *Set {
	return upright(solid.Loft(bottom, top, height, round), height)
}

// Screw is solid.Screw, with the features of Extrude.
func Screw(profile sdf.SDF2, height, start, pitch float64, num int) *Set {
	return upright(solid.Screw(profile, height, start, pitch, num), height)
}

// Revolve is solid.Revolve: Axis, at the height of the profile's origin.
func Revolve(profile sdf.SDF2) *Set {
	return set(solid.Revolve(profile), axis("Axis", v3.Zero, v3.Z(1)))
}

// RevolveAngle is solid.RevolveAngle: Axis, at the height of the profile's origin.
func RevolveAngle(profile sdf.SDF2, angleDeg float64) *Set {
	return set(solid.RevolveAngle(profile, angleDeg), axis("Axis", v3.Zero, v3.Z(1)))
}

// SweepHelix is solid.SweepHelix: the helix's Axis and CenterPoint.
func SweepHelix(profile sdf.SDF2, radius, turns, height float64, flatEnds bool) *Set {
	return set(solid.SweepHelix(profile, radius, turns, height, flatEnds), axis("Axis", v3.Zero, v3.Z(1)), point("CenterPoint", v3.Zero))
}

// Through is shape.Shape.Through: Axis along dir on the line of the
// profile's origin, CenterPoint, and the tool's ends, TopFace the one dir
// points at.
func Through(profile *shape.Shape, target *solid.Solid, dir v3.Vec, pad float64) *Set {
	tool := profile.Through(target, dir, pad)
	d := dir.Normalize()
	box := target.Bounds().Box
	h := box.Size().MulScalar(0.5)
	half := math.Abs(d.X)*h.X + math.Abs(d.Y)*h.Y + math.Abs(d.Z)*h.Z + pad
	mid := d.MulScalar(box.Center().Dot(d))
	return set(tool, axis("Axis", mid, d), point("CenterPoint", mid),
		face("TopFace", mid.Add(d.MulScalar(half)), d), face("BottomFace", mid.Sub(d.MulScalar(half)), d.Neg()))
}

// --- obj ---

// Angle3D is obj.Angle3D: Axis, CenterPoint, TopFace and BottomFace on the
// outer corner of the L, and FrontFace and LeftFace, the outer sides of
// its X and Y legs.
func Angle3D(p obj.AngleParams) *Set {
	return upright(obj.Angle3D(p), p.Length,
		face("FrontFace", v3.X(p.X.Length/2), v3.Y(-1)), face("LeftFace", v3.Y(p.Y.Length/2), v3.X(-1)))
}

// arrow is the shaft of an arrow and its two ends, before any head on them.
func arrow(s *solid.Solid, head, tail v3.Vec) *Set {
	d, mid := head.Sub(tail), head.Add(tail).MulScalar(0.5)
	return set(s, axis("Axis", mid, d), point("CenterPoint", mid), axis("HeadEnd", head, d), axis("TailEnd", tail, d.Neg()))
}

// Arrow3D is obj.Arrow3D: Axis, CenterPoint, and HeadEnd and TailEnd, the
// ends of the shaft.
func Arrow3D(p obj.ArrowParms) *Set {
	return arrow(obj.Arrow3D(p), v3.Z(p.Axis[0]/2), v3.Z(-p.Axis[0]/2))
}

// DirectedArrow3D is obj.DirectedArrow3D: Axis, CenterPoint, HeadEnd and TailEnd.
func DirectedArrow3D(p obj.ArrowParms, head, tail v3.Vec) *Set {
	return arrow(obj.DirectedArrow3D(p, head, tail), head, tail)
}

// Axes3D is obj.Axes3D: CenterPoint, the origin, and XAxis, YAxis and
// ZAxis for the axes it draws.
func Axes3D(p0, p1 v3.Vec) *Set {
	feats := []named{point("CenterPoint", v3.Zero)}
	for i, name := range []string{"XAxis", "YAxis", "ZAxis"} {
		if p0.Get(i) != p1.Get(i) {
			var pos, dir v3.Vec
			pos.Set(i, (p0.Get(i)+p1.Get(i))/2)
			dir.Set(i, 1)
			feats = append(feats, axis(name, pos, dir))
		}
	}
	return set(obj.Axes3D(p0, p1), feats...)
}

func thread(name string) *sdf.ThreadParameters {
	t, err := sdf.ThreadLookup(name)
	if err != nil {
		panic(err)
	}
	return t
}

// Bolt is obj.Bolt: Axis, CenterPoint, TopFace the end of the thread,
// BottomFace the outside of the head, and Seat, the underside of the head
// that lands on the part.
func Bolt(p obj.BoltParms) *Set {
	s := obj.Bolt(p)
	head := thread(p.Thread).HexHeight() / 2
	return set(s, append(alongZ(-head, head+math.Max(p.TotalLength, p.ShankLength)), face("Seat", v3.Z(head), v3.Z(1)))...)
}

// Nut is obj.Nut: Axis, CenterPoint, TopFace, BottomFace, and for a hex nut
// its flats, Flat1 to Flat6.
func Nut(p obj.NutParms) *Set {
	s := obj.Nut(p)
	t := thread(p.Thread)
	var flats []named
	if p.Style == "hex" {
		flats = hexFlats(t.HexRadius())
	}
	return upright(s, t.HexHeight(), flats...)
}

// ThreadedCylinder is obj.ThreadedCylinder: Axis, CenterPoint, TopFace and BottomFace.
func ThreadedCylinder(p obj.ThreadedCylinderParms) *Set {
	return upright(obj.ThreadedCylinder(p), p.Height)
}

// BoltCircle3D is obj.BoltCircle3D: Axis, CenterPoint, Ring through the
// hole centres, and each hole's axis, Hole1 on +X and on counter clockwise.
func BoltCircle3D(holeDepth, holeRadius, circleRadius float64, numHoles int) *Set {
	var at []v3.Vec
	for i := 0; i < numHoles; i++ {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(numHoles))
		at = append(at, v3.XY(circleRadius*cos, circleRadius*sin))
	}
	return set(obj.BoltCircle3D(holeDepth, holeRadius, circleRadius, numHoles),
		append([]named{axis("Axis", v3.Zero, v3.Z(1)), point("CenterPoint", v3.Zero), ring("Ring", circleRadius)}, numbered("Hole", at)...)...)
}

// ChamferedHole3D is obj.ChamferedHole3D: Axis, CenterPoint, TopFace the
// chamfered mouth, and BottomFace.
func ChamferedHole3D(l, r, chRadius float64) *Set {
	return upright(obj.ChamferedHole3D(l, r, chRadius), l)
}

// CounterSunkHole3D is obj.CounterSunkHole3D: Axis, CenterPoint, TopFace
// the wide mouth, and BottomFace.
func CounterSunkHole3D(l, r float64) *Set { return upright(obj.CounterSunkHole3D(l, r), l) }

// CounterBoredHole3D is obj.CounterBoredHole3D: Axis, CenterPoint, TopFace
// the wide mouth, BottomFace, and Seat, the shoulder a screw head lands on.
func CounterBoredHole3D(l, r, cbRadius, cbDepth float64) *Set {
	return upright(obj.CounterBoredHole3D(l, r, cbRadius, cbDepth), l, face("Seat", v3.Z(l/2-cbDepth), v3.Z(-1)))
}

// KeyedHole3D is obj.KeyedHole3D: Axis, CenterPoint, TopFace and BottomFace.
func KeyedHole3D(p obj.KeyedHoleParms) *Set { return upright(obj.KeyedHole3D(p), p.Thickness) }

// PanelHole3D is obj.PanelHole3D: Axis, CenterPoint, TopFace and BottomFace.
func PanelHole3D(p obj.PanelHoleParms) *Set { return upright(obj.PanelHole3D(p), p.Thickness) }

// CircleGrille3D is obj.CircleGrille3D: Axis, CenterPoint, TopFace and BottomFace.
func CircleGrille3D(p obj.CircleGrilleParms) *Set { return upright(obj.CircleGrille3D(p), p.Thickness) }

// DrainCover is obj.DrainCover: Axis, CenterPoint, BottomFace the outside
// of the cover, and TopFace the rim of the wall.
func DrainCover(p obj.DrainCoverParms) *Set {
	return set(obj.DrainCover(p), alongZ(0, p.CoverThickness+p.WallHeight)...)
}

// Display is obj.Display. The supports have their axes, Post1 to Post4.
// The cutouts (negative) have the window's Axis and CenterPoint and the
// screw holes' axes, Hole1 to Hole4. Both number them from (+X, +Y), then
// (+X, -Y), (-X, +Y), (-X, -Y).
func Display(p obj.DisplayParms, negative bool) *Set {
	x, y := p.Supports.X/2, p.Supports.Y/2
	z := (p.SupportHeight + p.Thickness) / 2
	if negative {
		z = p.SupportHeight / 2
	}
	o := v3.XYZ(p.Offset.X, p.Offset.Y, z)
	at := []v3.Vec{o.Add(v3.XY(x, y)), o.Add(v3.XY(x, -y)), o.Add(v3.XY(-x, y)), o.Add(v3.XY(-x, -y))}
	s := obj.Display(p, negative)
	if !negative {
		return set(s, numbered("Post", at)...)
	}
	return set(s, append([]named{axis("Axis", v3.Zero, v3.Z(1)), point("CenterPoint", v3.Zero)}, numbered("Hole", at)...)...)
}

// DroneMotorArm is obj.DroneMotorArm: the motor's Axis, CenterPoint,
// TopFace, BottomFace, and ArmEnd, the open end of the arm.
func DroneMotorArm(p obj.DroneArmParms) *Set {
	h := p.MountHeight*p.MotorSize.Y + p.WallThickness
	return upright(obj.DroneMotorArm(p), h, face("ArmEnd", v3.XZ(-p.ArmLength, -(h-h*p.ArmHeight)/2), v3.X(-1)))
}

// DroneMotorArmSocket is obj.DroneMotorArmSocket: Axis, the line the arm
// slides along, CenterPoint and the six faces of the body.
func DroneMotorArmSocket(p obj.DroneArmSocketParms) *Set {
	s := boxed(obj.DroneMotorArmSocket(p), v3.Zero, p.Size)
	s.feats = append([]named{axis("Axis", v3.Zero, v3.X(1))}, s.feats...)
	return s
}

// Panel3D is obj.Panel3D: CenterPoint and the six faces of the plate.
func Panel3D(p obj.PanelParms) *Set {
	return boxed(obj.Panel3D(p), v3.Zero, v3.XYZ(p.Size.X, p.Size.Y, p.Thickness))
}

// EuroRackPanel3D is obj.EuroRackPanel3D: CenterPoint and the six faces of
// the plate.
func EuroRackPanel3D(p obj.EuroRackParms) *Set {
	s := obj.EuroRackPanel3D(p)
	size := s.Bounds().Size() // the plate is the widest thing in it, the ridges only stand up
	size.Z = p.Thickness
	return boxed(s, v3.Zero, size)
}

// GridfinityBase is obj.GridfinityBase: CenterPoint and the six faces it
// ends in.
func GridfinityBase(p obj.GridfinityBaseParms) *Set {
	s := obj.GridfinityBase(p)
	return boxed(s, s.Bounds().Center(), s.Bounds().Size()) // square to the axes all round
}

// GridfinityBody is obj.GridfinityBody: CenterPoint and the six faces it
// ends in, TopFace the rim of the lip and BottomFace the underside of the
// plugs.
func GridfinityBody(p obj.GridfinityBodyParms) *Set {
	s := obj.GridfinityBody(p)
	// The plugs reach past the sides in the bounds, not in the material, so
	// the sides come from the standard: 42 mm a unit, less 0.5 of play.
	b := s.Bounds()
	size := v3.XYZ(42*float64(max(p.Size.X, 1))-0.5, 42*float64(max(p.Size.Y, 1))-0.5, b.Size().Z)
	return boxed(s, b.Center(), size)
}

// Hex3D is obj.Hex3D: Axis, CenterPoint, TopFace, BottomFace, and its
// flats, Flat1 to Flat6.
func Hex3D(radius, height, round float64) *Set {
	return upright(obj.Hex3D(radius, height, round), height, hexFlats(radius)...)
}

// HexHead3D is obj.HexHead3D, with the features of Hex3D.
func HexHead3D(radius, height float64, round string) *Set {
	return upright(obj.HexHead3D(radius, height, round), height, hexFlats(radius)...)
}

// Keyway3D is obj.Keyway3D: Axis, CenterPoint, TopFace and BottomFace.
func Keyway3D(p obj.KeywayParameters) *Set { return upright(obj.Keyway3D(p), p.ShaftLength) }

// Knurl3D is obj.Knurl3D: Axis, CenterPoint, TopFace and BottomFace.
func Knurl3D(p obj.KnurlParms) *Set { return upright(obj.Knurl3D(p), p.Length) }

// KnurledHead3D is obj.KnurledHead3D: Axis, CenterPoint, TopFace and BottomFace.
func KnurledHead3D(r, h, pitch float64) *Set { return upright(obj.KnurledHead3D(r, h, pitch), h) }

// Pipe3D is obj.Pipe3D: Axis, CenterPoint, TopFace and BottomFace.
func Pipe3D(oRadius, iRadius, length float64) *Set {
	return upright(obj.Pipe3D(oRadius, iRadius, length), length)
}

// StdPipe3D is obj.StdPipe3D: Axis, CenterPoint, TopFace and BottomFace.
func StdPipe3D(name, units string, length float64) *Set {
	return upright(obj.StdPipe3D(name, units, length), length)
}

// connector is the middle of a pipe connector and the mouth of each arm.
func connector(s *solid.Solid, length float64, cfg [6]bool) *Set {
	feats := []named{point("CenterPoint", v3.Zero)}
	for i, arm := range []struct {
		name string
		dir  v3.Vec
	}{{"RightFace", v3.X(1)}, {"LeftFace", v3.X(-1)}, {"BackFace", v3.Y(1)}, {"FrontFace", v3.Y(-1)}, {"TopFace", v3.Z(1)}, {"BottomFace", v3.Z(-1)}} {
		if cfg[i] {
			feats = append(feats, face(arm.name, arm.dir.MulScalar(length), arm.dir))
		}
	}
	return set(s, feats...)
}

// PipeConnector3D is obj.PipeConnector3D: CenterPoint, where the arms
// meet, and the mouth of each arm it has, named by the side it faces.
func PipeConnector3D(p obj.PipeConnectorParms) *Set {
	return connector(obj.PipeConnector3D(p), p.Length, p.Configuration)
}

// StdPipeConnector3D is obj.StdPipeConnector3D, with the features of PipeConnector3D.
func StdPipeConnector3D(name, units string, length float64, cfg [6]bool) *Set {
	return connector(obj.StdPipeConnector3D(name, units, length, cfg), length, cfg)
}

// Servo3D is obj.Servo3D: the shaft's Axis and ShaftEnd, TopFace and
// BottomFace of the body, and the mounting holes' axes at the lugs, Hole1
// and on: far side first (+X), +Y before -Y.
func Servo3D(p obj.ServoParms) *Set {
	x := p.Hole.X/2 - p.ShaftOffset // the shaft is on the Z axis, so the body is off it
	z := p.MountOffset + p.Mount.Z/2
	at := []v3.Vec{v3.XYZ(x+p.Hole.X/2, p.Hole.Y/2, z), v3.XYZ(x-p.Hole.X/2, p.Hole.Y/2, z)}
	if p.Hole.Y != 0 {
		at = append(at, v3.XYZ(x+p.Hole.X/2, -p.Hole.Y/2, z), v3.XYZ(x-p.Hole.X/2, -p.Hole.Y/2, z))
	}
	return set(obj.Servo3D(p), append([]named{
		axis("Axis", v3.Z(p.Body.Z+p.ShaftLength/2), v3.Z(1)), face("ShaftEnd", v3.Z(p.Body.Z+p.ShaftLength), v3.Z(1)),
		face("TopFace", v3.XZ(x, p.Body.Z), v3.Z(1)), face("BottomFace", v3.X(x), v3.Z(-1)),
	}, numbered("Hole", at)...)...)
}

// Spring3D is obj.Spring3D: Axis, the line it works along, CenterPoint,
// TopFace, BottomFace, and LeftFace and RightFace, the outsides of its bosses.
func Spring3D(p obj.SpringParms) *Set {
	s := obj.Spring3D(p)
	for i := range p.Boss {
		p.Boss[i] = math.Max(p.Boss[i], p.WallThickness) // as the constructor does
	}
	l := obj.SpringLength(p) / 2
	return set(s, axis("Axis", v3.Zero, v3.X(1)), point("CenterPoint", v3.Zero),
		face("TopFace", v3.Z(p.Height/2), v3.Z(1)), face("BottomFace", v3.Z(-p.Height/2), v3.Z(-1)),
		face("LeftFace", v3.X(-l), v3.X(-1)), face("RightFace", v3.X(l), v3.X(1)))
}

// Standoff3D is obj.Standoff3D: Axis, CenterPoint, TopFace, where the
// board sits (a support stub stands above it), and BottomFace.
func Standoff3D(p obj.StandoffParms) *Set { return upright(obj.Standoff3D(p), p.PillarHeight) }

// TruncRectPyramid3D is obj.TruncRectPyramid3D: Axis, CenterPoint,
// BottomFace, TopFace when the top is flat, and the four sloping sides,
// each at half height.
func TruncRectPyramid3D(p obj.TruncRectPyramidParms) *Set {
	h := p.Size.Z
	in := h / math.Tan(p.BaseAngleDeg*math.Pi/180)
	// The constructor's corner cone, base radius below z 0 to top radius at h.
	below, top := p.BaseRadius+in, math.Max(p.BaseRadius-in, 0)
	wx, wy := math.Max(p.Size.X-2*p.BaseRadius, 0), math.Max(p.Size.Y-2*p.BaseRadius, 0)
	r := below - 0.75*(below-top)
	feats := alongZ(0, h)
	if !(top > 0 || (wx > 0 && wy > 0)) {
		feats = append(feats[:2:2], feats[3])
	}
	return set(obj.TruncRectPyramid3D(p), append(feats, slopes(h/2, wx/2+r, wy/2+r, 2*h, below-top)...)...)
}

// Washer3D is obj.Washer3D: Axis, CenterPoint, TopFace and BottomFace.
func Washer3D(p obj.WasherParms) *Set { return upright(obj.Washer3D(p), p.Thickness) }
