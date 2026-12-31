package strength

import (
	"fmt"
	"math"
	"strings"
)

// Named finds a material by name, however it is spelled: "PLA", "tpu",
// "TPU-95A". ok is false when there are no figures for it, which is also
// the answer for a TPU of another hardness: it is another material.
func Named(name string) (m Material, ok bool) {
	plain := func(s string) string {
		return strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.ToLower(s))
	}
	want := plain(name)
	for _, m := range Materials {
		have := plain(m.Name)
		if want == have || len(want) >= 3 && (strings.HasPrefix(have, want) || strings.HasSuffix(have, want)) {
			return m, true
		}
	}
	return Material{}, false
}

// Advice is what designing for the material changes, against the same part
// in PLA: one line each, worked out from its figures, and for TPU what makers
// and printers of it say. It is a place to start, not a specification.
func (m Material) Advice() []string {
	var out []string
	add := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	if soft := PLA.Stiffness / m.Stiffness; soft >= 1.4 {
		add("%.2g times as flexible as PLA: a wall or arm needs %.2g times the thickness to bend as little.", soft, math.Cbrt(soft))
	}
	if weak := m.LayerStrength / m.Strength; weak < 0.7 {
		add("Between the layers it has %.0f%% of its strength along them: lay the part so the load runs along the layers.", 100*weak)
	}
	switch {
	case m.Strain >= 5*PLA.Strain:
		add("A snap arm may stretch %.0f%% at its root, against %.0f%% for PLA, but pushes back with %.2g times less force for the same bend: a clip that holds in PLA lets go in this. Hold with a stretch fit, a deep undercut or a screw through a rigid part.", 100*m.Strain, 100*PLA.Strain, PLA.Stiffness/m.Stiffness)
	case m.Strain < 0.75*PLA.Strain:
		add("A snap arm may stretch only %.2g%% at its root, against %.2g%% for PLA: make it longer or thinner, or hook less deep.", 100*m.Strain, 100*PLA.Strain)
	}
	if upright := m.LayerStrain / m.Strain; upright < 0.75 {
		add("A snap arm printed standing up takes %.0f%% of the bend of one printed lying down.", 100*upright)
	}
	switch m.Name {
	case TPU95.Name:
		add("Shape it to print without supports: they bond to it and leave a rough face. Bambu's sheet for TPU 95A gives about 70 degrees of overhang and 20 mm of bridge as a design reference.")
		add("No maker gives a clearance for parts that move in each other: print a coupon with the real gap first.")
	case Nylon.Name:
		add("The figures are for dry nylon. Wet it has under half the strength and a quarter of the stiffness.")
	}
	return out
}
