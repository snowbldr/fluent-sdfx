// Sculpt: two blended balls with a nose pulled out of the face, then
// hollowed to an even wall.
package main

import (
	"github.com/snowbldr/fluent-sdfx/anchor"
	"github.com/snowbldr/fluent-sdfx/sculpt"
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func main() {
	body := solid.Sphere(12)
	head := solid.Sphere(8).TranslateZ(14)
	figure := body.SmoothUnion(solid.RoundMin(3), head)

	// Find the face with a ray from the front, and pull that point 4 mm out.
	face := anchor.Ray(figure, v3.XYZ(0, -40, 14), v3.Y(1))
	figure = sculpt.Pull(figure, face.Pos, v3.Y(-4), 7)

	// Shell reads distances, and a pull leaves them wrong: redistance first.
	exact := sculpt.Sample(figure, 128).Redistance().Solid()

	// Cut in half to show the wall.
	exact.Shell(1.6).CutPlane(v3.Zero, v3.X(-1)).STL("out.stl", 5.0)
}
