// Supports: a hook printed leaning over, so its layers cross the root of
// the hook instead of lining up with it, held up by fins.
package main

import (
	"github.com/snowbldr/fluent-sdfx/solid"
	"github.com/snowbldr/fluent-sdfx/support"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func main() {
	back := solid.Box(v3.XYZ(6, 24, 50), 1)
	arm := solid.Box(v3.XYZ(30, 24, 6), 1)
	lip := solid.Box(v3.XYZ(6, 24, 14), 1)

	hook := back.
		Union(arm.Translate(v3.XYZ(12, 0, 10))).
		Union(lip.Translate(v3.XYZ(24, 0, 14)))

	// Into the print frame first: lowest point on the plate, +Z the layer
	// direction.
	leaning := hook.RotateY(35).ZeroZ()

	// The part at 6 cells per mm, and its supports as separate exact shells.
	support.SaveSTL(leaning, "out.stl", 6, support.FinOptions{})
}
