// Anchors: a pin through the axis of a tilted boss. The boss knows its own
// axis and end face, wherever it has been turned and moved.
package main

import (
	"github.com/snowbldr/fluent-sdfx/anchor/feature"
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func main() {
	plate := solid.Box(v3.XYZ(40, 30, 6), 1)
	boss := feature.Cylinder(24, 6, 0).RotateY(30).TranslateZ(8)

	axis, top := boss.At("Axis"), boss.At("TopFace")
	bore := solid.Cylinder(20, 2, 0).
		RotateToVector(v3.Z(1), axis.Dir).
		Translate(top.Pos)

	plate.Union(boss.Solid).Cut(bore).STL("out.stl", 5.0)
}
