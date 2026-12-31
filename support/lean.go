package support

import "math"

// Fins from the plate only. An overhang with part under it (the ceiling of a
// pocket in a wall) normally gets a fin that stands on the part below. With
// OnPlateOnly the fin stands on the plate beside the part instead and leans
// in over it: its underside climbs away from the plate no flatter than
// MaxDeg, the steepest overhang the print is trusted with, and stays clear
// of everything under it. What no such fin reaches is left bare.
//
// The lengths below are starting values: nothing built this way has been
// printed yet.
const (
	leanBase      = 4.0  // mm: the least a leaning fin stands on the plate
	leanBaseShare = 0.5  // and the least, as a share of how far it leans out
	leanStep      = 1e-3 // mm along the fin in which its underside steps up off the plate
)

// anchor is where a leaning fin leaves the plate: its underside is the line
// from height z0 at p, climbing rise per mm away from p.
type anchor struct {
	p, z0, rise float64
	base        []rib // what stands on the plate, and what leans over the part before the overhang; in order of u
	reach       int   // how many of the overhang's ribs, counted from p, it gets under
}

func (a *anchor) under(u float64) float64 { return a.z0 + math.Abs(u-a.p)*a.rise }

// fromPlate remakes a fin so that none of it stands on the part: the
// stretches that did are carried from the plate on either side, and split
// where neither side reaches.
func (f *finder) fromPlate(r finRun, h float64) []finRun {
	n := len(r.ribs)
	var out []finRun
	var seq []rib
	flush := func() {
		onPlate, red := false, false
		for _, b := range seq {
			onPlate, red = onPlate || b.onBed, red || b.red
		}
		if len(seq) > 1 && onPlate && red {
			out = append(out, finRun{v: r.v, ribs: seq})
		}
		seq = nil
	}
	for i := 0; i < n; {
		if r.ribs[i].onBed {
			seq = append(seq, r.ribs[i])
			i++
			continue
		}
		j := i
		for j < n && !r.ribs[j].onBed {
			j++
		}
		g := r.ribs[i:j]
		back := make([]rib, len(g))
		for k, b := range g {
			back[len(g)-1-k] = b
		}
		var low, high *anchor
		if i > 0 {
			low = f.anchorAt(r.ribs[i-1], g, 1, h)
		} else {
			low = f.reachOut(r.v, g, 1, h)
		}
		if j < n {
			high = f.anchorAt(r.ribs[j], back, -1, h)
		} else {
			high = f.reachOut(r.v, back, -1, h)
		}
		if low != nil {
			seq = append(seq, low.base...)
		}
		for k, b := range g {
			bot := math.Inf(1)
			if low != nil && k < low.reach {
				bot = low.under(b.u)
			}
			if high != nil && k >= len(g)-high.reach {
				bot = math.Min(bot, high.under(b.u))
			}
			if math.IsInf(bot, 1) {
				flush()
				continue
			}
			b.bot = bot
			seq = append(seq, b)
		}
		if high != nil {
			seq = append(seq, high.base...)
		}
		i = j
	}
	flush()
	return out
}

// lowest returns the anchor at p whose underside clears the given floors,
// each read at its edge nearer p, and how many of g's ribs it gets under
// with a wall still worth printing.
func (f *finder) lowest(p float64, floors [][2]float64, g []rib, h float64) *anchor {
	lean := math.Min(f.o.MaxDeg, 89) * math.Pi / 180
	a := &anchor{p: p, z0: f.bed, rise: 1 / math.Tan(lean)}
	// Measured square to the underside the part is sideClear away.
	clear := sideClear / math.Sin(lean)
	for _, b := range g {
		floors = append(floors, [2]float64{b.u, b.bot - f.o.Gap})
	}
	for _, s := range floors {
		d := math.Max(0, math.Abs(s[0]-p)-h/2)
		a.z0 = math.Max(a.z0, s[1]+clear-d*a.rise)
	}
	for _, b := range g {
		if b.top-a.under(b.u) < squatHeight {
			break
		}
		a.reach++
	}
	if a.reach == 0 {
		return nil
	}
	return a
}

// step is the rib just past p where the underside has stepped up from the
// plate to the start of its climb.
func (a *anchor) step(from rib, dir float64, bed float64) []rib {
	if a.z0 <= bed+edgeTol {
		return nil
	}
	from.u, from.bot, from.onBed, from.red = a.p+dir*leanStep, a.z0, false, false
	return []rib{from}
}

// anchorAt leans a fin out from where it already stands on the plate, at
// the rib next to g. g is in order away from that rib; dir is the way that
// order runs along u.
func (f *finder) anchorAt(next rib, g []rib, dir, h float64) *anchor {
	a := f.lowest(next.u, nil, g, h)
	if a != nil {
		a.base = a.step(next, dir, f.bed)
	}
	return a
}

// reachOut looks past the end of a fin that stands on the part for open
// plate to stand on instead: out from g's first rib, against dir, over
// whatever of the part is in the way, as long as that leaves room under the
// fin's top. g is in order away from that end.
func (f *finder) reachOut(v float64, g []rib, dir, h float64) *anchor {
	near := g[0]
	flank := f.o.Thickness/2 + sideClear
	// What is at u under the fin's top: the part's highest point there, and
	// how high the fin may stand under anything above.
	probe := func(u float64) (floor, top float64) {
		floor, top = f.bed, near.top
		for _, dv := range [3]float64{-flank, 0, flank} {
			x, y := f.xy(u, v+dv)
			for _, s := range f.col(x, y) {
				if s.lo < near.top {
					floor = math.Max(floor, s.hi)
				} else {
					top = math.Min(top, s.lo-f.o.Gap)
				}
			}
		}
		return floor, top
	}
	free := func(u float64) bool {
		floor, _ := probe(u)
		return floor <= f.bed+edgeTol
	}
	mk := func(u, top float64, onBed bool) rib {
		return rib{u: u, bot: f.bed, top: top, surf: near.surf, onBed: onBed}
	}

	// Out over the part to the first open plate. Further than the fin is
	// tall it could not lean back in at any angle worth having.
	var over []rib
	var floors [][2]float64
	last, open, found := near.u, 0.0, false
	for m := 1; float64(m)*h <= near.top-f.bed+h; m++ {
		u := near.u - dir*float64(m)*h
		floor, top := probe(u)
		if floor <= f.bed+edgeTol {
			open, found = u, true
			break
		}
		if floor > near.top-squatHeight {
			return nil // the part closes the way out
		}
		over, floors, last = append(over, mk(u, top, false)), append(floors, [2]float64{u, floor}), u
	}
	if !found {
		return nil
	}
	for i := 0; i < 8; i++ {
		if m := (last + open) / 2; free(m) {
			open = m
		} else {
			last = m
		}
	}
	p := open - dir*sideClear

	a := f.lowest(p, floors, g, h)
	if a == nil {
		return nil
	}
	// The plate it stands on: free all the way, at least leanBase of it.
	want := math.Max(leanBase, leanBaseShare*math.Abs(g[a.reach-1].u-p))
	var stand []rib
	for d := 0.0; ; d = math.Min(d+h, want) {
		u := p - dir*d
		floor, top := probe(u)
		if floor > f.bed+edgeTol || top-f.bed < squatHeight {
			break
		}
		stand = append(stand, mk(u, top, true))
		if d >= want {
			break
		}
	}
	if len(stand) < 2 || math.Abs(stand[len(stand)-1].u-p) < leanBase-1e-9 {
		return nil
	}
	for i := range over {
		over[i].bot = a.under(over[i].u)
		if over[i].top-over[i].bot < squatHeight {
			return nil
		}
	}

	// In order of u: the far end of the stand, in to p, the step, then over
	// the part toward the overhang.
	lean := append(a.step(stand[0], dir, f.bed), flip(over)...)
	if dir > 0 {
		a.base = append(flip(stand), lean...)
	} else {
		a.base = append(flip(lean), stand...)
	}
	return a
}

func flip(ribs []rib) []rib {
	out := make([]rib, len(ribs))
	for i, b := range ribs {
		out[len(ribs)-1-i] = b
	}
	return out
}
