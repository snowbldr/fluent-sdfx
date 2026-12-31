# Print supports

Fins under the overhangs: thin upright walls a small gap off the part, tied to it by one-layer tines, so they snap off.

Printed parts are weakest between layers. Leaning a part over so its layers cross the load is often the best thing you can do for its strength, and it usually costs a pile of support. The `support` package makes that cheap: a fin is one or two extrusion widths of plastic per run.

The fin is Slant3D's. The rules for laying them follow the [support-fins](https://github.com/gittrahan/support-fins) project and its spec.

## A part leaning over

<!-- src: tutorial/22-supports/01-leaning-hook/main.go -->
```go
// Supports: a hook printed leaning over, so its layers cross the root of
// the hook instead of lining up with it, held up by fins.
package main

import (
	"github.com/snowbldr/fluent-sdfx/solid"
	"github.com/snowbldr/fluent-sdfx/support"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func main() {
	back := solid.Box(v3.XYZ(6, 24, 50), 1)
	arm := solid.Box(v3.XYZ(30, 24, 6), 1)
	lip := solid.Box(v3.XYZ(6, 24, 14), 1)

	hook := back.
		Union(arm.Translate(v3.XYZ(12, 0, 10))).
		Union(lip.Translate(v3.XYZ(24, 0, 14)))

	// Into the print frame first: lowest point on the plate, +Z the layer
	// direction.
	leaning := hook.RotateY(35).ZeroZ()

	// The part at 6 cells per mm, and its supports as separate exact shells.
	support.SaveSTL(leaning, "out.stl", 6, support.FinOptions{})
}
```

<figure>
  <img src="../images/22-supports-01-leaning-hook.png" alt="A hook leaning 35 degrees over, with thin fins standing under its overhangs.">
  <figcaption>A hook leaning 35° over, with the fins that hold it up.</figcaption>
</figure>

The part is supported exactly as it stands: its lowest point is the build plate and +Z is the layer direction. Rotate it into the print frame first, and finish with `ZeroZ()`.

## Which call to use

| Call | What it does |
|---|---|
| `support.SaveSTL(part, path, cellsPerMM, o)` | Writes the part and its supports to one STL, the supports as separate closed shells. |
| `support.SaveFinsSTL(part, path, o)` | Writes the supports alone, to load as a second object in the slicer. Returns false, and writes nothing, when the part needs none. |
| `support.STLFile(in, out, o)` | Adds supports to an STL you already have. The part's own triangles are kept as they are. Returns an error. |
| `support.Fins(part, o)` | The supports as a `*solid.Solid`, or nil when none are needed. |
| `support.WithFins(part, o)` | The part and its supports as one solid. |
| `support.MeshFins(tris, o)` | `Fins` for a closed triangle mesh. |

> [!TIP]
> To make a file, use `SaveSTL`, `SaveFinsSTL` or `STLFile`. They write the supports as exact triangles, so the gap and the one-layer tines come out right at any density. A solid from `Fins` or `WithFins` goes through the mesher like any other, and needs about 20 cells per mm to keep a 0.2 mm tine.

From the command line, on any STL that is already in its print orientation:

```bash
go run github.com/snowbldr/fluent-sdfx/tools/support-stl part.stl   # writes part-fins.stl
```

## What it lays

- Fins 0.6 mm thick, 9 mm apart, down the slope of a tilted face, along the shorter side of a level one, and as spokes under a dome.
- A 0.2 mm gap above every fin, and below it where it stands on the part.
- Tines on sloping faces: one layer tall, reaching sideways to the part. Under a level ceiling there are none, and the ceiling bridges onto the fins.
- A foot where a fin stands on the plate, and a pad round a part that touches the plate over less than 60 mm².
- A thick wedge under a broad face that leans without overhanging, where the part could peel or rock.

It leaves some overhangs alone because they bridge: anything under 10 mm², and the ceiling of a level hole up to about 6 mm across.

## Options

Every zero field takes its default.

| Field | Default | Meaning |
|---|---|---|
| `MaxDeg` | 45 | The overhang a face may have before it gets a fin: 0 is a vertical wall, 90 a flat ceiling. |
| `BedTol` | 0.5 | Overhangs this close to the plate get no fin. Negative turns it off. |
| `Spacing` | 9 | Distance between fins, which is the bridge the printer makes. |
| `Thickness` | 0.6 | Thickness of the fin's wall. |
| `Gap` | 0.2 | Air between a fin and the part. |
| `LayerHeight` | 0.2 | The print's layer height. A tine is exactly one layer tall. |
| `TineWidth` | 0.5 | Width of a tine. |
| `TinePitch` | 2 | Distance between tines near a fin's ends, twice that between. Negative means no tines. |
| `Foot` | 1.6 | The least a foot reaches out each side of a fin; it grows with height, up to 3. Negative means no feet. |
| `PadMargin` | 4 | How far the bed pad reaches past the contact. Negative means no pad. |
| `SwayBraces` | false | Tall ribs against the upright sides of a part 30 mm or taller, for a slender part that waves about as it grows. |
| `OnPlateOnly` | false | No support stands on the part. See below. |
| `Resolution` | 0.5 | The step at which the part is sampled. A smaller overhang can be missed. |

> [!IMPORTANT]
> Set `LayerHeight` to the layer height you will print at. A tine taller or shorter than one layer will not slice as the single bead it is meant to be.

## From the plate only

Without options, the ceiling of a pocket gets fins that stand on the pocket's floor, which leaves marks there and can be hard to reach. `OnPlateOnly` stands them on the plate instead. A fin leans in over the part, its underside no flatter than `MaxDeg`, and under a wide overhang it forks: one stand on the plate carries the fin lines on both sides of it, on branches that tilt sideways off it. Whatever no fin or branch can reach stays bare.

<!-- src: tutorial/22-supports/02-from-the-plate/main.go -->
```go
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
```

<figure>
  <img src="../images/22-supports-02-from-the-plate.png" alt="A wall with a pocket, and one fin that stands on the plate, leans into the pocket and forks to three lines.">
  <figcaption>One stand on the plate, leaning in and forking to three lines under the pocket's ceiling.</figcaption>
</figure>

> [!WARNING]
> Leaning fins and forks have not been printed yet. Their geometry is tested in code, but their lengths and angles are starting values. Print a small test before you trust one under a long print.

## Before you print

- Look at the sliced preview: each fin should be there from the plate up, and each tine should show as one short line in one layer.
- `validate.Overhangs` lists the faces that need support, in the same frame and with the same angle convention. See [Testing & validation](/testing-validation/).
- Turn off your slicer's own supports.
