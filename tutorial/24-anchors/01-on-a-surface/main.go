// Anchors: a knob put where a ray from the front meets a blended form, and
// turned to stand square on it.
package main

import (
	"github.com/snowbldr/fluent-sdfx/anchor"
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func main() {
	form := solid.Sphere(15).SmoothUnion(solid.RoundMin(6), solid.Sphere(9).TranslateZ(18))

	at := anchor.Ray(form, v3.XYZ(20, -40, 8), v3.XYZ(-0.4, 1, 0))

	knob := solid.Cylinder(8, 2.5, 0.5).
		RotateToVector(v3.Z(1), at.Normal).
		Translate(at.Offset(3)) // its middle 3 mm out, so 1 mm is sunk in

	form.Union(knob).STL("out.stl", 5.0)
}
