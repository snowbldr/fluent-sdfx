package history

import (
	"encoding/json"
	"strings"
	"testing"

	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

// The grip of testdata/materials.yaml, built along Z and laid along X at the
// end, so its top (z = 30, where the knob is) comes to x = 30.
func TestPaintInAHistory(t *testing.T) {
	h := load(t, "testdata/materials.yaml")
	r := eval(t, h)
	if len(r.Bodies) != 1 {
		t.Fatalf("%d bodies, want 1: a region is a place, not a part", len(r.Bodies))
	}
	s := r.Bodies[0].Solid
	for p, want := range map[v3.Vec]string{
		v3.XYZ(-20, 0, 10): "skin",
		v3.XYZ(0, 0, 10):   "grip",
		v3.XYZ(5, 10, 0):   "grip", // the band is 12 long, so to 6 either way
		v3.XYZ(7, 10, 0):   "skin",
		v3.XYZ(37, 0, 4):   "knob",
	} {
		if got := s.MaterialAt(p); got.Name != want {
			t.Errorf("at %v it is %s, want %s", p, got.Label(), want)
		}
	}
	// Another color in the params is another part; the shape's steps stay.
	rt := NewRuntime(Options{})
	rt.Eval(h)
	h.Params["skin"].(map[string]any)["color"] = "#101010"
	r = rt.Eval(h)
	if got := r.Bodies[0].Solid.MaterialAt(v3.XYZ(-20, 0, 10)).Color; got != "#101010" {
		t.Errorf("after the change the skin is %s", got)
	}
	if !stepNamed(r, "band").Cached || stepNamed(r, "handle").Cached {
		t.Error("the color must redo the painted step and not the others")
	}
}

func TestBakedAndLoadedPaint(t *testing.T) {
	src := `
steps:
  - {name: ball, op: solid.Sphere, args: [12]}
  - {name: half, op: solid.Box, args: {size: [40, 40, 40], round: 0}, then: [{op: TranslateX, args: [20]}]}
  - {name: a, op: Paint, on: ball, args: {name: red, color: "#FF0000"}}
  - {name: b, op: PaintIn, args: {region: half, material: {name: blue}}}
  - {name: p1, op: sculpt.Pull, args: {at: [0, 0, 12], by: [0, 0, 2], radius: 8}}
  - {name: p2, op: sculpt.Pull, args: {at: [0, 0, -12], by: [0, 0, -2], radius: 8}}
`
	dir := t.TempDir()
	for _, from := range []string{"baked", "from disk"} {
		r := NewRuntime(cacheOpts(dir)).Eval(parsed(t, src))
		if err := r.Err(); err != nil {
			t.Fatal(err)
		}
		if s := stepNamed(r, "p2"); !s.Baked || s.FromDisk != (from == "from disk") {
			t.Fatalf("%s: %+v", from, s)
		}
		s := r.Solid()
		if a, b := s.MaterialAt(v3.X(-11)).Name, s.MaterialAt(v3.X(11)).Name; a != "red" || b != "blue" {
			t.Errorf("%s: left is %s and right is %s", from, a, b)
		}
	}
}

// The target material is asked for when it is missing, and its advice given
// when it is there; it changes no geometry and no cache key.
func TestTargetMaterial(t *testing.T) {
	const steps = "steps:\n  - {name: ball, op: solid.Sphere, args: [5]}\n"
	rt := NewRuntime(Options{})
	advice := func(src string) (*Result, string) {
		h := parsed(t, src)
		if got := marshalled(t, h); !strings.HasPrefix(got, strings.SplitAfter(src, "\n")[0]) {
			t.Errorf("saved as %q", got)
		}
		r := rt.Eval(h.Clone())
		if err := r.Err(); err != nil {
			t.Fatal(err)
		}
		return r, strings.Join(r.Advice, "\n")
	}
	if _, a := advice(steps); !strings.Contains(a, "Ask what the part will be printed in") {
		t.Errorf("with no material: %q", a)
	}
	r, a := advice("material: TPU # bendy\n" + steps)
	if r.Material != "TPU" || !strings.Contains(a, "a clip that holds in PLA lets go") {
		t.Errorf("TPU: %q", a)
	}
	if !stepNamed(r, "ball").Cached {
		t.Error("naming the material computed the part again")
	}
	if _, a := advice("material: PCTG\n" + steps); !strings.Contains(a, "No figures for PCTG") {
		t.Errorf("PCTG: %q", a)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"material":"TPU"`) {
		t.Errorf("the result's JSON has no material: %s", b)
	}
}

func TestPaintKeepsFeatures(t *testing.T) {
	r := evalYAML(t, `
steps:
  - {name: post, op: solid.Cylinder, args: [10, 3, 0], then: [{op: Paint, args: {name: red}}]}
  - {name: on, op: solid.Sphere, args: [1], then: [{op: Translate, args: [post.TopFace]}]}
`)
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	if got := r.SolidOf("on").Bounds().Center(); !got.Equals(v3.Z(5), 1e-9) {
		t.Errorf("the ball is at %v", got)
	}
}
