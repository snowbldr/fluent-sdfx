package strength

import (
	"errors"
	"math"
	"testing"

	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func box(x0, y0, z0, x1, y1, z1 float64) v3.Box {
	return v3.Box{Min: v3.XYZ(x0, y0, z0), Max: v3.XYZ(x1, y1, z1)}
}

// arm is a bar from x = 0 to l, w wide and h high, sitting on z = 0.
func arm(l, w, h float64) *solid.Solid {
	return solid.Box(v3.XYZ(l, w, h), 0).TranslateXYZ(l/2, 0, h/2)
}

func bend(t *testing.T, s *solid.Solid, l Load, cells int) *Bent {
	t.Helper()
	b, err := Bend(s, l, BendOptions{Cells: cells})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d steps; %s", b.Steps, b.Summary(PLA))
	return b
}

// at is the corner nearest a point.
func at(b *Bent, p v3.Vec) Corner {
	var best Corner
	d := math.Inf(1)
	for _, c := range b.Corners() {
		if e := b.point(c.Place).Sub(p).Length(); e < d {
			d, best = e, c
		}
	}
	return best
}

// A bar held at one end and pushed at the other, against Timoshenko's beam:
// deflection FL³/3EI + FL/kGA, stress at the skin M(h/2)/I. From a thick bar
// down to a sheet one cell through.
func TestBendCantilever(t *testing.T) {
	const l, w, f = 100.0, 10.0, 5.0
	for _, c := range []struct {
		h     float64
		cells int
	}{{10, 40000}, {4, 30000}, {1.2, 2000}} {
		b := bend(t, arm(l, w, c.h), Load{
			Held:   []v3.Box{box(0, -w, -1, 0, w, 99)},
			Pushed: box(l, -w, -1, l, w, 99),
			Force:  v3.Z(-f),
		}, c.cells)
		i, g := w*c.h*c.h*c.h/12, PLA.Stiffness/(2*(1+poisson))
		want := f*l*l*l/3/PLA.Stiffness/i + f*l/(5.0/6*g*w*c.h)
		if got, _ := b.Most(PLA); !about(got, want, 0.04) {
			t.Errorf("%g mm bar bends %.3f mm, want %.3f", c.h, got, want)
		}
		skin := at(b, v3.XYZ(l/2, 0, c.h))
		if want := f * l / 2 * c.h / 2 / i; !about(skin.Stress, want, 0.06) {
			t.Errorf("%g mm bar: %.3f MPa at the skin halfway, want %.3f", c.h, skin.Stress, want)
		}
	}
}

// Pulled straight, the stress is force over area and the stretch FL/EA. Along
// Z it is all pull between the layers, along X none of it is.
func TestBendPull(t *testing.T) {
	post := solid.Box(v3.XYZ(8, 6, 40), 0).TranslateZ(20)
	b := bend(t, post, Load{Held: []v3.Box{box(-9, -9, 0, 9, 9, 0)}, Pushed: box(-9, -9, 40, 9, 9, 40), Force: v3.Z(480)}, 20000)
	mid := at(b, v3.Z(20))
	if !about(mid.Stress, 10, 0.02) || !about(mid.Pull, 10, 0.02) {
		t.Errorf("post: stress %.2f, pull %.2f MPa, want 10 and 10", mid.Stress, mid.Pull)
	}
	if got := mid.Move.Z; !about(got, 10*20, 0.03) {
		t.Errorf("post stretched %.1f by the middle for a stiffness of 1, want 200", got)
	}
	if w := b.Weakest(PLA); !w.Layers || !about(w.Use, 10/PLA.LayerStrength, 0.1) {
		t.Errorf("post: weakest %+v, want the layers at about %.2f", w, 10/PLA.LayerStrength)
	}
	b = bend(t, post.RotateY(90).TranslateX(-20), Load{Held: []v3.Box{box(-20, -9, -9, -20, 9, 9)}, Pushed: box(20, -9, -9, 20, 9, 9), Force: v3.X(480)}, 20000)
	if mid := at(b, v3.Zero); !about(mid.Stress, 10, 0.02) || mid.Pull > 0.2 {
		t.Errorf("lying post: stress %.2f, pull %.2f MPa, want 10 and 0", mid.Stress, mid.Pull)
	}
}

// The weak spot is found where the part is weak: at a neck, not at the grip.
func TestBendFindsTheNeck(t *testing.T) {
	s := solid.Cylinder(30, 8, 0).TranslateZ(15).
		Union(solid.Cylinder(12, 3, 0).TranslateZ(35)).
		Union(solid.Sphere(10).TranslateZ(48))
	b := bend(t, s, Load{Held: []v3.Box{box(-99, -99, 0, 99, 99, 0)}, Pushed: box(-99, -99, 56, 99, 99, 99), Force: v3.X(5)}, 60000)
	w := b.Weakest(PLA)
	if w.At.Z < 29 || w.At.Z > 41 {
		t.Errorf("weakest %+v, want the neck, z 30 to 41", w)
	}
	// M = F (57 - 30) at the foot of a 6 mm rod: 32 M / pi d³ = 6.4 MPa, more
	// at its sharp corner.
	if u := at(b, w.At).Stress; u < 5.5 || u > 13 {
		t.Errorf("%.1f MPa in the neck, want 6.4 and up to twice that at the corner", u)
	}
}

// The answer is the balance itself, whatever grid sped it up: on a plate with
// a slot and a hole the forces left over are nothing next to the push.
func TestSolveThinPlate(t *testing.T) {
	s := arm(80, 50, 1.6).
		Cut(solid.Cylinder(20, 9, 0).TranslateX(40)).
		Cut(solid.Box(v3.XYZ(0.7, 40, 20), 0).TranslateXYZ(62, 10, 0))
	b := bend(t, s, Load{Held: []v3.Box{box(0, -99, -1, 0, 99, 99)}, Pushed: box(80, -99, -1, 80, 99, 99), Force: v3.Z(-2)}, 60000)
	if b.Steps > 120 {
		t.Errorf("took %d steps: the coarse grids are not helping", b.Steps)
	}
}

func TestBendRefuses(t *testing.T) {
	s := arm(20, 10, 10)
	held, end := []v3.Box{box(0, -9, -9, 0, 9, 99)}, box(20, -9, -9, 20, 9, 99)
	two := s.Union(solid.Box(v3.XYZ(5, 5, 5), 0).TranslateXYZ(40, 0, 5))
	for _, c := range []struct {
		name string
		s    *solid.Solid
		l    Load
		want error
	}{
		{"held in the air", s, Load{Held: []v3.Box{box(50, 50, 50, 60, 60, 60)}, Pushed: end, Force: v3.X(1)}, ErrNotHeld},
		{"pushed in the air", s, Load{Held: held, Pushed: box(50, 50, 50, 60, 60, 60), Force: v3.X(1)}, ErrNotPushed},
		{"pushed where it is held", s, Load{Held: held, Pushed: held[0], Force: v3.X(1)}, ErrNotPushed},
		{"another piece", two, Load{Held: held, Pushed: box(42, -9, -9, 99, 9, 99), Force: v3.X(1)}, ErrLoose},
	} {
		if _, err := Bend(c.s, c.l, BendOptions{Cells: 2000}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	if _, err := Bend(s, Load{Held: held, Pushed: end}, BendOptions{}); err == nil {
		t.Error("no force was accepted")
	}
}

func TestRequireStrong(t *testing.T) {
	s := arm(60, 10, 5)
	l := Load{Held: []v3.Box{box(0, -9, -9, 0, 9, 9)}, Pushed: box(60, -9, -9, 60, 9, 9), Force: v3.Z(-10)}
	RequireStrong(t, s, l, PLA, 0.5, 3)
	r := &recorder{TB: t}
	RequireStrong(r, s, l, PLA, 0.05, 0.1)
	if len(r.errs) != 2 {
		t.Errorf("want a complaint about strength and one about bending, got %q", r.errs)
	}
}
