// Supports: a wall with a pocket in it. OnPlateOnly keeps every support off
// the part, so the fins under the pocket's ceiling stand on the plate in
// front of the wall, lean in, and fork.
package main

import (
	"github.com/snowbldr/fluent-sdfx/solid"
	"github.com/snowbldr/fluent-sdfx/support"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func main() {
	wall := solid.Box(v3.XYZ(10, 40, 40), 0).BottomAt(0)
	pocket := solid.Box(v3.XYZ(7, 20, 10), 0).Translate(v3.XYZ(2.5, 0, 20))

	support.SaveSTL(wall.Cut(pocket), "out.stl", 4, support.FinOptions{OnPlateOnly: true})
}
