package history

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/snowbldr/fluent-sdfx/anchor/feature"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func evalYAML(t *testing.T, src string) *Result {
	t.Helper()
	h, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return NewRuntime(Options{}).Eval(h)
}

// anchorAt finds one entry of Result.Anchors.
func anchorAt(t *testing.T, r *Result, ref string) AnchorInfo {
	t.Helper()
	for _, a := range r.Anchors() {
		if a.Ref == ref {
			return a
		}
	}
	t.Fatalf("Anchors has no %s (first problem: %v)", ref, r.Err())
	return AnchorInfo{}
}

func wantVec(t *testing.T, what string, got, want v3.Vec) {
	t.Helper()
	if !got.Equals(want, 1e-9) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

func center(r *Result, name string) v3.Vec { return r.SolidOf(name).Bounds().Center() }

// A peg stands on the end of a turned boss, and a knob on the plate. When a
// param changes, both move with the faces they are on.
func TestFeaturesReflow(t *testing.T) {
	src := `
params: {len: 20, t: 4}
steps:
  - {name: plate, op: solid.Box, args: {size: [60, 40, $t], round: 0}}
  - name: boss
    op: solid.Cylinder
    args: {height: $len, radius: 5, round: 0}
    then: [{op: RotateY, args: [90]}, {op: TranslateZ, args: [30]}]
  - {name: moved, op: TranslateY, on: boss, args: [7]}
  - {name: peg, op: solid.Sphere, args: [2], then: [{op: Translate, args: [moved.TopFace]}]}
  - {name: knob, op: solid.Sphere, args: [2], then: [{op: Translate, args: [plate.TopFace]}]}
`
	h, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(Options{})
	r := rt.Eval(h)
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	wantVec(t, "peg", center(r, "peg"), v3.XYZ(10, 7, 30)) // half of 20 along X
	wantVec(t, "knob", center(r, "knob"), v3.Z(2))
	h.Params["len"], h.Params["t"] = 50, 10
	r = rt.Eval(h)
	wantVec(t, "peg after the change", center(r, "peg"), v3.XYZ(25, 7, 30))
	wantVec(t, "knob after the change", center(r, "knob"), v3.Z(5))
}

// Where a parameter is a direction the feature gives its direction; where
// it is a place, its position; and a member gives what it says.
func TestFeatureGivesPointOrDirection(t *testing.T) {
	r := evalYAML(t, `
steps:
  - {name: boss, op: solid.Cylinder, args: [20, 5, 0], then: [{op: RotateY, args: [90]}, {op: TranslateZ, args: [30]}]}
  - {name: pin, op: solid.Cylinder, args: [8, 1, 0], then: [{op: RotateToVector, args: {from: [0, 0, 1], to: boss.Axis}}]}
  - {name: spun, op: solid.Sphere, args: [1], then: [{op: Translate, args: [[0, 0, 5]]}, {op: RotateAxis, args: [boss.Axis, 90]}]}
  - {name: byDir, op: solid.Sphere, args: [1], then: [{op: Translate, args: [boss.Axis.Dir]}]}
  - {name: ring, op: solid.Torus, args: [17, 2]}
  - {name: disc, op: solid.Cylinder, args: [2, ring.Ring.Radius, 0]}
  - {name: hit, anchor: {on: boss, ray: {from: [40, 0, 30], dir: boss.BottomFace}}}
  - {name: bad, op: solid.Sphere, args: [1], then: [{op: RotateAxis, args: [boss.CenterPoint, 90]}]}
  - {name: bad2, op: solid.Sphere, args: [boss.Axis.Radius]}
`)
	wantVec(t, "pin's end", anchorAt(t, r, "pin.TopFace").Pos, v3.X(4))
	wantVec(t, "spun about X", center(r, "spun"), v3.Y(-5))
	wantVec(t, "moved by a direction", center(r, "byDir"), v3.X(1))
	if got := r.SolidOf("disc").Bounds().Size().X; math.Abs(got-34) > 1e-9 {
		t.Errorf("disc is %v wide, want twice the ring's radius, 34", got)
	}
	hit := anchorAt(t, r, "hit")
	if hit.Pos.Sub(v3.XZ(10, 30)).Length() > 1e-3 {
		t.Errorf("ray along the bottom face's normal hits %v, want (10, 0, 30)", hit.Pos)
	}
	for name, want := range map[string]string{"bad": "no direction", "bad2": "no radius"} {
		if e := stepNamed(r, name).Error; !strings.Contains(e, want) {
			t.Errorf("%s: error %q does not say %q", name, e, want)
		}
	}
}

func stepNamed(r *Result, name string) StepResult {
	for _, s := range r.Steps {
		if s.Name == name {
			return s
		}
	}
	return StepResult{}
}

// Features follow a placement, a scale, a mirror and an off step, and a
// feature works as the anchor of a placement.
func TestFeaturesFollowPlacements(t *testing.T) {
	r := evalYAML(t, `
steps:
  - {name: plate, op: solid.Box, args: {size: [60, 40, 4], round: 0}, then: [{op: TranslateX, args: [10]}]}
  - name: post
    op: On
    on: rod.BottomFace
    args: [plate.TopFace]
  - {name: rod, op: solid.Cylinder, args: [10, 3, 0]}
  - {name: post2, op: On, on: rod.BottomFace, args: [plate.TopFace], then: [{op: Solid}]}
  - {name: byBox, op: Bottom, on: rod, then: [{op: On, args: [plate.Top]}, {op: Solid}, {op: MirrorYZ}]}
  - {name: atPoint, op: Top, on: rod, then: [{op: At, args: [[1, 2, 3]]}]}
  - {name: skipped, op: TranslateX, on: atPoint, args: [100], off: true}
  - {name: twice, op: TranslateX, on: rod, args: [5], mirror: x}
  - {name: shifted, op: Translate, on: rod, args: [[5, 0, 1]], mirror: x}
  - {name: joined, op: On, on: rod.BottomFace, args: [plate.TopFace], then: [{op: Union}]}
`)
	if s := stepNamed(r, "post"); s.Status != Failed || !strings.Contains(s.Error, "later") && !strings.Contains(s.Error, "after") {
		t.Errorf("a step using a later one is %v %q", s.Status, s.Error)
	}
	wantVec(t, "post's top", anchorAt(t, r, "post2.TopFace").Pos, v3.XZ(10, 12))
	wantVec(t, "mirrored top", anchorAt(t, r, "byBox.TopFace").Pos, v3.XZ(-10, 12))
	wantVec(t, "placed at a point", anchorAt(t, r, "atPoint.TopFace").Pos, v3.XYZ(1, 2, 3))
	wantVec(t, "through an off step", anchorAt(t, r, "skipped.TopFace").Pos, v3.XYZ(1, 2, 3))
	wantVec(t, "a number moved twice", anchorAt(t, r, "twice.TopFace").Pos, v3.XZ(10, 5))
	wantVec(t, "a vector mirrored back", anchorAt(t, r, "shifted.TopFace").Pos, v3.Z(7))
	for _, a := range r.Anchors() {
		if strings.HasPrefix(a.Ref, "joined.") && a.Feature != "" {
			t.Errorf("a union has the feature %s", a.Ref)
		}
	}
}

// Where a feature cannot be followed the error says which call lost it and
// what to use instead. Box anchors keep their meaning.
func TestFeatureErrors(t *testing.T) {
	r := evalYAML(t, `
steps:
  - {name: a, op: solid.Cylinder, args: [10, 5, 0]}
  - {name: b, op: solid.Sphere, args: [6]}
  - {name: both, op: solid.SmoothUnion, args: [{op: solid.RoundMin, args: [1]}, a, b]}
  - {name: hollow, op: Shell, on: a, args: [1]}
  - {name: turned, op: RotateX, on: hollow, args: [30]}
  - {name: pulled, op: sculpt.Pull, on: a, args: {at: a.Top, by: [0, 0, 1], radius: 4}}
  - {name: oval, op: solid.Torus, args: [9, 1], then: [{op: Scale, args: [[2, 1, 1]]}]}
  - {name: e1, op: solid.Sphere, args: [1], then: [{op: Translate, args: [both.Axis]}]}
  - {name: e2, op: solid.Sphere, args: [1], then: [{op: Translate, args: [turned.TopFace]}]}
  - {name: e3, op: solid.Sphere, args: [1], then: [{op: Translate, args: [pulled.TopFace]}]}
  - {name: e4, op: solid.Sphere, args: [1], then: [{op: Translate, args: [oval.Ring]}]}
  - {name: e5, op: solid.Sphere, args: [1], then: [{op: Translate, args: [a.TopFase]}]}
  - {name: e6, op: solid.Sphere, args: [1], then: [{op: Translate, args: [a.Axis.Normal]}]}
  - {name: e7, op: solid.Sphere, args: [1], then: [{op: Translate, args: [both.Tpo]}]}
  - {name: e8, op: solid.Sphere, args: [1], then: [{op: Translate, args: [b.TopFace]}]}
  - {name: fine, op: solid.Sphere, args: [1], then: [{op: Translate, args: [both.Bottom]}]}
`)
	for name, want := range map[string][]string{
		"e1": {"both", "Axis", "SmoothUnion", "blend", "both.Top", "anchor"},
		"e2": {"turned", "Shell", "surface"},
		"e3": {"Pull", "sculpt"},
		"e4": {"Ring", "ellipse"},
		"e5": {"TopFase", "did you mean TopFace"},
		"e6": {"Pos, Dir and Radius"},
		"e7": {"did you mean Top"},
		"e8": {"no feature TopFace", "CenterPoint"},
	} {
		s := stepNamed(r, name)
		if s.Status != Failed {
			t.Errorf("%s is %s, want an error", name, s.Status)
		}
		for _, w := range want {
			if !strings.Contains(s.Error, w) {
				t.Errorf("%s: %q does not mention %q", name, s.Error, w)
			}
		}
	}
	if got, box := center(r, "fine"), r.SolidOf("both").Bounds(); got.Sub(v3.Z(box.Min.Z)).Length() > 1e-9 {
		t.Errorf("both.Bottom is at %v, want the middle of the bounds' underside, z %v", got, box.Min.Z)
	}
}

// Anchors lists features beside the box anchors, and only they carry the
// new JSON fields.
func TestAnchorsListFeatures(t *testing.T) {
	r := evalYAML(t, `
steps:
  - {name: ring, op: solid.Torus, args: [17, 2], then: [{op: RotateX, args: [90]}, {op: TranslateX, args: [3]}]}
`)
	a := anchorAt(t, r, "ring.Ring")
	if a.Feature != "ring" || a.Radius != 17 || a.Dir == nil || a.Normal != nil {
		t.Fatalf("ring.Ring is %+v", a)
	}
	wantVec(t, "ring centre", a.Pos, v3.X(3))
	wantVec(t, "ring axis", *a.Dir, v3.Y(-1))
	b, _ := json.Marshal(anchorAt(t, r, "ring.Top"))
	if s := string(b); strings.Contains(s, "feature") || strings.Contains(s, "dir") || strings.Contains(s, "radius") {
		t.Errorf("a box anchor's JSON changed: %s", s)
	}
	b, _ = json.Marshal(r)
	if strings.Contains(string(b), "Ring") {
		t.Errorf("features leaked into the result's JSON: %s", b)
	}
}

// The table says exactly what each constructor gives.
func TestEveryConstructorsFeatures(t *testing.T) {
	h := load(t, "testdata/constructors.yaml")
	r := NewRuntime(Options{}).Eval(h)
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]bool{}
	for i, s := range h.Steps {
		key := s.Op
		if !strings.Contains(key, ".") {
			key = map[bool]string{true: "solid.Box3.", false: "shape.Shape."}[s.Name == "bounds"] + key
		}
		if ctors[key].fn == nil {
			continue
		}
		set, err := r.Steps[i].feats.get()
		if err != nil {
			t.Errorf("%s: %v", s.Name, err)
			continue
		}
		if got[key] == nil {
			got[key] = map[string]bool{}
		}
		for _, n := range set.Names() {
			if stem := strings.TrimRight(n, "0123456789"); stem == "Hole" || stem == "Post" {
				n = stem + "N"
			}
			got[key][n] = true
		}
	}
	for key, c := range ctors {
		if got[key] == nil {
			t.Errorf("testdata/constructors.yaml has no %s", key)
			continue
		}
		var have []string
		for n := range got[key] {
			have = append(have, n)
		}
		want := append([]string{}, c.names...)
		sort.Strings(have)
		sort.Strings(want)
		if !reflect.DeepEqual(have, want) {
			t.Errorf("%s gives %v; the table says %v", key, have, want)
		}
	}
}

// Every op that makes a solid has features, carries them, or says why not,
// so a new library function cannot be forgotten.
func TestEverySolidOpHasAFeatureRule(t *testing.T) {
	for _, op := range Palette() {
		if op.Registered || op.Returns != "solid.Solid" && op.Returns != "solid.AnchoredSolid" && op.Returns != "solid.Placement" {
			continue
		}
		key := op.Op
		if op.Kind == "method" {
			key = op.Receiver + "." + op.Op
		}
		out := map[string]reflect.Type{"solid.Solid": solidType, "solid.AnchoredSolid": anchoredT, "solid.Placement": placeType}[op.Returns]
		if r, _ := ruleFor(key, out); r == loses && featureless[key] == "" {
			t.Errorf("%s makes a solid and history/features.go says nothing about its features: add it to ctors (and package feature), movers or featureless", key)
		}
	}
}

// A constructor's twin takes the constructor's arguments, and no feature
// hides behind a member a solid already has.
func TestFeatureTableMatchesTheLibrary(t *testing.T) {
	for key, c := range ctors {
		var want []reflect.Type
		if f, ok := genFuncs[key]; ok {
			ft := reflect.TypeOf(f)
			for i := 0; i < ft.NumIn(); i++ {
				want = append(want, ft.In(i))
			}
		} else {
			recv := map[string]reflect.Type{"shape.Shape": shapeType, "solid.Box3": genTypes["solid.Box3"]}[key[:strings.LastIndex(key, ".")]]
			m, ok := recv.MethodByName(key[strings.LastIndex(key, ".")+1:])
			if !ok {
				t.Errorf("no op %s", key)
				continue
			}
			for i := 0; i < m.Type.NumIn(); i++ {
				want = append(want, m.Type.In(i))
			}
		}
		ft := reflect.TypeOf(c.fn)
		if ft.NumIn() != len(want) {
			t.Errorf("%s takes %d arguments, its twin %d", key, len(want), ft.NumIn())
			continue
		}
		for i, w := range want {
			if w.Kind() == reflect.Pointer && w.Elem().Name() == "Box3" {
				w = w.Elem()
			}
			if !w.AssignableTo(ft.In(i)) {
				t.Errorf("%s argument %d is %v, its twin's %v", key, i, w, ft.In(i))
			}
		}
		for _, n := range c.names {
			for _, typ := range []reflect.Type{solidType, gridType, reflect.PointerTo(anchoredT)} {
				_, m := typ.MethodByName(n)
				_, f := typ.Elem().FieldByName(n)
				if m || f {
					t.Errorf("%s: feature %s is already a member of %v", key, n, typ)
				}
			}
		}
	}
	if setType != reflect.TypeOf(&feature.Set{}) {
		t.Error("setType is not feature.Set")
	}
}

// The README lists every op with features and all of their names.
func TestReadmeListsFeatures(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		cells := strings.Split(line, "|")
		if len(cells) != 4 {
			continue
		}
		for _, op := range strings.Split(cells[1], ",") {
			rows[strings.Trim(op, " `")] = cells[2]
		}
	}
	for _, key := range featureOps() {
		if key == "solid.Box3.Solid" || strings.HasPrefix(key, "shape.Shape.") && key != "shape.Shape.Through" {
			continue // the README says these are as their functions
		}
		key = strings.TrimPrefix(key, "shape.Shape.")
		row, ok := rows[key]
		if !ok {
			t.Errorf("the README's feature table has no %s", key)
			continue
		}
		full := key
		if key == "Through" {
			full = "shape.Shape.Through"
		}
		for _, n := range ctors[full].names {
			if !strings.Contains(row, "`"+n+"`") {
				t.Errorf("the README does not give %s the feature %s", key, n)
			}
		}
	}
}

// A solid placed by one of its anchors has moved: the one it was placed
// from is not a body as well. Taking only a point from it leaves it be.
func TestPlacedSolidIsNotAlsoABody(t *testing.T) {
	for name, c := range map[string]struct{ step, want string }{
		"box anchor":                      {`{name: on, op: On, on: ball.Bottom, args: [plate.Top], then: [{op: Solid}]}`, "on"},
		"feature":                         {`{name: on, op: On, on: ball.CenterPoint, args: [plate.TopFace], then: [{op: Solid}]}`, "on"},
		"at a point":                      {`{name: on, op: At, on: ball.Bottom, args: [[0, 0, 2]]}`, "plate on"},
		"only a point":                    {`{name: on, op: solid.Sphere, args: [1], then: [{op: Translate, args: [ball.Top]}]}`, "plate ball on"},
		"a function of a point":           {`{name: on, op: obj.Axes3D, on: ball.Top, args: [[0, 0, 30]]}`, "plate ball on"},
		"a function of a feature's point": {`{name: on, op: obj.Axes3D, on: ball.CenterPoint, args: [[9, 9, 30]]}`, "plate ball on"},
	} {
		r := evalYAML(t, `
steps:
  - {name: plate, op: solid.Box, args: {size: [40, 40, 4], round: 0}}
  - {name: ball, op: solid.Sphere, args: [5]}
  - `+c.step+`
`)
		if s := stepNamed(r, "on"); s.Status != OK {
			t.Errorf("%s: %v %s", name, s.Status, s.Error)
			continue
		}
		var got []string
		for _, b := range r.Bodies {
			got = append(got, b.Name)
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s: bodies are %q, want %q", name, g, c.want)
		}
	}
}
