# Surface and feature anchors

Find a point on a surface, or ask a boss for its axis, so later steps follow when the part changes.

> [!WARNING]
> `anchor` and `anchor/feature` are experimental. Names may still change between releases.

The anchors on the [positioning page](/positioning/) are points on a solid's bounding box. That is enough for boxes and plates. On a curved or tilted part the box is not where the surface is, and these two packages help.

## A point on a surface

<!-- src: tutorial/24-anchors/01-on-a-surface/main.go -->
```go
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
```

<figure>
  <img src="../images/24-anchors-01-on-a-surface.png" alt="A blended form with a small knob standing square on its curved side.">
  <figcaption>The knob stands square on the surface, wherever the ray meets it.</figcaption>
</figure>

| Call | Finds |
|---|---|
| `anchor.Ray(s, from, dir)` | The first place a ray crosses the surface. |
| `anchor.Toward(s, from, to)` | The same, aimed at a point. |
| `anchor.Nearest(s, near)` | The surface point nearest to `near`. |

Each returns a `Point` with `Pos`, `Normal` and `Offset(d)`: a point `d` along the normal, outside the material when positive and inside when negative. A ray that misses the solid panics, so a wrong aim shows up at once.

## The geometry a constructor knows

A cylinder knows its axis and its end faces. `feature.Cylinder` builds the same solid as `solid.Cylinder` and keeps that knowledge through moves, turns, mirrors and scales.

<!-- src: tutorial/24-anchors/02-features/main.go -->
```go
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
```

<figure>
  <img src="../images/24-anchors-02-features.png" alt="A plate with a tilted boss and a hole drilled along the boss's axis.">
  <figcaption>A hole along the axis of a tilted boss, with no trigonometry.</figcaption>
</figure>

`At(name)` returns a feature with `Pos`, `Dir` and, for a ring, `Radius`. `Names()` lists what a part has. Some examples:

| Constructor | Features |
|---|---|
| `feature.Box` | `CenterPoint`, `TopFace`, `BottomFace`, `LeftFace`, `RightFace`, `FrontFace`, `BackFace` |
| `feature.Cylinder`, `feature.Extrude` | `Axis`, `CenterPoint`, `TopFace`, `BottomFace` |
| `feature.Torus` | `Axis`, `CenterPoint`, `Ring` |
| `feature.Bolt` | `Axis`, `CenterPoint`, `TopFace`, `BottomFace`, `Seat` |
| `feature.BoltCircle3D` | `Axis`, `CenterPoint`, `Ring`, `Hole1`, `Hole2`, ... |

The full table is in the [history README](https://github.com/snowbldr/fluent-sdfx/blob/main/history/README.md#feature-anchors).

> [!NOTE]
> Names stay with the material: turn a box over and its `TopFace` faces down. After a boolean, a blend or a `Shell` the constructor no longer knows where the surface is, so a feature set has no methods for those. Use its `.Solid` from there on, and `anchor.Ray` to find a face again.
