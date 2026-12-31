package strength

import (
	"fmt"
	"math"
	"testing"
)

const (
	// clipRepeat is the share of the one-time strain left for a clip that is
	// opened again and again (Bayer, "Snap-Fit Joints for Plastics", table 2).
	clipRepeat = 0.6
	// Past clipFar of its own length an arm no longer bends the way the
	// formula says: it reads the deflection 10% off at 0.3 of the length.
	clipFar = 0.3
	// Under clipStubby times its thickness an arm bends the wall it stands on
	// as much as itself. The formula then reads the strain too high, so a
	// clip that passes is still fine (BASF, "Improving Snap-Fit Design").
	clipStubby = 10
)

// Clip is a springy arm fixed at its root and bent at its tip: a snap hook, a
// battery door tab, a flexure.
type Clip struct {
	Length   float64 // root to where the hook touches, mm
	Thick    float64 // at the root, in the direction it bends, mm
	TipThick float64 // at the tip; zero means the same as the root
	Width    float64 // across, mm; only the force needs it
	Bend     float64 // how far the tip moves to let the hook past, mm
	// Upright is an arm that stands up from the print bed, so that bending it
	// pulls its layers apart. An arm printed lying on its side is not.
	Upright bool
	// Repeated is a clip that is opened again and again, not joined once.
	Repeated bool
}

// ClipReport is what a clip takes.
type ClipReport struct {
	Strain  float64 // stretch at the worst point of the arm, a fraction
	Limit   float64 // what the material allows there
	Use     float64 // Strain over Limit: over 1 it is likely to snap or stay bent
	Force   float64 // N at the tip to bend it that far; zero without a Width
	MaxBend float64 // the furthest the tip can go within the limit, mm
	Note    string  // why the numbers are rough, when they are
}

// String renders the report as one test-log line.
func (r ClipReport) String() string {
	s := fmt.Sprintf("clip: strain %.2f%% of %.2f%% allowed (%.0f%%), bends up to %.2f mm", r.Strain*100, r.Limit*100, r.Use*100, r.MaxBend)
	if r.Force > 0 {
		s += fmt.Sprintf(", %.1f N at the tip", r.Force)
	}
	if r.Note != "" {
		s += "; " + r.Note
	}
	return s
}

// Check works out the strain in the arm by beam theory. A sharp inside corner
// at the root concentrates it further, which is not in here: give the root a
// radius of half the thickness.
func (c Clip) Check(m Material) (ClipReport, error) {
	if c.TipThick == 0 {
		c.TipThick = c.Thick
	}
	if !(c.Length > 0 && c.Thick > 0 && c.TipThick > 0 && c.Bend >= 0 && c.Width >= 0) {
		return ClipReport{}, fmt.Errorf("strength: a clip needs a length and a thickness, got %+v", c)
	}
	// For a force F at the tip the arm at x carries the moment F(L-x) on a
	// section w t³/12, so it curves by 12 F (L-x) / (E w t³), stretches its
	// skin by half its thickness times that, and moves the tip by (L-x) times
	// that. With F/(E w) = 1, summed by the midpoint rule:
	const n = 2000
	dx := c.Length / n
	thick := func(x float64) float64 { return c.Thick + (c.TipThick-c.Thick)*x/c.Length }
	bend, skin := 0.0, 6*c.Length/(c.Thick*c.Thick)
	for i := 0; i < n; i++ {
		x := (float64(i) + 0.5) * dx
		t, arm := thick(x), c.Length-x
		curve := 12 * arm / (t * t * t)
		bend += curve * arm * dx
		skin = math.Max(skin, curve*t/2)
	}
	r := ClipReport{Strain: skin / bend * c.Bend, Limit: m.Strain}
	if c.Upright {
		r.Limit = m.LayerStrain
	}
	if c.Repeated {
		r.Limit *= clipRepeat
	}
	r.Use = r.Strain / r.Limit
	r.MaxBend = r.Limit * bend / skin
	r.Force = c.Bend / bend * m.Stiffness * c.Width
	switch {
	case c.Bend > clipFar*c.Length:
		r.Note = "it bends far for its length, so the numbers are rough"
	case c.Length < clipStubby*c.Thick:
		r.Note = "a short stiff arm also flexes the wall behind it, so the real strain is lower"
	}
	return r, nil
}

// RequireClip fails the test if the clip is stretched past maxUse of what the
// material allows. 1 is the limit itself; 0.7 leaves room for a real printer.
func RequireClip(t testing.TB, c Clip, m Material, maxUse float64) {
	t.Helper()
	r, err := c.Check(m)
	if err != nil {
		t.Errorf("%v", err)
		return
	}
	t.Logf("%s in %s (want <= %.0f%%)", r, m.Name, maxUse*100)
	if r.Use > maxUse {
		t.Errorf("the clip uses %.0f%% of what %s allows, want <= %.0f%%: make the arm longer or thinner, or bend it less (%.2f mm is the most it takes)",
			r.Use*100, m.Name, maxUse*100, r.MaxBend)
	}
}
