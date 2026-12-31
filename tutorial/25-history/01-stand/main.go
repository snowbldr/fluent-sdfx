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
