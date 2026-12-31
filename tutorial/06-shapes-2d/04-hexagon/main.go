// 2D shapes: a regular hexagon by its circumradius (centre to vertex).
package main

import "github.com/snowbldr/fluent-sdfx/shape"

func main() {
	shape.Hexagon(12).Extrude(1).STL("out.stl", 5)
}
