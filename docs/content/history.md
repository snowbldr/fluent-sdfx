# Parts as data

A part as a list of steps in YAML or JSON, which a program, an agent or a person can edit.

> [!WARNING]
> `history` is experimental. The file format and the names may still change between releases.

Go code is a good way to write a part and an awkward thing for another program to change. A history is the same part as a list of steps, each one a fluent-sdfx function or method. The library runs it, keeps what did not change, and says what went wrong at which step.

<!-- src: tutorial/25-history/01-stand/main.go -->
```go
// History: a part as a list of steps in YAML, evaluated and saved.
package main

import (
	"fmt"

	"github.com/snowbldr/fluent-sdfx/history"
)

const stand = `
params:
  height: 20
  hole: 2
steps:
  - name: plate
    op: solid.Box
    args: {size: [40, 30, 6], round: 1}
  - name: boss
    op: solid.Cylinder
    args: {height: $height, radius: 6, round: 0}
    then:
      - {op: BottomAt, args: [0]}
  - name: body
    op: Union
    on: plate
    args: [boss]
  - name: bore
    op: solid.Cylinder
    args: {height: 100, radius: $hole, round: 0}
  - name: stand
    op: Cut
    on: body
    args: [bore]
`

func main() {
	h, err := history.Parse([]byte(stand))
	if err != nil {
		panic(err)
	}
	res := history.NewRuntime(history.Options{}).Eval(h)
	for _, s := range res.Steps {
		fmt.Println(s.Name, s.Status, s.Error)
	}
	if err := res.Err(); err != nil {
		panic(err)
	}
	res.Solid().STL("out.stl", 5.0)
}
```

<figure>
  <img src="../images/25-history-01-stand.png" alt="A rounded plate with an upright boss and a hole through both.">
  <figcaption>Five steps and two parameters.</figcaption>
</figure>

## Steps

| Key | Meaning |
|---|---|
| `name` | What later steps call this one. |
| `op` | A function (`solid.Sphere`, `sculpt.Pull`) or a method on the input (`Shell`, `Union`). |
| `on` | The input. Without it, a method works on the previous step. |
| `args` | By name (`{radius: 12}`) or by position (`[12]`). `$height` reads a parameter, and a step's name gives its result. |
| `then` | More methods on the result, in order. |
| `mirror` | `x`, `y` or `z`: run the step again, mirrored. |
| `off` | `true` skips the step. |
| `anchor` | Instead of `op`: a named [point on a surface](/anchors/). |

A step made by a constructor also offers its features: `boss.Axis` or `plate.TopFace` works wherever a direction or a point is wanted.

## When a step fails

`Eval` never fails as a whole. Every step has a status: `ok`, `error` with a message that usually names the fix, `blocked` when something it needs failed, or `off`. The steps that could run did, and `Result.Bodies` holds what they made.

## Command line

In a clone of the repo:

```bash
go run ./tools/history check   part.yaml               # every step's status, as JSON
go run ./tools/history build   part.yaml -o part.stl   # or part.3mf
go run ./tools/history export  part.yaml -o part.go    # the Go that builds the same part
go run ./tools/history anchors part.yaml               # every anchor a new step could use
go run ./tools/history palette                         # every op, with its parameters
```

A program that adds its own part functions with `history.Register` gets the same commands from `history/cli.Run`.

## Material and colour

`material: PETG` at the top of the file says what the part is meant to be printed in. It changes no geometry; `check` answers with design advice for that plastic. `Paint` and `PaintIn` give single steps a colour or a plastic of their own, and a 3MF from `build` keeps them.

## More

The [history README](https://github.com/snowbldr/fluent-sdfx/blob/main/history/README.md) covers the Go API for editing a history, caching, keeping grids on disk and how comments survive a save. Worked files are in [history/testdata](https://github.com/snowbldr/fluent-sdfx/tree/main/history/testdata).
