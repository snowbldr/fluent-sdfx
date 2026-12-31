# Sculpting

Pull a surface, fill a void, smooth every edge: the verbs of a sculpting app, on fluent-sdfx solids.

> [!WARNING]
> `sculpt` is experimental. Names and file formats may still change between releases.

Some parts have no bore or flange to name. For a figure or an ornament you want to pull the nose out, soften a ridge, fill a gap or drop a bit that floats. The `sculpt` package has those as functions.

## A pulled figure

<!-- src: tutorial/23-sculpt/01-figure/main.go -->
```go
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
```

<figure>
  <img src="../images/23-sculpt-01-figure.png" alt="A figure of two blended balls with a pulled nose, cut in half to show an even wall.">
  <figcaption>Two blended balls with a nose pulled from the face, cut open to show the wall.</figcaption>
</figure>

`Pull(s, at, by, radius)` grabs the surface at `at` and drags it by `by`. That point lands exactly, the surface within `radius` follows with a smooth falloff, and nothing farther away moves. A pull longer than 0.65 of the radius would fold the surface through itself, so it panics. Use [an anchor](/anchors/) to find the point.

## Redistance before you measure

> [!IMPORTANT]
> A pull leaves the surface right and the distances wrong. So do a twist and a smooth blend. `Shell`, `Offset`, smooth blends and clearance checks read distances, so call `Redistance` first.

In the package's own test, a 1.6 mm shell on a raw pulled figure comes out 3.6 mm thick through the nose. After `Redistance` it measures 1.60.

## Grid verbs

`Sample(s, cells)` turns a solid into a grid with that many cells along its longest side. The verbs below work on the grid, and `Solid()` turns it back.

| Verb | What it does |
|---|---|
| `Redistance()` | Recomputes every sample as the true distance to the surface. |
| `Fill(seed)` | Turns the enclosed air around `seed` into material. Panics if that air is open to the outside; `Enclosed(seed)` asks first. |
| `Components()` | The separate bodies, largest first, with volume and bounds. |
| `Keep(seed)` | Keeps only the body that contains `seed`. |
| `Smooth(r)` | Rounds every edge and fills every crease at radius `r`. Anything thinner than `2r` disappears. |
| `Save(path, compress)` / `LoadGrid(path)` | The grid on disk and back, bit for bit. |

A grid loses anything smaller than a cell, so choose `cells` for the smallest feature you want to keep.

## Try it in a browser

`make sculpt`, in a clone of the repo, opens a test page on port 7175 where dragging the surface makes a pull. Every pull is a step in `sculpt.yaml`, a [history](/history/) you can edit by hand.
