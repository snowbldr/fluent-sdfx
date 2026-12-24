// Command support-stl adds fin supports to an STL that is already in its
// print orientation: the file's lowest point is the build plate and +Z is
// the layer direction.
//
//	go run ./tools/support-stl part.stl                    # writes part-fins.stl
//	go run ./tools/support-stl -o out.stl -spacing 8 part.stl
//	go run ./tools/support-stl -max-deg 55 -direction 90 -no-tines part.stl
//
// The part's triangles are written back untouched; the fins follow as a
// separate shell, which the slicer joins. A file that already has its fins
// gets no more. See support.FinOptions for what each setting means.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/snowbldr/fluent-sdfx/support"
)

func main() {
	var o support.FinOptions
	out := flag.String("o", "", "output path (default: the input with -fins before .stl)")
	cells := flag.Float64("cells", 8, "fin mesh density, cells per mm")
	flag.Float64Var(&o.MaxDeg, "max-deg", 0, "overhang allowed without a fin: 0 a vertical wall, 90 a flat ceiling (default 45)")
	flag.Float64Var(&o.BedTol, "bed-tol", 0, "height above the plate that needs no fin (default 0.5)")
	flag.Float64Var(&o.Spacing, "spacing", 0, "widest overhang left between fins (default 5)")
	flag.Float64Var(&o.Direction, "direction", 0, "way the fins run, degrees from +X (default 0)")
	flag.Float64Var(&o.Thickness, "thickness", 0, "fin wall thickness (default 0.8)")
	flag.Float64Var(&o.Gap, "gap", 0, "air between fin and part (default 0.2)")
	flag.Float64Var(&o.TineWidth, "tine-width", 0, "side of a tine (default 0.6)")
	flag.Float64Var(&o.TinePitch, "tine-pitch", 0, "distance between tines along a fin (default 5)")
	flag.Float64Var(&o.Foot, "foot", 0, "reach of the foot each side of a fin (default 1.6)")
	flag.Float64Var(&o.Resolution, "resolution", 0, "sampling step (default 0.5)")
	noTines := flag.Bool("no-tines", false, "leave the fins free of the part")
	noFoot := flag.Bool("no-foot", false, "leave the fins without a foot")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: support-stl [flags] part.stl")
		flag.PrintDefaults()
		os.Exit(2)
	}
	if *noTines {
		o.TinePitch = -1
	}
	if *noFoot {
		o.Foot = -1
	}
	in := flag.Arg(0)
	if *out == "" {
		*out = strings.TrimSuffix(in, ".stl") + "-fins.stl"
	}
	if err := support.STLFile(in, *out, *cells, o); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("wrote", *out)
}
