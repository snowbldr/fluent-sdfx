package feature

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/snowbldr/fluent-sdfx/obj"
	"github.com/snowbldr/fluent-sdfx/shape"
	"github.com/snowbldr/fluent-sdfx/solid"
	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
	v2i "github.com/snowbldr/fluent-sdfx/vec/v2i"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	v3i "github.com/snowbldr/fluent-sdfx/vec/v3i"
	sdfv3 "github.com/snowbldr/sdfx/vec/v3"
)

func at(s *solid.Solid, p v3.Vec) float64 { return s.Evaluate(sdfv3.Vec(p)) }

func near(t *testing.T, what string, got, want v3.Vec) {
	t.Helper()
	if !got.Equals(want, 1e-9) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

// samples has every constructor at least once, on sizes with no two alike
// so a swapped axis or a halved length shows.
func samples() map[string]*Set {
	sq := shape.Rect(v2.XY(8, 6), 0).Translate(v2.XY(1, 0.5))
	arm := obj.DroneArmParms{
		MotorSize: v2.XY(28, 18), MotorMount: v3.XYZ(20, 20, 3), RotorCavity: v2.XY(24, 2), WallThickness: 2,
		SideClearance: 1, MountHeight: 1.4, ArmHeight: 0.9, ArmLength: 30,
	}
	display := obj.DisplayParms{
		Window: v2.XY(40, 30), Rounding: 2, Supports: v2.XY(50, 40), SupportHeight: 4, SupportDiameter: 5,
		HoleDiameter: 2, Offset: v2.XY(1, 2), Thickness: 2,
	}
	arrow := obj.ArrowParms{Axis: [2]float64{30, 1}, Head: [2]float64{5, 2}, Tail: [2]float64{5, 2}, Style: ".."}
	return map[string]*Set{
		"Box": Box(v3.XYZ(10, 20, 30), 1), "BoxOf": BoxOf(solid.NewBox3(v3.XYZ(1, 2, 3), v3.XYZ(10, 20, 30))),
		"Capsule": Capsule(20, 4), "Cone": Cone(10, 6, 3, 0.5), "ConeTip": Cone(10, 6, 0, 0), "ConeDown": Cone(10, 0, 6, 0),
		"Cylinder": Cylinder(20, 4, 1), "Sphere": Sphere(5), "Torus": Torus(17, 2), "PyramidFrustum": PyramidFrustum(10, 4, 8),
		"Extrude": Extrude(sq, 12), "ExtrudeRounded": ExtrudeRounded(sq, 12, 1), "TwistExtrude": TwistExtrude(sq, 12, 40),
		"ScaleExtrude": ScaleExtrude(sq, 12, v2.XY(0.5, 0.7)), "ScaleTwistExtrude": ScaleTwistExtrude(sq, 12, 30, v2.XY(0.5, 0.7)),
		"Loft": Loft(sq, shape.Circle(3), 12, 0.5), "Screw": Screw(shape.ISOThread(5, 1, true), 12, 0, 1, 1),
		"Revolve": Revolve(shape.Circle(2).Translate(v2.X(6))), "RevolveAngle": RevolveAngle(shape.Circle(2).Translate(v2.X(6)), 200),
		"SweepHelix": SweepHelix(shape.Circle(1), 8, 3, 15, true),
		"Through":    Through(shape.Circle(2), solid.Box(v3.XYZ(10, 20, 30), 0).TranslateZ(40), v3.XYZ(1, 0, 1), 1.5),
		"Angle3D":    Angle3D(obj.AngleParams{X: obj.AngleLeg{Length: 20, Thickness: 2}, Y: obj.AngleLeg{Length: 14, Thickness: 3}, RootRadius: 1, Length: 10}),
		"Arrow3D":    Arrow3D(arrow), "DirectedArrow3D": DirectedArrow3D(arrow, v3.XYZ(10, 20, 30), v3.XYZ(1, 2, 3)),
		"Axes3D": Axes3D(v3.XYZ(-10, -20, 0), v3.XYZ(30, 40, 50)),
		"Bolt":   Bolt(obj.BoltParms{Thread: "M8x1.25", Style: "hex", TotalLength: 30, ShankLength: 5}),
		"Nut":    Nut(obj.NutParms{Thread: "M5x0.8", Style: "hex"}), "NutKnurl": Nut(obj.NutParms{Thread: "M4x0.7", Style: "knurl"}),
		"ThreadedCylinder": ThreadedCylinder(obj.ThreadedCylinderParms{Height: 12, Diameter: 10, Thread: "M5x0.8"}),
		"BoltCircle3D":     BoltCircle3D(10, 2, 15, 5),
		"ChamferedHole3D":  ChamferedHole3D(20, 2, 1), "CounterSunkHole3D": CounterSunkHole3D(20, 2), "CounterBoredHole3D": CounterBoredHole3D(20, 2, 4, 5),
		"KeyedHole3D":    KeyedHole3D(obj.KeyedHoleParms{Diameter: 10, KeySize: 0.7, NumKeys: 1, Thickness: 3}),
		"PanelHole3D":    PanelHole3D(obj.PanelHoleParms{Diameter: 6, Thickness: 3, Indent: v3.XYZ(2, 1, 1), Offset: 5}),
		"CircleGrille3D": CircleGrille3D(obj.CircleGrilleParms{HoleDiameter: 2, GrilleDiameter: 30, RadialSpacing: 0.4, TangentialSpacing: 0.4, Thickness: 2}),
		"DrainCover": DrainCover(obj.DrainCoverParms{
			WallDiameter: 60, WallHeight: 10, WallThickness: 2, WallDraft: 0.05, OuterWidth: 5, InnerWidth: 2, CoverThickness: 3,
			GrateNumber: 6, GrateWidth: 2, GrateDraft: 0.05, CrossBarWidth: 1, CrossBarWeb: true,
		}),
		"Display": Display(display, false), "DisplayCut": Display(display, true),
		"DroneMotorArm":       DroneMotorArm(arm),
		"DroneMotorArmSocket": DroneMotorArmSocket(obj.DroneArmSocketParms{Arm: &arm, Size: v3.XYZ(40, 34, 30), Clearance: 0.3, Stop: 4}),
		"Panel3D": Panel3D(obj.PanelParms{
			Size: v2.XY(70, 90), CornerRadius: 5, HoleDiameter: 3.5, HoleMargin: [4]float64{5, 5, 5, 5}, HolePattern: [4]string{"x", "x", "x", "x"},
			Thickness: 3, Ridge: v2.XY(2, 2),
		}),
		"EuroRackPanel3D": EuroRackPanel3D(obj.EuroRackParms{U: 3, HP: 10, CornerRadius: 1.5, Thickness: 2, Ridge: true}),
		"GridfinityBase":  GridfinityBase(obj.GridfinityBaseParms{Size: v2i.XY(2, 1), Magnet: true, Hole: true}),
		"GridfinityBody":  GridfinityBody(obj.GridfinityBodyParms{Size: v3i.XYZ(2, 1, 3)}), "GridfinityBodyEmpty": GridfinityBody(obj.GridfinityBodyParms{Size: v3i.XYZ(1, 2, 3), Empty: true}),
		"Hex3D": Hex3D(5, 4, 0.3), "HexHead3D": HexHead3D(5, 4, "tb"),
		"Keyway3D": Keyway3D(obj.KeywayParameters{ShaftRadius: 5, KeyRadius: 4, KeyWidth: 1.5, ShaftLength: 10}),
		"Knurl3D":  Knurl3D(obj.KnurlParms{Length: 10, Radius: 6, Pitch: 1.5, Height: 0.3, ThetaDeg: 45}), "KnurledHead3D": KnurledHead3D(6, 4, 1.2),
		"Pipe3D": Pipe3D(8, 6, 25), "StdPipe3D": StdPipe3D("sch40:1", "mm", 40),
		"PipeConnector3D":    PipeConnector3D(obj.PipeConnectorParms{Length: 25, OuterRadius: 8, InnerRadius: 6, RecessDepth: 10, RecessWidth: 1, Configuration: [6]bool{true, false, true, true, false, true}}),
		"StdPipeConnector3D": StdPipeConnector3D("sch40:1", "mm", 60, [6]bool{true, true, false, false, true, false}),
		"Servo3D":            Servo3D(*obj.ServoLookup("standard")),
		"Spring3D":           Spring3D(obj.SpringParms{Width: 20, Height: 6, WallThickness: 1, Diameter: 5, NumSections: 4, Boss: [2]float64{5, 0.2}}),
		"Standoff3D":         Standoff3D(obj.StandoffParms{PillarHeight: 10, PillarDiameter: 6, HoleDepth: 8, HoleDiameter: 3, NumberWebs: 4, WebHeight: 4, WebDiameter: 8, WebWidth: 1}),
		"StandoffStub":       Standoff3D(obj.StandoffParms{PillarHeight: 10, PillarDiameter: 6, HoleDepth: -2, HoleDiameter: 3}),
		"TruncRectPyramid3D": TruncRectPyramid3D(obj.TruncRectPyramidParms{Size: v3.XYZ(40, 30, 10), BaseAngleDeg: 70, BaseRadius: 6, RoundRadius: 1}),
		"Washer3D":           Washer3D(obj.WasherParms{Thickness: 2, InnerRadius: 4, OuterRadius: 8}),
	}
}

// Every exported constructor has a sample, so none escapes the checks.
func TestSamplesCoverEveryConstructor(t *testing.T) {
	have := samples()
	for _, name := range constructorNames(t) {
		if have[name] == nil {
			t.Errorf("no sample for feature.%s", name)
		}
	}
}

// ends finds how the field crosses a face's plane near its centre: whether
// somewhere there material just inside the plane has air just outside it.
func ends(s *solid.Solid, f Feature) bool {
	u := f.Dir.Cross(v3.XYZ(0.31, 0.52, 0.79)).Normalize()
	w := f.Dir.Cross(u)
	reach := s.Bounds().Size().Length() / 2
	const eps = 0.02
	for i := 0; i <= 60; i++ {
		r := reach * float64(i) / 60
		for a := 0.0; a < 360; a += 10 {
			sin, cos := math.Sincos(a * math.Pi / 180)
			p := f.Pos.Add(u.MulScalar(r * cos)).Add(w.MulScalar(r * sin))
			if at(s, p.Sub(f.Dir.MulScalar(eps))) < 0 && at(s, p.Add(f.Dir.MulScalar(eps))) > 0 &&
				math.Abs(at(s, p)) < eps/2 {
				return true
			}
		}
	}
	return false
}

// A face is where the constructor says it is: the material ends in that
// plane, facing along its normal, on the solid the plain constructor makes.
func TestFacesAreOnTheSolid(t *testing.T) {
	for name, s := range samples() {
		for _, n := range s.Names() {
			f := s.At(n)
			if f.Kind != Point && math.Abs(f.Dir.Length()-1) > 1e-12 {
				t.Errorf("%s.%s: the direction %v is not a unit vector", name, n, f.Dir)
			}
			if f.Kind == Face && !ends(s.Solid, f) {
				t.Errorf("%s.%s: no surface facing %v in the plane through %v", name, n, f.Dir, f.Pos)
			}
		}
	}
}

// The end faces are the ends: nothing of the solid lies past them. A
// panel's ridges and a standoff's stub stand above the face a part sits on,
// and a servo's shaft above its body.
func TestEndFacesAreTheEnds(t *testing.T) {
	above := map[string]bool{"Panel3D.TopFace": true, "EuroRackPanel3D.TopFace": true, "StandoffStub.TopFace": true, "Servo3D.TopFace": true, "DroneMotorArm.ArmEnd": true}
	for name, s := range samples() {
		bb := s.Solid.Bounds()
		for _, n := range s.Names() {
			f := s.At(n)
			if f.Kind != Face || !strings.HasSuffix(n, "Face") || above[name+"."+n] || name == "Through" || strings.Contains(name, "Pyramid") && n != "TopFace" && n != "BottomFace" {
				continue
			}
			far := f.Pos.X*f.Dir.X + f.Pos.Y*f.Dir.Y + f.Pos.Z*f.Dir.Z
			for i := 0; i < 4000; i++ {
				q := bb.Min.Add(v3.XYZ(halton(i, 2)*bb.Size().X, halton(i, 3)*bb.Size().Y, halton(i, 5)*bb.Size().Z))
				if q.Dot(f.Dir) > far+0.01 && at(s.Solid, q) < 0 {
					t.Errorf("%s.%s is at %v, and there is material past it at %v", name, n, f.Pos, q)
					break
				}
			}
		}
	}
}

func halton(i, b int) float64 {
	f, r := 1.0, 0.0
	for i++; i > 0; i /= b {
		f /= float64(b)
		r += f * float64(i%b)
	}
	return r
}

// The set's solid is the plain constructor's, value for value.
func TestSetHoldsTheConstructorsSolid(t *testing.T) {
	want := solid.Cylinder(20, 4, 1).RotateY(35).TranslateX(3)
	got := Cylinder(20, 4, 1).RotateY(35).TranslateX(3).Solid
	for i := 0; i < 200; i++ {
		p := v3.XYZ(halton(i, 2)*40-20, halton(i, 3)*40-20, halton(i, 5)*40-20)
		if at(got, p) != at(want, p) {
			t.Fatalf("at %v the set's solid is %v, the constructor's %v", p, at(got, p), at(want, p))
		}
	}
}

// Positions worked out from the dimensions by hand.
func TestKnownPositions(t *testing.T) {
	s := samples()
	for _, c := range []struct {
		set, name string
		pos, dir  v3.Vec
	}{
		{"Box", "TopFace", v3.Z(15), v3.Z(1)},
		{"Box", "LeftFace", v3.X(-5), v3.X(-1)},
		{"Box", "BackFace", v3.Y(10), v3.Y(1)},
		{"BoxOf", "RightFace", v3.XYZ(6, 2, 3), v3.X(1)},
		{"Capsule", "TopEnd", v3.Z(10), v3.Z(1)},
		{"ConeTip", "Tip", v3.Z(5), v3.Z(1)},
		{"ConeDown", "Tip", v3.Z(-5), v3.Z(-1)},
		{"Cylinder", "BottomFace", v3.Z(-10), v3.Z(-1)},
		{"PyramidFrustum", "RightFace", v3.XZ(7, 4), v3.XZ(0.8, 0.6)}, // 6 in over 8 up: a 3-4-5 slope
		{"DirectedArrow3D", "HeadEnd", v3.XYZ(10, 20, 30), v3.XYZ(9, 18, 27).Normalize()},
		{"Axes3D", "XAxis", v3.X(10), v3.X(1)},
		{"BoltCircle3D", "Hole1", v3.X(15), v3.Z(1)},
		{"BoltCircle3D", "Hole2", v3.XY(15*math.Cos(2*math.Pi/5), 15*math.Sin(2*math.Pi/5)), v3.Z(1)},
		{"CounterBoredHole3D", "Seat", v3.Z(5), v3.Z(-1)}, // 20 long, bored 5 deep from the top at 10
		{"Hex3D", "Flat2", v3.Y(5 * math.Sqrt(3) / 2), v3.Y(1)},
		{"DrainCover", "TopFace", v3.Z(13), v3.Z(1)},
		{"Display", "Post1", v3.XYZ(26, 22, 3), v3.Z(1)},
		{"PipeConnector3D", "FrontFace", v3.Y(-25), v3.Y(-1)},
		{"Standoff3D", "TopFace", v3.Z(5), v3.Z(1)},
		// The box 10x20x30 at z 40 spans 10+30 over sqrt 2 along (1,0,1), and 1.5 past each end.
		{"Through", "TopFace", v3.XZ(1, 1).MulScalar(20 + (20/math.Sqrt2+1.5)/math.Sqrt2), v3.XZ(1, 1).Normalize()},
	} {
		f := s[c.set].At(c.name)
		near(t, c.set+"."+c.name, f.Pos, c.pos)
		near(t, c.set+"."+c.name+" direction", f.Dir, c.dir)
	}
	if r := s["Torus"].At("Ring").Radius; r != 17 {
		t.Errorf("the torus's ring has radius %v, want 17", r)
	}
	for _, c := range []struct{ set, name string }{{"ConeTip", "TopFace"}, {"ConeDown", "BottomFace"}, {"Cone", "Tip"}, {"NutKnurl", "Flat1"}, {"PipeConnector3D", "LeftFace"}} {
		if _, err := s[c.set].Lookup(c.name); err == nil {
			t.Errorf("%s has a %s, which it does not", c.set, c.name)
		}
	}
}

// A hole's axis runs down the middle of the hole, and a post's down the
// post: as far from the wall on every side, by the radius.
func TestHoleAxesAreCentred(t *testing.T) {
	servo := obj.ServoLookup("standard")
	s := samples()
	for _, c := range []struct {
		set, prefix string
		n           int
		r           float64
		cut         bool // the solid is the round thing itself, not the wall round it
	}{
		{"BoltCircle3D", "Hole", 5, 2, true}, {"DisplayCut", "Hole", 4, 1, true},
		{"Display", "Post", 4, 2.5, true}, {"Servo3D", "Hole", 4, servo.HoleRadius, false},
	} {
		for i := 1; i <= c.n; i++ {
			f := s[c.set].At(c.prefix + string(rune('0'+i)))
			for a := 0.0; a < 360; a += 30 {
				dir := v3.XY(math.Cos(a*math.Pi/180), math.Sin(a*math.Pi/180))
				in, out := at(s[c.set].Solid, f.Pos.Add(dir.MulScalar(c.r-0.05))), at(s[c.set].Solid, f.Pos.Add(dir.MulScalar(c.r+0.05)))
				if c.cut {
					in, out = -in, -out
				}
				if in < 0 || out > 0 {
					t.Errorf("%s.%s%d at %v is not the middle of something of radius %v", c.set, c.prefix, i, f.Pos, c.r)
					break
				}
			}
		}
	}
}

func TestTransforms(t *testing.T) {
	cyl := Cylinder(20, 4, 0)
	r := cyl.RotateY(90).TranslateZ(12)
	near(t, "turned top", r.At("TopFace").Pos, v3.XZ(10, 12))
	near(t, "turned axis", r.At("Axis").Dir, v3.X(1))
	near(t, "mirrored top", cyl.TranslateZ(3).MirrorXY().At("TopFace").Pos, v3.Z(-13))
	near(t, "mirrored top's normal", cyl.MirrorXY().At("TopFace").Dir, v3.Z(-1))
	near(t, "bottom at 5, top", cyl.BottomAt(5).At("TopFace").Pos, v3.Z(25))
	near(t, "on a point", cyl.RotateToVector(v3.Z(1), v3.Y(1)).At("TopFace").Pos, v3.Y(10))
	near(t, "about an axis", cyl.RotateAxis(v3.X(2), 90).At("TopFace").Pos, v3.Y(-10))
	near(t, "scaled top", cyl.ScaleUniform(1.5).At("TopFace").Pos, v3.Z(15))
	near(t, "moved by a placement", cyl.Moved(cyl.Solid.TranslateXYZ(1, 2, 3)).At("Axis").Pos, v3.XYZ(1, 2, 3))

	// A slope of 45 degrees scaled 2 in Z stands steeper; its normal leans
	// back to (2, 0, 1), and does not stretch to (1, 0, 2).
	slope := PyramidFrustum(10, 5, 5).Scale(v3.XYZ(1, 1, 2))
	near(t, "scaled slope's normal", slope.At("RightFace").Dir, v3.XZ(2, 1).Normalize())
	if !ends(slope.Solid, slope.At("RightFace")) {
		t.Error("the scaled slope's face is not on the scaled solid")
	}

	ringed := Torus(17, 2)
	if got := ringed.Scale(v3.XYZ(2, 2, 5)).At("Ring").Radius; math.Abs(got-34) > 1e-9 {
		t.Errorf("ring scaled 2 in its plane has radius %v, want 34", got)
	}
	oval := ringed.Scale(v3.XYZ(2, 1, 1)).TranslateX(1)
	if _, err := oval.Lookup("Ring"); err == nil || !strings.Contains(err.Error(), "ellipse") {
		t.Errorf("a ring scaled to an ellipse gives %v", err)
	}
	near(t, "the oval's centre", oval.At("CenterPoint").Pos, v3.X(1))
	near(t, "the original is unchanged", cyl.At("TopFace").Pos, v3.Z(10))
}

func TestMovedRefusesWhatIsNoTranslation(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Moved took a solid of another size")
		}
	}()
	Cylinder(20, 4, 0).Moved(solid.Cylinder(21, 4, 0))
}

// Set's transforms have the names and parameters Solid's have, so a chain
// reads the same on either.
func TestMethodsMatchSolid(t *testing.T) {
	st, so := reflect.TypeOf(&Set{}), reflect.TypeOf(&solid.Solid{})
	own := map[string]bool{"At": true, "Lookup": true, "Names": true, "Moved": true}
	for i := 0; i < st.NumMethod(); i++ {
		m := st.Method(i)
		if own[m.Name] {
			continue
		}
		w, ok := so.MethodByName(m.Name)
		if !ok {
			t.Errorf("Solid has no %s", m.Name)
			continue
		}
		for k := 1; k < m.Type.NumIn() || k < w.Type.NumIn(); k++ {
			if m.Type.NumIn() != w.Type.NumIn() || m.Type.In(k) != w.Type.In(k) {
				t.Errorf("%s is %v on Set and %v on Solid", m.Name, m.Type, w.Type)
				break
			}
		}
	}
}

// A cone's end is a face just as long as the rounding leaves some of it
// flat, and a tip only when it is sharp.
func TestConeEnds(t *testing.T) {
	for _, r1 := range []float64{0, 0.2, 0.5, 1, 3} {
		for _, round := range []float64{0, 0.1, 0.4, 0.8} {
			s := Cone(10, 6, r1, round)
			top := face("TopFace", v3.Z(5), v3.Z(1)).f
			flat := at(s.Solid, v3.Z(5-0.001)) < 0 && at(s.Solid, v3.XZ(0.02, 5-0.001)) < 0 && math.Abs(at(s.Solid, v3.XZ(0.02, 5))) < 1e-9
			_, err := s.Lookup("TopFace")
			if (err == nil) != flat {
				t.Errorf("cone to radius %v, round %v: has a top face %v, the field says %v (%v)", r1, round, err == nil, flat, at(s.Solid, top.Pos))
			}
			_, err = s.Lookup("Tip")
			if (err == nil) != (r1 == 0 && round == 0) {
				t.Errorf("cone to radius %v, round %v: Tip %v", r1, round, err)
			}
		}
	}
}
