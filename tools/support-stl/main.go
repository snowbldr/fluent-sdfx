// Command support-stl adds fin supports to an STL that is already in its
// print orientation: the file's lowest point is the build plate and +Z is
// the layer direction.
//
//	go run ./tools/support-stl part.stl                    # writes part-fins.stl
//	go run ./tools/support-stl -o out.stl -spacing 12 part.stl
//	go run ./tools/support-stl -max-deg 55 -layer 0.16 -no-pad part.stl
//
// The part's triangles are written back untouched; the supports follow as
// separate closed shells, which the slicer joins. A file that already has
// its supports gets no more. Set -layer to the layer height you will print
// at: a tine is exactly one layer. See support.FinOptions for the rest.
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
	flag.Float64Var(&o.MaxDeg, "max-deg", 0, "overhang allowed without a fin: 0 a vertical wall, 90 a flat ceiling (default 45)")
	flag.Float64Var(&o.BedTol, "bed-tol", 0, "height above the plate that needs no fin (default 0.5)")
	flag.Float64Var(&o.Spacing, "spacing", 0, "distance between fins under a wide overhang (default 9)")
	flag.Float64Var(&o.Thickness, "thickness", 0, "fin wall thickness (default 0.6)")
	flag.Float64Var(&o.Gap, "gap", 0, "air between fin and part (default 0.2)")
	flag.Float64Var(&o.LayerHeight, "layer", 0, "the print's layer height, which is a tine's height (default 0.2)")
	flag.Float64Var(&o.TineWidth, "tine-width", 0, "width of a tine (default 0.5)")
	flag.Float64Var(&o.TinePitch, "tine-pitch", 0, "distance between tines near a fin's ends, twice that between (default 2)")
	flag.Float64Var(&o.Foot, "foot", 0, "least reach of the foot each side of a fin (default 1.6)")
	flag.Float64Var(&o.PadMargin, "pad-margin", 0, "reach of the bed pad past a small contact with the plate (default 4)")
	flag.Float64Var(&o.Resolution, "resolution", 0, "sampling step (default 0.5)")
	noTines := flag.Bool("no-tines", false, "leave the fins free of the part")
	noFoot := flag.Bool("no-foot", false, "leave the fins without a foot")
	noPad := flag.Bool("no-pad", false, "leave out the bed pad")
	flag.BoolVar(&o.SwayBraces, "sway-braces", false, "stand tined ribs against the upright sides of a part 30 mm or taller")
	flag.BoolVar(&o.Gussets, "gussets", false, "try triangles hung off an upright side under a high overhang, in place of fins down to the plate (experimental)")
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
	if *noPad {
		o.PadMargin = -1
	}
	in := flag.Arg(0)
	if *out == "" {
		*out = strings.TrimSuffix(in, ".stl") + "-fins.stl"
	}
	if err := support.STLFile(in, *out, o); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("wrote", *out)
}
