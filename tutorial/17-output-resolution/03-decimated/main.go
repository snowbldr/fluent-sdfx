// Output: high-res render, decimated. Visually
// similar to the full mesh but a fraction of the file size.
//
// Any trailing argument between 0 and 1 turns decimation on. How far the
// surface may move (0.05 mm by default) decides how many triangles go.
package main

import (
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func main() {
	solid.Box(v3.XYZ(20, 20, 20), 4).
		Cut(solid.Sphere(11)).
		STL("out.stl", 8.0, 0.75)
}
