package sculpt

import (
	"bytes"
	"math"
	"testing"

	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

var (
	red  = solid.Material{Name: "red", Color: "#FF0000"}
	blue = solid.Material{Name: "blue", Plastic: "PLA"}
)

// paintedBall is red left of x = 1 and blue right of it, with a fade of 4.
func paintedBall() *solid.Solid {
	return solid.Sphere(10).Paint(red).PaintIn(solid.Box(v3.XYZ(100, 100, 100), 0).TranslateX(51), blue, 4)
}

func samePaint(t *testing.T, what string, s *solid.Solid) {
	t.Helper()
	for i := range 400 {
		f := float64(i)
		p := v3.XYZ(math.Mod(f*7.31, 20)-10, math.Mod(f*3.17, 20)-10, math.Mod(f*5.03, 20)-10)
		if math.Abs(p.X-1) < 1e-3 {
			continue
		}
		want := red
		if p.X > 1 {
			want = blue
		}
		if got := s.MaterialAt(p); got != want {
			t.Fatalf("%s: at %v it is %s, want %s", what, p, got.Label(), want.Label())
		}
		// The fade is a smoothstep over 4 mm round x = 1; the grid reads it
		// between cells of 0.5 mm.
		u := math.Min(math.Max(0.5+(p.X-1)/4, 0), 1)
		w := 0.0
		for _, sh := range s.SharesAt(p) {
			if sh.Material == blue {
				w = sh.Weight
			}
		}
		if math.Abs(w-u*u*(3-2*u)) > 0.02 {
			t.Fatalf("%s: at x=%.2f it is %.3f blue, want %.3f", what, p.X, w, u*u*(3-2*u))
		}
	}
}

func TestGridKeepsPaint(t *testing.T) {
	g := Sample(paintedBall(), 40)
	samePaint(t, "Sample", g.Solid())
	samePaint(t, "Smooth", g.Smooth(1).Solid())
	samePaint(t, "Redistance", g.Redistance().Solid())
	samePaint(t, "Keep", g.Keep(v3.Zero).Solid())
	if Sample(solid.Sphere(10), 20).Solid().PaintField() != nil {
		t.Error("a grid of an unpainted solid is painted")
	}
	for _, compress := range []bool{false, true} {
		var b bytes.Buffer
		if err := g.Encode(&b, compress); err != nil {
			t.Fatal(err)
		}
		file := bytes.Clone(b.Bytes())
		back, err := DecodeGrid(&b)
		if err != nil {
			t.Fatal(err)
		}
		sameGrid(t, back, g)
		for m := range g.paint.mats {
			if back.paint.mats[m] != g.paint.mats[m] {
				t.Fatalf("material %d came back as %+v", m, back.paint.mats[m])
			}
			for i := range g.vals {
				if back.paint.dist[m][i] != g.paint.dist[m][i] || back.paint.weight[m][i] != g.paint.weight[m][i] {
					t.Fatalf("paint sample %d changed", i)
				}
			}
		}
		for _, cut := range []int{len(file) - 1, len(file) - 40, len(file) / 2} {
			if _, err := DecodeGrid(bytes.NewReader(file[:cut])); err == nil {
				t.Errorf("a file cut at %d of %d was read", cut, len(file))
			}
		}
		file[len(file)*3/4] ^= 4 // in the paint
		if _, err := DecodeGrid(bytes.NewReader(file)); err == nil {
			t.Error("damaged paint was read")
		}
	}
}

// Paint is on the surface that is pulled: the grabbed spot arrives in its
// color, and beyond the brush nothing changes.
func TestPullTakesThePaintAlong(t *testing.T) {
	spot := solid.Sphere(2).TranslateZ(10)
	s := Pull(solid.Sphere(10).Paint(red).PaintIn(spot, blue), v3.Z(10), v3.Z(3), 8)
	for p, want := range map[v3.Vec]solid.Material{v3.Z(13): blue, v3.Z(-10): red, v3.X(10): red} {
		if got := s.MaterialAt(p); got != want {
			t.Errorf("at %v it is %s, want %s", p, got.Label(), want.Label())
		}
	}
}
