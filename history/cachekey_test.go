package history

import (
	"testing"
)

// A step that is off and has nothing to pass on is not the step it was
// when on: what uses it must be blocked, in a warm runtime as in a new one.
func TestTurningOffAStepWithNoInputBlocksItsUsers(t *testing.T) {
	h, err := Parse([]byte(`
steps:
  - {name: a, op: solid.Sphere, args: [5]}
  - {name: b, op: solid.Sphere, args: [4]}
  - {name: c, op: solid.UnionAll, args: [a, b]}
`))
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(Options{})
	if err := rt.Eval(h).Err(); err != nil {
		t.Fatal(err)
	}
	h.SetOff(0, true)
	if s := rt.Eval(h).Steps[2]; s.Status != Blocked {
		t.Errorf("c uses a, which is off with no input, and is %s", s.Status)
	}
	h.SetOff(0, false)
	if r := rt.Eval(h); r.Err() != nil || !r.Steps[2].Cached {
		t.Errorf("turning a back on does not find the old result: %+v", r.Steps[2])
	}
}

// Two steps that swap names swap places in every step that names them.
func TestSwappingNamesIsAChange(t *testing.T) {
	h, err := Parse([]byte(`
steps:
  - {name: a, op: solid.Box, args: [[20, 20, 20], 0]}
  - {name: b, op: solid.Sphere, args: [4]}
  - {name: c, op: solid.SmoothCut, args: {max: {op: solid.PolyMax, args: [1]}, s: a, tools: [b]}}
`))
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(Options{})
	if err := rt.Eval(h).Err(); err != nil {
		t.Fatal(err)
	}
	h.Steps[0].Name, h.Steps[1].Name = "b", "a"
	got := rt.Eval(h).SolidOf("c").Bounds().Size().X
	want := NewRuntime(Options{}).Eval(h).SolidOf("c").Bounds().Size().X
	if got != want {
		t.Errorf("after the swap the warm runtime cuts a solid %v wide, a new one %v", got, want)
	}
}

// Renaming a step that nothing names recomputes nothing.
func TestRenameAloneRecomputesNothing(t *testing.T) {
	h, err := Parse([]byte(`
steps:
  - {name: a, op: solid.Sphere, args: [5]}
  - {op: TranslateX, args: [3]}
`))
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(Options{})
	rt.Eval(h)
	h.Steps[0].Name = "z"
	for _, s := range rt.Eval(h).Steps {
		if !s.Cached {
			t.Errorf("step %d ran again after a rename", s.Index)
		}
	}
}
