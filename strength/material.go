// Package strength estimates how a printed part gives and where it is weak:
// a hand calculation for snap clips, and a stress and flex solver for any
// solid with something holding it and something pushing on it.
//
// Read it for where, how much more, and which of two shapes is better. It is
// not a promise that a part will hold. The numbers take the part as printed
// solid, at room temperature, loaded once and slowly; sparse infill, a poor
// layer bond, heat, a knock or a long steady load all make the real part
// weaker, and none of them is in here.
package strength

// Material is what a printed material takes before it gives, along its layers
// and across them (pulling one layer off the next, which is where prints
// break). Stresses are in MPa, which is N/mm², strains are fractions.
type Material struct {
	Name          string
	Stiffness     float64 // Young's modulus along the layers, MPa
	Strength      float64 // tensile strength along the layers, MPa
	LayerStrength float64 // tensile strength across the layers, MPa
	// Strain is how far a clip may be stretched at its root in one joining,
	// along the layers and across them.
	Strain      float64
	LayerStrain float64
}

// The materials. Stiffness and strengths are from makers' data sheets of
// printed specimens (ISO 527, 100% infill, X-Y and Z):
//
//	PLA, PETG  Polymaker PolyLite, sheets V5.4
//	ABS        Polymaker PolyLite, sheet V5.6
//	ASA        Polymaker, sheet V6.0
//	Nylon      Polymaker PolyMide CoPA, sheet V5.5, dry; wet it has under half
//	           the strength and a quarter of the stiffness
//	TPU95      UltiMaker TPU 95A, sheet V2.01, strength at break
//	Resin      Formlabs Tough 2000 V2, sheet Rev 01, post-cured; the sheet has
//	           no figures by direction, so both are the same here
//
// Another brand of the same plastic can differ by a third, and TPU by more.
//
// Strain along the layers follows Bayer's snap-fit guide: 70% of the yield
// strain for one joining of a plastic without glass. Yield strain is measured
// for PLA and PETG (Prusament sheets, 2.9% and 5.1%) and for the resin (4.5%).
// Where no sheet gives it, strength over stiffness stands in for it, which is
// never above the real one. Across the layers the plastics break before they
// yield, and half the elongation at break is used, the guide's rule for
// brittle ones, though never more than along them; for TPU a tenth of it, a
// judgement.
var (
	PLA   = Material{"PLA", 3427, 52.3, 40.5, 0.020, 0.009}
	PETG  = Material{"PETG", 2117, 50.8, 42.8, 0.036, 0.016}
	ABS   = Material{"ABS", 2247, 33.4, 29.7, 0.010, 0.010}
	ASA   = Material{"ASA", 2379, 43.8, 32, 0.013, 0.008}
	Nylon = Material{"Nylon", 2703, 78, 45.8, 0.020, 0.0065}
	TPU95 = Material{"TPU 95A", 67, 23.7, 6.4, 0.25, 0.08}
	Resin = Material{"Tough resin", 1800, 40.4, 40.4, 0.031, 0.031}
)

// Materials is all of them, the usual ones first.
var Materials = []Material{PLA, PETG, ABS, ASA, Nylon, TPU95, Resin}
