// Package start: a plain vertical cylinder before the
// diode boss is added.
package start

import "github.com/snowbldr/fluent-sdfx/solid"

const (
	postH = 30.0
	postR = 10.0
)

func Build() *solid.Solid {
	return solid.Cylinder(postH, postR, 0)
}
