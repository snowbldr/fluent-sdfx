# Modifiers

Shell, Offset, Shrink, Grow, Elongate: operations that reshape an existing solid in place.

Where transforms move a solid and booleans combine solids, *modifiers* reshape an existing solid. They take the same input and produce a slightly bigger / smaller / hollowed / stretched version.

## Shell: hollow it out

`Shell(thickness)` carves out the interior, leaving walls of the given thickness, centred on the original surface: half goes inward and half outward, so the part grows by half the thickness on every side. The result is closed on all sides; to actually open it (e.g. for a box or cup), `Cut` away the side you want to remove.

<!-- src: tutorial/12-modifiers/01-shell/main.go -->
```go
// Modifiers: Shell hollows out a solid, leaving a wall of the given thickness.
//
// Shell is closed on all sides; cut the top off to actually turn it into
// a cup. `BottomAt(7)` drops the cut tool so its bottom face sits at z=7,
// 3mm below the shelled cylinder's top, without thinking about the
// tool's own height.
package main

import "github.com/snowbldr/fluent-sdfx/solid"

func main() {
	solid.Cylinder(20, 12, 1).
		Shell(1.5).
		Cut(solid.Cylinder(4, 13, 0).BottomAt(7)).
		STL("out.stl", 6.0)
}
```

<figure>
  <img src="../images/12-modifiers-01-shell.png" alt="A 12mm-radius cylinder shelled to 1.5mm walls, with the top cut off to make a cup.">
  <figcaption>A 12mm-radius cylinder shelled to 1.5mm walls, with the top cut off to make a cup.</figcaption>
</figure>

> [!WARNING]
> Because the wall straddles the surface, a 20mm sphere shelled at 2 spans 22mm. When the outside size matters, `Shrink` by half the thickness first, or model the wall as a `Cut` of two sized solids.

## Offset: move every surface along its normal

`Offset(distance)` moves every point on the surface outward (positive) or inward (negative) along its surface normal. Outside corners come out rounded when it grows a part.

<!-- src: tutorial/12-modifiers/02-offset/main.go -->
```go
// Modifiers: Offset moves every surface along its outward normal by the
// given distance. Positive offset grows the solid, negative shrinks.
//
// Shrink and Grow are the same operation with the sign built in.
package main

import (
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func main() {
	solid.Box(v3.XYZ(20, 20, 8), 0).Offset(2).STL("out.stl", 5.0)
}
```

<figure>
  <img src="../images/12-modifiers-02-offset.png" alt="A 20×20×8mm box offset by +2mm, every surface pushed outward.">
  <figcaption>A 20×20×8mm box offset by +2mm, every surface pushed outward.</figcaption>
</figure>

## Shrink / Grow: inset or expand

`Shrink(amount)` and `Grow(amount)` are `Offset` with the sign built in: `Shrink(d)` is `Offset(-d)` and `Grow(d)` is `Offset(d)`. Good for clearances, where the name says which way you mean.

<!-- src: tutorial/12-modifiers/03-shrink-grow/main.go -->
```go
// Modifiers: Shrink/Grow uniformly inset or expand all surfaces by a
// scalar. A common use is press-fit clearance: grow the negative tool
// or shrink the positive part.
//
// Shown here as a side-by-side preview: post on the left, cleared hole
// on the right.
package main

import "github.com/snowbldr/fluent-sdfx/solid"

func main() {
	solid.Cylinder(15, 5, 0).TranslateX(-8).
		Union(solid.Cylinder(20, 5, 0).Grow(0.15).TranslateX(8)).
		STL("out.stl", 6.0)
}
```

<figure>
  <img src="../images/12-modifiers-03-shrink-grow.png" alt="Left: a 5mm-radius post. Right: a hole grown by 0.15mm so the post fits with a clearance.">
  <figcaption>Left: a 5mm-radius post. Right: a hole grown by 0.15mm so the post fits with a clearance.</figcaption>
</figure>

> [!WARNING]
> All three are exact only where the field is an exact distance. On a `TwistExtrude`, `ScaleExtrude`, `Screw` or `SweepHelix` they move the surface by the wrong amount: offset the 2D profile before the sweep instead.

## Elongate: stretch along an axis

`Elongate(h)` turns a solid into a "prism plus rounded ends." `h` is a `v3.Vec`: it inserts a straight section of that length along each axis between the two halves of the SDF, with the original geometry as caps. Take a sphere, elongate it by `(10, 0, 0)`, get a pill.

<!-- src: tutorial/12-modifiers/04-elongate/main.go -->
```go
// Modifiers: Elongate stretches a solid along the given axes by inserting
// a flat-walled "extrusion" between the two halves of the SDF. Great for
// turning a cylinder into a rounded slot, or a sphere into a pill.
package main

import (
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func main() {
	solid.Sphere(6).Elongate(v3.XYZ(10, 0, 0)).STL("out.stl", 6.0)
}
```

<figure>
  <img src="../images/12-modifiers-04-elongate.png" alt="A 6mm sphere elongated 10mm along X, a pill / capsule.">
  <figcaption>A 6mm sphere elongated 10mm along X, a pill / capsule.</figcaption>
</figure>

Elongate works for any 3D solid, not just spheres: try elongating a cylinder, a cone, or a complex assembly. The result is the original shape with extruded "middle."

## Other modifiers

| Method | What it does |
|---|---|
| `Correct(factor)` | Scale the field down (a factor under 1) where a twist or a scale-extrude makes it overstate distance, which shows as holes in the render. The shape does not change. |
| `Voxel(cells, progress chan)` | Convert an arbitrary SDF into a voxel grid. Handy for booleans involving very expensive procedural SDFs. For slow 2D shapes (text, complex polygons) use `Shape.Cache()` before extruding. |

For per-axis transforms (rotate, scale, translate), see [Transforms](/transforms/). For combining modifiers across multiple instances of the same shape, see [Patterns](/patterns/).
