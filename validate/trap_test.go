package validate

import (
	"math"
	"testing"

	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

// trapMug is a 30 mm cylinder with a bore of 20 mm, 25 mm deep, open at the
// top: it holds pi*10^2*25 = 7854 mm³.
func trapMug() *solid.Solid {
	return solid.Cylinder(30, 15, 0).Cut(solid.Cylinder(30, 10, 0).TranslateZ(5))
}

func trapNear(t *testing.T, name string, got, want, rel float64) {
	t.Helper()
	if math.Abs(got-want) > rel*want {
		t.Errorf("%s = %.1f, want %.1f within %.0f%%", name, got, want, rel*100)
	}
}

func TestTrapsSolidHasNone(t *testing.T) {
	// A ball on a post has an overhang but nowhere for anything to stay.
	r := Traps(solid.Cylinder(20, 4, 0).Union(solid.Sphere(9).TranslateZ(14)), 4, TrapOptions{})
	if len(r.Sealed)+len(r.Liquid)+len(r.Air) != 0 {
		t.Errorf("a solid part traps something: %s", r)
	}
}

func TestTrapsMug(t *testing.T) {
	r := Traps(trapMug(), 4, TrapOptions{})
	if len(r.Sealed) != 0 || len(r.Air) != 0 || len(r.Liquid) != 1 {
		t.Fatalf("a standing mug: %s", r)
	}
	trapNear(t, "mug volume", r.Liquid[0].Volume, 7854, 0.05)
	trapNear(t, "mug depth", r.Liquid[0].Depth, 25, 0.03)
	if at := r.Liquid[0].At; math.Hypot(at.X, at.Y) > 0.5 || at.Z < -10 || at.Z > -8 {
		t.Errorf("deepest point %v, want the middle of the floor", at)
	}

	// Turned over, the same volume is air.
	r = Traps(trapMug().RotateX(180), 4, TrapOptions{})
	if len(r.Liquid) != 0 || len(r.Air) != 1 {
		t.Fatalf("a mug upside down: %s", r)
	}
	trapNear(t, "air under the mug", r.Air[0].Volume, 7854, 0.05)

	// On its side it fills to the lowest point of the lip, which is nothing.
	if r = Traps(trapMug().RotateX(90), 4, TrapOptions{}); len(r.Liquid)+len(r.Air) != 0 {
		t.Errorf("a mug on its side: %s", r)
	}
}

// Liquid stands as high as the lowest way out, not as high as the walls.
func TestTrapsSpillLevel(t *testing.T) {
	// A 6 mm hole through the wall, its lowest point 10 mm above the floor.
	s := trapMug().Cut(solid.Cylinder(20, 3, 0).RotateY(90).TranslateXYZ(12, 0, 3))
	r := Traps(s, 4, TrapOptions{})
	if len(r.Liquid) != 1 {
		t.Fatalf("a mug with a hole: %s", r)
	}
	trapNear(t, "depth below the hole", r.Liquid[0].Depth, 10, 0.07)
}

func TestTrapsPassage(t *testing.T) {
	drain := func(d float64) *solid.Solid {
		return trapMug().Cut(solid.Cylinder(20, d/2, 0).TranslateZ(-12))
	}
	if r := Traps(drain(3), 8, TrapOptions{}); len(r.Liquid) != 0 {
		t.Errorf("a 3 mm drain leaves liquid: %s", r)
	}
	if r := Traps(drain(0.5), 8, TrapOptions{}); len(r.Liquid) != 1 {
		t.Errorf("a pinhole drains the mug: %s", r)
	}
	// The same 3 mm drain is no use to something thicker.
	if r := Traps(drain(3), 8, TrapOptions{Passage: 4}); len(r.Liquid) != 1 {
		t.Errorf("a 3 mm drain passes a 4 mm requirement: %s", r)
	}
}

func TestTrapsSealed(t *testing.T) {
	r := Traps(solid.Box(v3.XYZ(30, 30, 30), 0).Cut(solid.Sphere(8).TranslateX(3)), 4, TrapOptions{})
	if len(r.Sealed) != 1 || len(r.Liquid) != 0 || len(r.Air) != 0 {
		t.Fatalf("a hidden hollow: %s", r)
	}
	trapNear(t, "hollow volume", r.Sealed[0].Volume, 4.0/3*math.Pi*512, 0.02)
}

// The gap in a print-in-place joint is not a sealed hollow, however coarse the
// grid that looked at it: a ball in a socket with a 0.4 mm way out all round.
func TestTrapsJointIsNotSealed(t *testing.T) {
	socket := solid.Box(v3.XYZ(30, 30, 30), 0).
		Cut(solid.Sphere(9)).
		Cut(solid.Cylinder(30, 4.4, 0).TranslateZ(15))
	joint := socket.Union(solid.Sphere(6)).Union(solid.Cylinder(20, 4, 0).TranslateZ(12))
	r := Traps(joint, 6, TrapOptions{Passage: 2, Cell: 1})
	if len(r.Sealed) != 0 {
		t.Errorf("a joint reads as sealed: %s", r)
	}
	if len(r.Narrow) != 1 {
		t.Errorf("the space round the ball is behind a narrow opening: %s", r)
	}
}

// A tube open at both ends keeps nothing, until the plate closes one of them.
func TestTrapsOnPlate(t *testing.T) {
	tube := solid.Cylinder(30, 15, 0).Cut(solid.Cylinder(40, 10, 0))
	if r := Traps(tube, 4, TrapOptions{}); len(r.Liquid)+len(r.Air)+len(r.Sealed) != 0 {
		t.Errorf("an open tube: %s", r)
	}
	r := Traps(tube, 4, TrapOptions{OnPlate: true})
	if len(r.Liquid) != 1 {
		t.Fatalf("a tube on the plate: %s", r)
	}
	trapNear(t, "tube volume", r.Liquid[0].Volume, math.Pi*100*30, 0.05)
}

// A pattern poured through its flat back: a dome under the opening fills, a
// horn that rises beside a low bridge keeps air at its tip.
func TestAirTraps(t *testing.T) {
	bowl := solid.Sphere(12).Intersect(solid.Box(v3.XYZ(40, 40, 20), 0).TranslateZ(-10))
	if ps := AirTraps(bowl, 4, TrapOptions{}); len(ps) != 0 {
		t.Errorf("a bowl poured from its flat side keeps %.1f mm³ of air", PocketVolume(ps))
	}
	// A block open at z = 20, a bridge out of its side at z 0 to 4, and a
	// 6 x 6 post up from the bridge to z = 16: 12 mm of post above the bridge.
	horn := solid.Box(v3.XYZ(10, 10, 20), 0).TranslateZ(10).
		Union(solid.Box(v3.XYZ(20, 6, 4), 0).TranslateXYZ(10, 0, 2)).
		Union(solid.Box(v3.XYZ(6, 6, 16), 0).TranslateXYZ(17, 0, 8))
	ps := AirTraps(horn, 5, TrapOptions{})
	if len(ps) != 1 {
		t.Fatalf("a horn beside the pour: %d pockets", len(ps))
	}
	trapNear(t, "air in the horn", ps[0].Volume, 6*6*12, 0.1)
	if at := ps[0].At; math.Abs(at.X-17) > 1 || at.Z < 15 {
		t.Errorf("vent at %v, want the top of the horn (17, 0, 16)", at)
	}
}

func TestRequireDrains(t *testing.T) {
	RequireDrains(t, trapMug(), 4, TrapOptions{}, 8300)
	f := &ohFakeTB{TB: t}
	RequireDrains(f, trapMug(), 4, TrapOptions{}, 100)
	if len(f.errors) == 0 {
		t.Error("a mug passed as draining")
	}
}
