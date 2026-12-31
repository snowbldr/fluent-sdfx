package solid_test

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/snowbldr/fluent-sdfx/mesh"
	"github.com/snowbldr/fluent-sdfx/plane"
	"github.com/snowbldr/fluent-sdfx/render"
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

var (
	red   = solid.Material{Name: "red", Color: "#FF0000", Plastic: "TPU 95A"}
	blue  = solid.Material{Name: "blue", Color: "#0000FF"}
	green = solid.Material{Name: "green", Color: "#00FF00"}
	none  = solid.Material{}
)

func at(t *testing.T, what string, s *solid.Solid, p v3.Vec, want solid.Material) {
	t.Helper()
	if got := s.MaterialAt(p); got != want {
		t.Errorf("%s: at %v it is %s, want %s", what, p, got.Label(), want.Label())
	}
}

// halves is a 10 mm cube, red where x < 0 and blue where x > 0: which side
// is which tells where every operation has put it.
func halves() *solid.Solid {
	return solid.Box(v3.XYZ(10, 10, 10), 0).Paint(red).PaintIn(solid.Box(v3.XYZ(20, 20, 20), 0).TranslateX(10), blue)
}

// Each operation, with places whose material follows from what it does. The
// distance must be that of the same operation on the unpainted cube.
func TestPaintFollowsEveryOperation(t *testing.T) {
	type spot struct {
		p v3.Vec
		m solid.Material
	}
	l, r := v3.X(-4), v3.X(4)
	big := solid.Sphere(40)
	for name, c := range map[string]struct {
		do    func(s *solid.Solid) *solid.Solid
		spots []spot
	}{
		"nothing":        {func(s *solid.Solid) *solid.Solid { return s }, []spot{{l, red}, {r, blue}}},
		"Translate":      {func(s *solid.Solid) *solid.Solid { return s.Translate(v3.XYZ(20, 1, 2)) }, []spot{{v3.XYZ(16, 1, 2), red}, {v3.XYZ(24, 1, 2), blue}}},
		"ZeroZ":          {func(s *solid.Solid) *solid.Solid { return s.ZeroZ() }, []spot{{v3.XYZ(-4, 0, 9), red}, {v3.XYZ(4, 0, 9), blue}}},
		"RotateZ":        {func(s *solid.Solid) *solid.Solid { return s.RotateZ(90) }, []spot{{v3.Y(-4), red}, {v3.Y(4), blue}}},
		"RotateX":        {func(s *solid.Solid) *solid.Solid { return s.RotateX(90) }, []spot{{l, red}, {r, blue}}},
		"RotateY":        {func(s *solid.Solid) *solid.Solid { return s.RotateY(90) }, []spot{{v3.Z(4), red}, {v3.Z(-4), blue}}},
		"RotateAxis":     {func(s *solid.Solid) *solid.Solid { return s.RotateAxis(v3.Z(1), 180) }, []spot{{r, red}, {l, blue}}},
		"RotateToVector": {func(s *solid.Solid) *solid.Solid { return s.RotateToVector(v3.X(1), v3.Z(1)) }, []spot{{v3.Z(-4), red}, {v3.Z(4), blue}}},
		"MirrorYZ":       {func(s *solid.Solid) *solid.Solid { return s.MirrorYZ() }, []spot{{r, red}, {l, blue}}},
		"MirrorXY":       {func(s *solid.Solid) *solid.Solid { return s.MirrorXY() }, []spot{{l, red}, {r, blue}}},
		"MirrorXZ":       {func(s *solid.Solid) *solid.Solid { return s.MirrorXZ() }, []spot{{l, red}, {r, blue}}},
		"MirrorXeqY":     {func(s *solid.Solid) *solid.Solid { return s.MirrorXeqY() }, []spot{{v3.Y(-4), red}, {v3.Y(4), blue}}},
		"Scale":          {func(s *solid.Solid) *solid.Solid { return s.TranslateX(5).Scale(v3.XYZ(3, 1, 1)) }, []spot{{v3.X(13), red}, {v3.X(17), blue}}},
		"ScaleUniform":   {func(s *solid.Solid) *solid.Solid { return s.TranslateX(5).ScaleUniform(3) }, []spot{{v3.X(13), red}, {v3.X(17), blue}}},
		"Transform":      {func(s *solid.Solid) *solid.Solid { return s.Transform(solid.RotateZMatrix(180)) }, []spot{{r, red}, {l, blue}}},
		"Center":         {func(s *solid.Solid) *solid.Solid { return s.TranslateX(50).Center() }, []spot{{l, red}, {r, blue}}},
		"an anchor":      {func(s *solid.Solid) *solid.Solid { return s.Left().AtX(0) }, []spot{{v3.X(1), red}, {v3.X(9), blue}}},
		"Cut":            {func(s *solid.Solid) *solid.Solid { return s.Cut(solid.Sphere(2).Paint(green)) }, []spot{{l, red}, {r, blue}, {v3.X(2.1), blue}}},
		"Intersect":      {func(s *solid.Solid) *solid.Solid { return s.Intersect(solid.Sphere(5).Paint(green)) }, []spot{{l, red}, {r, blue}}},
		"SmoothCut":      {func(s *solid.Solid) *solid.Solid { return s.SmoothCut(solid.PolyMax(1), solid.Sphere(2).Paint(green)) }, []spot{{l, red}, {r, blue}}},
		"SmoothIntersect": {func(s *solid.Solid) *solid.Solid {
			return s.SmoothIntersect(solid.PolyMax(1), solid.Sphere(5).Paint(green))
		}, []spot{{l, red}, {r, blue}}},
		"CutPlane":        {func(s *solid.Solid) *solid.Solid { return s.CutPlane(v3.Zero, v3.Z(1)) }, []spot{{v3.XYZ(-4, 0, 1), red}, {v3.XYZ(4, 0, 1), blue}}},
		"Split":           {func(s *solid.Solid) *solid.Solid { a, _ := s.Split(plane.AtZ(0)); return a }, []spot{{v3.XYZ(-4, 0, 1), red}, {v3.XYZ(4, 0, 1), blue}}},
		"Shrink":          {func(s *solid.Solid) *solid.Solid { return s.Shrink(1) }, []spot{{l, red}, {r, blue}}},
		"Grow":            {func(s *solid.Solid) *solid.Solid { return s.Grow(1) }, []spot{{v3.X(-5.9), red}, {v3.X(5.9), blue}}},
		"Offset":          {func(s *solid.Solid) *solid.Solid { return s.Offset(1) }, []spot{{v3.X(-5.9), red}, {v3.X(5.9), blue}}},
		"Shell":           {func(s *solid.Solid) *solid.Solid { return s.Shell(1) }, []spot{{v3.X(-5), red}, {v3.X(5), blue}}},
		"Correct":         {func(s *solid.Solid) *solid.Solid { return s.Correct(0.5) }, []spot{{l, red}, {r, blue}}},
		"Elongate":        {func(s *solid.Solid) *solid.Solid { return s.Elongate(v3.Y(20)) }, []spot{{v3.XYZ(-4, 14, 0), red}, {v3.XYZ(4, 14, 0), blue}}},
		"StraightenBelow": {func(s *solid.Solid) *solid.Solid { return s.StraightenBelow(0) }, []spot{{v3.XYZ(-4, 0, -4), red}, {v3.XYZ(4, 0, -4), blue}}},
		"WithBounds":      {func(s *solid.Solid) *solid.Solid { return s.WithBounds(big.Bounds()) }, []spot{{l, red}, {r, blue}}},
		"SampleGrid":      {func(s *solid.Solid) *solid.Solid { return s.SampleGrid(20) }, []spot{{l, red}, {r, blue}}},
		"Voxel":           {func(s *solid.Solid) *solid.Solid { return s.Voxel(20, nil) }, []spot{{l, red}, {r, blue}}},
		"Array":           {func(s *solid.Solid) *solid.Solid { return s.Array(3, 1, 2, v3.XYZ(20, 0, 30)) }, []spot{{v3.X(36), red}, {v3.X(44), blue}, {v3.XYZ(24, 0, 30), blue}}},
		"SmoothArray":     {func(s *solid.Solid) *solid.Solid { return s.SmoothArray(3, 1, 1, v3.X(20), solid.PolyMin(1)) }, []spot{{v3.X(36), red}, {v3.X(44), blue}}},
		"Multi":           {func(s *solid.Solid) *solid.Solid { return s.Multi(v3.Y(50), v3.Y(-50)) }, []spot{{v3.XYZ(-4, 50, 0), red}, {v3.XYZ(4, -50, 0), blue}}},
		"LineOf":          {func(s *solid.Solid) *solid.Solid { return s.LineOf(v3.Zero, v3.X(60), "x.x") }, []spot{{v3.X(36), red}, {v3.X(44), blue}}},
		"Orient":          {func(s *solid.Solid) *solid.Solid { return s.TranslateX(20).Orient(v3.X(1), []v3.Vec{v3.Y(1), v3.Z(1)}) }, []spot{{v3.Y(16), red}, {v3.Y(24), blue}, {v3.Z(24), blue}}},
		"RotateCopyZ":     {func(s *solid.Solid) *solid.Solid { return s.TranslateX(20).RotateCopyZ(4) }, []spot{{v3.X(16), red}, {v3.Y(24), blue}, {v3.X(-16), red}, {v3.Y(-24), blue}}},
		"RotateCopyAtZ":   {func(s *solid.Solid) *solid.Solid { return s.TranslateX(20).RotateCopyAtZ(2, 90) }, []spot{{v3.Y(16), red}, {v3.Y(-24), blue}}},
		"RotateUnionZ":    {func(s *solid.Solid) *solid.Solid { return s.TranslateX(20).RotateUnionZ(3, solid.RotateZMatrix(90)) }, []spot{{v3.X(16), red}, {v3.Y(24), blue}, {v3.X(-24), blue}}},
		"SmoothRotateUnionZ": {func(s *solid.Solid) *solid.Solid {
			return s.TranslateX(20).SmoothRotateUnionZ(2, solid.RotateZMatrix(180), solid.PolyMin(1))
		}, []spot{{v3.X(-16), red}, {v3.X(-24), blue}}},
		"Union": {func(s *solid.Solid) *solid.Solid { return s.Union(solid.Sphere(3).TranslateX(9)) }, []spot{{l, red}, {r, blue}, {v3.X(11), none}}},
	} {
		got, plain := c.do(halves()), c.do(solid.Box(v3.XYZ(10, 10, 10), 0))
		for _, s := range c.spots {
			at(t, name, got, s.p, s.m)
		}
		if plain.PaintField() != nil {
			t.Errorf("%s: an unpainted solid came out painted", name)
		}
		if got.Bounds() != plain.Bounds() {
			t.Errorf("%s: paint changed the bounds", name)
		}
		for i := range 500 {
			f := float64(i)
			p := v3.XYZ(math.Mod(f*7.31, 60)-30, math.Mod(f*3.17, 60)-30, math.Mod(f*5.03, 60)-30).Raw()
			if got.Evaluate(p) != plain.Evaluate(p) {
				t.Errorf("%s: paint changed the shape at %v", name, p)
				break
			}
		}
	}
}

// Two balls blended over a width: equal shares half way, by symmetry; all
// one material where the blend does not reach; and changing over no more
// than the blend's own width.
func TestBlendMixesOverItsWidth(t *testing.T) {
	const k = 3.0
	s := solid.Sphere(10).Paint(red).TranslateX(-8).SmoothUnion(solid.PolyMin(k), solid.Sphere(10).Paint(blue).TranslateX(8))
	weight := func(p v3.Vec, m solid.Material) float64 {
		for _, sh := range s.SharesAt(p) {
			if sh.Material == m {
				return sh.Weight
			}
		}
		return 0
	}
	if w := weight(v3.Y(6), red); math.Abs(w-0.5) > 1e-6 {
		t.Errorf("half way it is %.3f red, want 0.5", w)
	}
	last := 1.1
	for x := -8.0; x <= 8; x += 0.25 {
		p := v3.XYZ(x, 6, 0)
		r, b := weight(p, red), weight(p, blue)
		if math.Abs(r+b-1) > 1e-9 || r > last+1e-9 {
			t.Errorf("x=%g: %.3f red and %.3f blue", x, r, b)
		}
		last = r
		gap := p.Sub(v3.X(8)).Length() - p.Sub(v3.X(-8)).Length() // how much nearer red's surface is
		if gap >= k && r != 1 || gap <= -k && r != 0 {
			t.Errorf("x=%g: outside the blend it is %.3f red", x, r)
		}
		if math.Abs(gap) < k*0.9 && (r < 1e-3 || r > 1-1e-3) {
			t.Errorf("x=%g: inside the blend it is not mixed: %.3f red", x, r)
		}
	}
}

func TestFadeWidth(t *testing.T) {
	s := solid.Box(v3.XYZ(40, 10, 10), 0).Paint(red).PaintIn(solid.Box(v3.XYZ(100, 100, 100), 0).TranslateX(50), blue, 4)
	for x, want := range map[float64]float64{-3: 0, -2: 0, 0: 0.5, 2: 1, 3: 1} {
		got := 0.0
		for _, sh := range s.SharesAt(v3.X(x)) {
			if sh.Material == blue {
				got = sh.Weight
			}
		}
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("x=%g: %.3f blue, want %g", x, got, want)
		}
	}
}

// Meshed, each material covers what geometry says it does, the border is a
// clean line, and the mesh is still closed.
func TestPaintMesh(t *testing.T) {
	s := halves().PaintIn(solid.Box(v3.XYZ(20, 20, 6), 0).TranslateZ(5), green) // green where z > 2
	tris := mesh.CollectTriangles(s, render.NewMarchingCubesOctreeParallel(37))
	area, all := map[solid.Material]float64{}, []mesh.Triangle3{}
	for _, f := range s.PaintMesh(tris) {
		a := f.Triangle3[1].Sub(f.Triangle3[0]).Cross(f.Triangle3[2].Sub(f.Triangle3[0])).Length() / 2
		area[f.Material] += a
		all = append(all, f.Triangle3)
		for _, p := range f.Triangle3 {
			if f.Material == red && (p.X > 1e-3 || p.Z > 2+1e-3) || f.Material == blue && (p.X < -1e-3 || p.Z > 2+1e-3) || f.Material == green && p.Z < 2-1e-3 {
				// Three meet at one spot, and there a triangle is cut at its middle.
				if math.Abs(p.X) > 0.4 || math.Abs(p.Z-2) > 0.4 {
					t.Fatalf("%s reaches %v", f.Material.Label(), p)
				}
			}
		}
	}
	// The cube is 5 from its middle, so red has x from -5 to 0, z from -5 to
	// 2: a 10x7 end, two 5x7 sides and a 5x10 bottom. Green has the 10x10 top
	// and 40x3 of sides.
	for m, want := range map[solid.Material]float64{red: 190, blue: 190, green: 220} {
		if math.Abs(area[m]-want) > want*0.02 {
			t.Errorf("%s covers %.1f mm², want %g", m.Label(), area[m], want)
		}
	}
	if ok, n := mesh.IsWatertight(all); !ok {
		t.Errorf("the painted mesh has %d open edges", n)
	}
}

// The parts by material fill the whole and do not overlap.
func TestOnly(t *testing.T) {
	s := halves()
	a, b := s.Only(red), s.Only(blue)
	for i := range 2000 {
		f := float64(i)
		p := v3.XYZ(math.Mod(f*7.31, 12)-6, math.Mod(f*3.17, 12)-6, math.Mod(f*5.03, 12)-6)
		in := func(s *solid.Solid) bool { return s.Evaluate(p.Raw()) < 0 }
		if math.Abs(p.X) < 1e-9 {
			continue
		}
		if in(a) != (in(s) && p.X < 0) || in(b) != (in(s) && p.X > 0) {
			t.Fatalf("at %v: whole %v, red %v, blue %v", p, in(s), in(a), in(b))
		}
	}
	at(t, "a part alone", b, v3.X(-4), blue)
}

func TestPaintRefusesNonsense(t *testing.T) {
	for name, f := range map[string]func(){
		"nothing":       func() { solid.Sphere(1).Paint(solid.Material{}) },
		"a color word":  func() { solid.Sphere(1).Paint(solid.Material{Color: "red"}) },
		"negative fade": func() { solid.Sphere(1).PaintIn(solid.Sphere(1), red, -1) },
		"not there":     func() { solid.Sphere(1).Paint(red).Only(blue) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no complaint", name)
				}
			}()
			f()
		}()
	}
}

// The 3MF, read back as XML: the materials by name and color, and every
// triangle's the one its place says, in all three ways it is written.
func TestPainted3MF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.3mf")
	halves().ThreeMF(path, 3)
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	f, err := z.Open("3D/3dmodel.model")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	var m struct {
		Bases []struct {
			Name  string `xml:"name,attr"`
			Color string `xml:"displaycolor,attr"`
		} `xml:"resources>basematerials>base"`
		Verts []struct {
			X float64 `xml:"x,attr"`
		} `xml:"resources>object>mesh>vertices>vertex"`
		Tris []struct {
			V1    int    `xml:"v1,attr"`
			V2    int    `xml:"v2,attr"`
			V3    int    `xml:"v3,attr"`
			P1    int    `xml:"p1,attr"`
			Bambu string `xml:"paint_color,attr"`
			Prusa string `xml:"mmu_segmentation,attr"`
		} `xml:"resources>object>mesh>triangles>triangle"`
	}
	if err := xml.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Bases) != 2 || m.Bases[0].Name != "red (TPU 95A)" || m.Bases[0].Color != "#FF0000" || m.Bases[1].Name != "blue" || m.Bases[1].Color != "#0000FF" {
		t.Fatalf("materials %+v", m.Bases)
	}
	n := [2]int{}
	for _, tr := range m.Tris {
		x := (m.Verts[tr.V1].X + m.Verts[tr.V2].X + m.Verts[tr.V3].X) / 3
		want, code := 0, "4"
		if x > 0 {
			want, code = 1, "8"
		}
		if tr.P1 != want || tr.Bambu != code || tr.Prusa != code {
			t.Fatalf("a triangle at x=%g is %+v", x, tr)
		}
		n[want]++
	}
	if n[0] == 0 || n[1] == 0 || strings.Contains(string(b), "NaN") {
		t.Errorf("triangles by material %v", n)
	}
}
