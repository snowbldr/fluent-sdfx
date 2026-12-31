# history: a part as data, run by reflection (experimental)

A history is a list of steps in YAML or JSON. Each step is one fluent-sdfx
function or method. The runtime evaluates it by reflection, caches every
step, reports a status per step, and exports the same part as Go. This is
the runtime from Phase 3 of `meta/sculpt-cad-build-plan.md`; a UI or an
agent edits the file, and the library does the rest.

```yaml
params:
  headR: 8
  wall: 1.6
steps:
  - name: body
    op: solid.Sphere
    args: {radius: 12}
  - name: head
    op: solid.Sphere
    args: {radius: $headR}
    then:
      - {op: Translate, args: {v: [0, 0, 14]}}
  - name: figure
    op: solid.SmoothUnion
    args:
      min: {op: solid.RoundMin, args: {k: 3}}
      solids: [body, head]
  - name: NoseTip
    anchor:
      on: figure
      ray: {from: [0, -40, 14], dir: [0, 1, 0]}
  - name: nose
    op: sculpt.Pull
    args: {at: NoseTip, by: [0, -4, 0], radius: 7}
    by: agent
    from: chat/123
  - name: hollow
    op: Shell
    args: {thickness: $wall}
```

`testdata/` has more: `figure.yaml` (anchors, a mirrored step, a grid),
`ornament.yaml` (a fill seeded by an anchor), `cluster.yaml` (keep and
smooth), `kitchen.yaml` (every way of writing args).

## Steps

| Key | Meaning |
|---|---|
| `name` | What later steps call it. Letters, digits and `_`, unique. Optional. |
| `op` | A function (`solid.Sphere`, `sculpt.Pull`, a registered `my.Bracket`) or a method on the input (`Translate`, `Shell`, `Union`). |
| `on` | The input: the step a method is called on, or the first argument of a function. Omitted, it is the previous step, for a method, and for a function whose first parameter is a solid that `args` does not give. |
| `args` | By name, a map (`{radius: 12}`), or by position, a list (`[12]`). |
| `then` | Methods called on the result in order: `[{op: TranslateZ, args: [14]}]`. |
| `mirror` | `x`, `y` or `z`: run the step again on its own result with every vector argument mirrored. One step pulls both cheeks. |
| `off` | `true` skips the step. Steps that used it get its input, as if it had never been there. |
| `by` | Who made it: `user` (the default) or `agent`. |
| `from` | An opaque reference to what made it (`chat/123`). Stored and returned exactly, never read. |
| `anchor` | Instead of `op`: this step is a named point on a surface (below). |

## Material and color

`material: TPU 95A` at the top of the file, beside `params`, is the plastic
the part is meant for. It changes no geometry. `check` answers with what
designing for it changes (`advice`), and asks for it when it is missing,
because it decides walls, clips, clearances and supports: ask before the
first step.

`Paint` and `PaintIn` say what single steps are made of:

```yaml
material: PLA
steps:
  - name: handle
    op: solid.Cylinder
    args: {height: 60, radius: 10, round: 2}
    then:
      - {op: Paint, args: {name: skin, color: "#2040E0"}}
  - name: band
    op: solid.Cylinder
    args: {height: 12, radius: 30, round: 0}
  - name: grip
    op: PaintIn
    on: handle
    args: {region: band, material: {name: grip, color: "#E02020", plastic: TPU 95A}, fade: 2}
```

A material has a `name`, a `color` (`#RRGGBB`) and a `plastic`, any of them
alone too, and may be a param (`$skin`). It goes with the part through every
later step: a union keeps each part's own, a cut and an intersection keep that
of the part being cut, and a smooth blend mixes over its width. A slicer has
no mixes, so in a mesh the border is where the shares are equal.

`history build part.yaml -o part.3mf` writes one file with every triangle's
material; `-o part.stl -split` writes an STL for each. Unpainted parts are
`material` in the 3MF.

## Values in args

- A number, a bool, a string (where the parameter is a string).
- `[x, y, z]` for a `v3.Vec`, `[x, y]` for a `v2.Vec`; a list for a slice
  or a variadic parameter.
- `$name`: a param.
- `body`: another step's value. `head.Top`: a member of it, a method with
  no arguments or a field (`head.Top`, `NoseTip.Normal`), or a feature its
  constructor knows (`boss.Axis`, below). A body anchor goes where a point
  is wanted as its point.
- `{op: solid.RoundMin, args: {k: 3}}`: an inline call, for blends and
  other values that are not steps.
- `{anchor: {...}}`: an inline anchor; its surface defaults to the step's
  input.
- A map for a struct parameter. A function whose only parameter is a struct
  (`obj.Bolt`, or a registered `func(p Params)`) takes the fields straight
  in `args`.

Conversions: an anchor or a body anchor where a point is wanted gives its
point; a grid where a solid is wanted gives its `Solid()`, and a method a
grid does not have (Shell, Translate) is called on its solid.

## Anchors

A point found on a surface every time the history runs, so a later step
lands on the face even after an earlier dimension changes.

```yaml
- name: NoseTip
  anchor:
    on: figure                                   # default: the previous step
    ray: {from: [0, -40, 14], dir: [0, 1, 0]}    # or toward: [x, y, z]
- name: VoidSeed
  anchor: {on: bauble, nearest: [0, 0, 0], offset: 2}
```

`ray` is the first crossing of the surface along the ray. `nearest` is the
nearest surface point. `offset` moves the point along the normal: positive
out of the material, negative into it, so a fill seed 2 mm into a void is
the nearest inner wall point offset by 2. The value has `Pos` and `Normal`;
using the step where a point is wanted gives `Pos`. A ray that misses is
the anchor step's error, and the steps that use it are blocked. The same
finding is available in Go as package `anchor`.

## Feature anchors

The geometry a step's constructor knows, by name: `boss.Axis`,
`plate.TopFace`, `circle.Hole3`, `ring.Ring`. A box anchor (`plate.Top`) is
a point on the box round whatever the solid has become; a feature is the
face or the axis itself, and it turns and moves with the solid.

```yaml
- name: boss
  op: solid.Cylinder
  args: {height: $h, radius: 5, round: 0}
  then:
    - {op: RotateY, args: [30]}
    - {op: Translate, args: [plate.TopFace]}
- name: bore                 # down the boss's own axis, whatever h and the angle are
  op: solid.Cylinder
  args: {height: 40, radius: 1.5, round: 0}
  then:
    - {op: RotateToVector, args: {from: [0, 0, 1], to: boss.Axis}}
    - {op: Translate, args: [boss.TopFace]}
```

What a feature gives depends on where it is written:

- where a point is wanted, its position;
- where a direction is wanted (a parameter named `axis`, `dir`,
  `direction`, `directions`, `normal` or `up`, a ray's `dir`,
  `RotateToVector`'s `from` and `to`, `Orient`'s `base`), its direction: an
  axis's line, a face's outward normal, a ring's axis. A plain point
  (`CenterPoint`) has none, and that is an error;
- where a body anchor is wanted, the solid held at that point:
  `{op: On, on: pin.BottomFace, args: [plate.TopFace]}`;
- `.Pos`, `.Dir` and, for a ring, `.Radius` give one of them outright:
  `radius: ring.Ring.Radius`.

A member the solid already has (`head.Top`, `head.Center`) always wins, and
no feature has such a name.

Features follow the solid through:

- every translate, rotate, mirror and scale, `Transform`, `Center`,
  `ZeroZ`, `CenterAt`, `TopAt` and the like, in `then`, in later steps and
  through a step's `mirror`. Names stay with the material: turn a box over
  and `TopFace` faces down. Under an uneven scale a face's normal stays
  square to the face; a ring that turns into an ellipse is lost, the other
  features are not;
- placements: `OnTopOf`, `On`, `Above`, `Inside`, `At` and their relatives,
  with `Solid` after them. The solid placed is the one the method is called
  on. The `Attach` family moves its argument instead, and loses features;
- a step that is off, which passes its input's features on.

Everything else loses them: booleans, blends, copies, `Shell`, `Offset`,
`Grow`, sculpting and grids. The error names the call that lost them and
says what to use: a body anchor, a surface anchor (a ray finds the face
again on any solid), or the feature on an earlier step that still has it.

`Axis` is the line a part is built round, `CenterPoint` the middle of the
part as constructed, and a face the centre of the plane the part ends in on
that side, even where a hole opens there. For an extruded profile that
centre is the profile's origin.

| Constructors | Features |
|---|---|
| `solid.Box`, `obj.Panel3D`, `obj.EuroRackPanel3D`, `obj.GridfinityBase`, `obj.GridfinityBody` | `CenterPoint`, `TopFace`, `BottomFace`, `LeftFace`, `RightFace`, `FrontFace`, `BackFace` (of a panel, the plate's) |
| `obj.PipeConnector3D`, `obj.StdPipeConnector3D` | `CenterPoint`, and the mouth of each arm there is: `TopFace`, `BottomFace`, `LeftFace`, `RightFace`, `FrontFace`, `BackFace` |
| `solid.PyramidFrustum`, `obj.TruncRectPyramid3D` | `Axis`, `CenterPoint`, `TopFace`, `BottomFace`, and the slopes at half height: `LeftFace`, `RightFace`, `FrontFace`, `BackFace` |
| `obj.DroneMotorArmSocket` | `Axis` (the arm's), `CenterPoint`, `TopFace`, `BottomFace`, `LeftFace`, `RightFace`, `FrontFace`, `BackFace` |
| `solid.Cylinder`, `solid.Extrude`, `solid.ExtrudeRounded`, `solid.TwistExtrude`, `solid.ScaleExtrude`, `solid.ScaleTwistExtrude`, `solid.Loft`, `solid.Screw`, `Through` | `Axis`, `CenterPoint`, `TopFace`, `BottomFace` |
| `obj.ThreadedCylinder`, `obj.ChamferedHole3D`, `obj.CounterSunkHole3D`, `obj.KeyedHole3D`, `obj.PanelHole3D`, `obj.CircleGrille3D`, `obj.DrainCover`, `obj.Keyway3D`, `obj.Knurl3D`, `obj.KnurledHead3D`, `obj.Pipe3D`, `obj.StdPipe3D`, `obj.Standoff3D`, `obj.Washer3D` | `Axis`, `CenterPoint`, `TopFace`, `BottomFace` |
| `solid.Cone` | `Axis`, `CenterPoint`, `TopFace`, `BottomFace`, and `Tip` instead of the face where a radius is 0 |
| `solid.Capsule` | `Axis`, `CenterPoint`, `TopEnd`, `BottomEnd` |
| `solid.Sphere` | `CenterPoint` |
| `solid.Torus` | `Axis`, `CenterPoint`, `Ring` (the circle down the middle of the tube) |
| `solid.Revolve`, `solid.RevolveAngle` | `Axis` |
| `solid.SweepHelix` | `Axis`, `CenterPoint` |
| `obj.Bolt`, `obj.CounterBoredHole3D` | `Axis`, `CenterPoint`, `TopFace`, `BottomFace`, `Seat` (under the head; the shoulder in the bore) |
| `obj.Nut`, `obj.Hex3D`, `obj.HexHead3D` | `Axis`, `CenterPoint`, `TopFace`, `BottomFace`, `Flat1`, `Flat2`, `Flat3`, `Flat4`, `Flat5`, `Flat6` (not on a knurled nut) |
| `obj.BoltCircle3D` | `Axis`, `CenterPoint`, `Ring` (through the hole centres), `HoleN`: `Hole1` on +X and on counter clockwise |
| `obj.Display` | `PostN` for the supports; `Axis`, `CenterPoint`, `HoleN` for the cutouts |
| `obj.Servo3D` | `Axis` and `ShaftEnd` of the shaft, `TopFace`, `BottomFace`, `HoleN` |
| `obj.Angle3D` | `Axis`, `CenterPoint`, `TopFace`, `BottomFace` on the outer corner, `FrontFace`, `LeftFace` |
| `obj.Spring3D` | `Axis` (it works along X), `CenterPoint`, `TopFace`, `BottomFace`, `LeftFace`, `RightFace` |
| `obj.DroneMotorArm` | `Axis` (the motor's), `CenterPoint`, `TopFace`, `BottomFace`, `ArmEnd` |
| `obj.Arrow3D`, `obj.DirectedArrow3D` | `Axis`, `CenterPoint`, `HeadEnd`, `TailEnd` |
| `obj.Axes3D` | `CenterPoint`, `XAxis`, `YAxis`, `ZAxis` |

The methods on a shape (`Extrude`, `Revolve`, `LoftTo` and the rest) give
what their functions give, and `Solid` on a box (`body.Bounds`) what
`solid.Box` gives. A gyroid, a mesh, `solid.New`, `solid.Wrap` and
registered functions have none. The same sets are in Go as package
`anchor/feature`, which the Go export calls.

## Statuses

`Runtime.Eval` never fails as a whole. Each `StepResult` has `status`:

- `ok`;
- `error`, with a message that says what went wrong and usually how to fix
  it ("keep the pull under 4.55 mm (0.65 × radius) or widen the radius",
  "has no parameter radious; did you mean radius?");
- `blocked`: something it needs failed, is off with nothing to pass on, or
  does not exist ("needs step body, which does not exist");
- `off`.

The steps that could be evaluated were, and `Result.Bodies` is what shows:
every solid that no evaluated step went on to use. Deleting the body of a
figure blocks the blend and everything after it, and the head still shows.

## Go API

| Call | What it does |
|---|---|
| `Load`, `Parse`, `(*History).Save`, `Marshal` | Read and write; unknown keys are an error; comments are kept. |
| `Insert`, `Set`, `Remove`, `Move`, `SetOff`, `Index`, `Clone` | Edits; one that would leave the history invalid changes nothing. |
| `NewRuntime(Options)`, `(*Runtime).Eval` | Evaluate with a cache. `Options.BakeEvery` samples the form onto a grid after that many pulls in a chain; `Options.CacheDir` keeps grids between runs. Two runtimes are two caches (preview and final). |
| `(*Runtime).Preview`, `CacheStats` | Evaluate without writing to the cache directory; what the cache directory did. |
| `Result.Steps`, `Bodies`, `Solid`, `SolidOf`, `Value`, `Err` | Outcomes and geometry. A `StepResult` marshals to JSON for an agent. |
| `Result.Pick(from, dir)` | The nearest body hit by a ray, against the field, not a mesh. |
| `Result.Anchors()` | Every anchor a new step could use: anchor steps with normals, and for every named solid its box anchors and its features, with `feature` (point, face, axis or ring), `dir` and `radius`. |
| `Palette()` | Every op with its doc, parameters, types, the features its result can have and a widget hint (point, offset, direction, size, length, angle, count, blend, step, struct). |
| `Register(name, fn, doc, params...)` | Make a Go function an op. |
| `ExportGo(h, ExportOptions)` | The Go program that builds the same part; provenance is a comment above its step. |

The command line is `go run ./tools/history check|build|export|palette|anchors`.
A program that registers its own functions gets the same commands from
`history/cli.Run`.

## What is cached, and what a bake is

A step's cache key is its definition (without `name`, `by`, `from`, `off`),
the keys of every step it uses and the values of the params it reads.
Changing a step recomputes it and what follows; changing only its
provenance recomputes nothing. With `BakeEvery`, a chain of that many
pulls is sampled onto a grid (not redistanced, so the field keeps its
values) and later steps read the grid. The surface moves by a fraction of
a cell; the Go export has no bakes.

## Grids on disk

`Options.CacheDir` names a directory where bakes and the results of grid
steps (`sculpt.Sample`, `Fill`, `Keep`, `Smooth`, `Redistance`) are kept,
so a later run loads them instead of computing them. It is off unless set.
`tools/sculptui` sets it to `fluent-sdfx/sculptui` in the user's cache
directory (`-cache` changes that, `-cache ""` turns it off).

```go
rt := history.NewRuntime(history.Options{BakeEvery: 8, CacheDir: dir})
res := rt.Eval(h)          // StepResult.FromDisk says which grids were loaded
st := rt.CacheStats()      // loads, saves, files removed, errors and the last one
```

- A file is used only when its key matches in full: the format version,
  the step's cache key (its definition, its inputs, its params), the bake
  settings, and a hash of the running executable. The executable holds this
  library, sdfx and every registered function, so any change to the code
  makes new keys and an old grid is never met again. If the program file
  cannot be read, or was rebuilt while the program runs, the cache turns
  itself off and `CacheStats` says so.
- Files are written whole, by renaming a finished temporary file, so
  processes can share a directory. Each carries SHA-256 checksums. A file
  that is cut short, damaged, or under the wrong name is counted as an
  error, its grid is computed, and a good file replaces it. No problem with
  the directory fails an evaluation.
- `Options.CacheBytes` is what the directory may hold, 1 GiB unless set
  (a bake at 128 cells is about 10 MB). After each save the files unused
  for longest are removed until it fits; that is also how the grids of old
  versions go. Only the cache's own files are ever touched, and the
  directory can be deleted at any time.
- `(*Runtime).Preview` evaluates like `Eval`, and reads the directory, but
  writes nothing to it: for a drag, where every mouse move is a new form.
- As with the cache in memory, a registered function must depend on
  nothing but its arguments. One that reads a file will not notice, across
  runs either, that the file changed.

A single grid can be saved in Go with `(*sculpt.Grid).Save` and read back
bit for bit with `sculpt.LoadGrid`.

## Comments

`Load` then `Save` keeps every `#` comment: above a step or key, at the end
of a line, inside args, anchors and params, and at the end of the file. A
comment belongs to a step, key or list item and lives as that does.

- `Insert`, `Remove`, `Move`, `SetOff`, `Clone`: the comments of a step,
  those above it included, move, stay, are copied and go with it.
- `Set`: the comments of the step it replaces stay, on the step and on the
  keys it still has. So an edit that came through JSON, as in sculptui,
  loses none but those on what it removed.
- In a list, a comment follows the value it was on, or its place when the
  list is as long as before.
- Whose is it? At the end of a line, the last thing that starts on that
  line and is not closed yet: in `args: {radius: 12} # big` it is `args`. On
  its own line, the next step or key; indented deeper than the next one,
  the end of the block it is in; at the left edge after everything, the end
  of the file.
- The block at the very top is `History.Header`. A blank line ends it.

They are no part of the data: cache keys, results and JSON do not have
them. A save still writes the file in its own layout (params sorted, small
maps on one line), and then a comment may move a little: a list or map
with a comment inside gets a line per entry, a comment behind a step written
as `- {op: ...}` goes above it, as does one on a key that is not written
back (`off: false`), and blank lines are kept only between comments.

## Not yet

- Bakes in the Go export: it writes the exact calls, so a long sculpt
  chain runs as slowly there as it does unbaked.
