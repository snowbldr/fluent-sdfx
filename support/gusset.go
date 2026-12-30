package support

import (
	"math"

	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
)

// Gussets, after support-fins' web/gusset.js. Under an overhang that sticks
// out of an upright side high above the plate, every fin is a tall wall down
// to the plate, though the side is right there. A gusset stands off the side
// instead: a triangle square to it, tined to it up its inner edge, its top
// under the overhang and its underside climbing out steeply enough to print
// in air. support-fins marks its automatic gussets experimental: on one of
// its two test prints the side tines fused to the part.
const (
	gussetHigh    = 12.0 // mm above the plate an overhang must start before gussets are tried
	gussetSideLo  = 4.0  // mm under the overhang down to which the side must run
	gussetSideHi  = 1.5  // and up to within this of it
	gussetStrip   = 3.0  // mm of straight junction, at least, that takes a gusset
	gussetInset   = 2.0
	gussetAlone   = 4.95 // mm of junction, inside the insets, under which one gusset serves
	gussetDeg     = 50.0 // the underside's climb from level
	gussetReachLo = 3.0
	gussetReachHi = 40.0
	gussetEnd     = 2.0 // mm deep at the outer end, so the tip is no knife edge
	gussetShort   = 0.4 // mm the gusset stops short of the overhang's far edge
	gussetThick   = 1.0
	gussetBehind  = 0.8 // share of the inner edge the side must stand behind
	gussetTines   = 2.0 // mm apart, at most, up the inner edge
	gussetSnap    = 0.5 // mm above the plate under which the underside starts on it
)

// gussets tries a patch with gussets off the upright sides it sticks out
// of, where those sides run along the raster's axes. (The limit of reading
// sides off the raster: a side at an angle to both axes shows as a
// staircase of short junctions and gets none.)
func (base *finder) gussets(p patch, cells []cell, columns [][]span, nx int, h float64, xAt, yAt func(int) float64) ([]piece, []laid) {
	if p.zLo < base.bed+gussetHigh {
		return nil, nil
	}
	in := make(map[int]bool, len(p.cells))
	for _, k := range p.cells {
		in[k] = true
	}
	side := func(n int, z float64) bool {
		if n < 0 || n >= len(columns) || in[n] {
			return false
		}
		for _, s := range columns[n] {
			if s.lo <= z-gussetSideLo && s.hi >= z-gussetSideHi {
				return true
			}
		}
		return false
	}
	var out []piece
	var built []laid
	// Each way a side can face along the axes: the step to the cell behind,
	// and the step along the junction.
	for _, d := range [4][3]int{{-1, 1, 0}, {1, -1, 0}, {-nx, 0, 1}, {nx, 0, -1}} {
		back, dx, dy := d[0], float64(d[1]), float64(d[2])
		along := nx
		if dx == 0 {
			along = 1
		}
		seen := map[int]bool{}
		for _, k := range p.cells {
			if seen[k] || !side(k+back, cells[k].lo) || back == -1 && k%nx == 0 || back == 1 && k%nx == nx-1 {
				continue
			}
			var strip []int
			for c := k; in[c] && !seen[c] && side(c+back, cells[c].lo) && (along == nx || c/nx == k/nx); c += along {
				seen[c] = true
				strip = append(strip, c)
			}
			span := float64(len(strip)) * h
			if span < gussetStrip {
				continue
			}
			inset := math.Min(gussetInset, span/4)
			inner := span - 2*inset
			at := []float64{span / 2}
			if inner >= gussetAlone {
				n := int(math.Ceil(inner/base.o.Spacing)) + 1
				at = at[:0]
				for i := 0; i < n; i++ {
					at = append(at, inset+inner*float64(i)/float64(n-1))
				}
			}
			for _, t := range at {
				c := strip[min(len(strip)-1, int(t/h))]
				// The junction runs along +X or +Y from the strip's first cell.
				x, y := xAt(strip[0]%nx), yAt(strip[0]/nx)
				if along == 1 {
					x += t - h/2
				} else {
					y += t - h/2
				}
				if ps, l, ok := base.gusset(x, y, dx, dy, cells[c].lo, p); ok {
					out, built = append(out, ps...), append(built, l)
				}
			}
		}
	}
	return out, built
}

// gusset builds one gusset out of the side behind (x, y), heading (dx, dy),
// under the overhang at height rz.
func (base *finder) gusset(x, y, dx, dy, rz float64, p patch) ([]piece, laid, bool) {
	o := base.o
	var none laid
	// Where the side is, a little under the overhang.
	face := func(z float64) (float64, bool) {
		a, b := -2.0, 0.0
		if !base.inside(x+a*dx, y+a*dy, z) || base.inside(x, y, z) {
			return 0, false
		}
		for b-a > 0.002 {
			if m := (a + b) / 2; base.inside(x+m*dx, y+m*dy, z) {
				a = m
			} else {
				b = m
			}
		}
		return b, true
	}
	w, ok := face(rz - 1.0)
	if !ok {
		return nil, none, false
	}
	x, y = x+w*dx, y+w*dy // on the side's surface
	// How far the overhang sticks out.
	reach := 0.0
	for reach+0.25 <= gussetReachHi+1 {
		if z, ok := base.under(x+(reach+0.25)*dx, y+(reach+0.25)*dy, rz); !ok || z < p.zLo-levelJump || z > p.zHi+levelJump {
			break
		}
		reach += 0.25
	}
	if reach < gussetReachLo || reach > gussetReachHi {
		return nil, none, false
	}
	u1 := math.Max(gussetReachLo, reach-gussetShort)
	n := max(3, int(math.Ceil(u1-sideClear))+1)
	type st struct{ u, bot, top, surf float64 }
	sts := make([]st, n)
	for i := range sts {
		u := sideClear + (u1-sideClear)*float64(i)/float64(n-1)
		z, ok := base.under(x+u*dx, y+u*dy, rz)
		if !ok {
			return nil, none, false
		}
		sts[i] = st{u: u, top: z - o.Gap, surf: z}
	}
	end := sts[n-1].top - gussetEnd
	climb := math.Tan(gussetDeg * math.Pi / 180)
	half := gussetThick/2 + sideClear
	for i := range sts {
		s := &sts[i]
		s.bot = end - (u1-s.u)*climb
		if s.bot < base.bed+gussetSnap {
			s.bot = base.bed
		}
		if s.top-s.bot < o.LayerHeight {
			return nil, none, false
		}
		// Nothing of the part may be in the body, or beside it.
		for _, dv := range [3]float64{-half, 0, half} {
			for _, sp := range base.col(x+s.u*dx-dv*dy, y+s.u*dy+dv*dx) {
				if sp.lo < s.top && sp.hi > s.bot {
					return nil, none, false
				}
			}
		}
	}
	// The side must be there behind the inner edge: it is all that holds the
	// gusset up until the overhang prints over it.
	behind, total := 0, 0
	for z := sts[0].bot + 0.25; z < sts[0].top; z += 0.5 {
		total++
		if base.inside(x-0.5*dx, y-0.5*dy, z) {
			behind++
		}
	}
	if total == 0 || float64(behind) < gussetBehind*float64(total) || !base.inside(x-0.5*dx, y-0.5*dy, sts[0].bot+o.LayerHeight/2) {
		return nil, none, false
	}

	ang := math.Atan2(dy, dx)
	secs := make([]section, n)
	l := laid{tineLow: math.Inf(1)}
	for i, s := range sts {
		secs[i] = section{s.u, s.bot, s.u, s.top}
		l.pts = append(l.pts, [3]float64{x + s.u*dx, y + s.u*dy, s.top})
	}
	out := []piece{{o: v2.XY(x, y), ang: ang, half: gussetThick / 2, secs: secs}}

	// Tines up the inner edge: one in the gusset's first layer, one in its
	// last, and between them no more than gussetTines apart.
	layer := o.LayerHeight
	first := int(math.Ceil((sts[0].bot + 0.2 - base.bed) / layer))
	last := int(math.Floor((sts[0].top-0.2-base.bed)/layer)) - 1
	if last < first {
		return nil, none, false
	}
	gaps := max(1, int(math.Ceil(float64(last-first)*layer/gussetTines)))
	for i := 0; i <= gaps; i++ {
		bot := base.bed + float64(first+(last-first)*i/gaps)*layer
		a, oka := face(bot + 0.01)
		b, okb := face(bot + layer - 0.01)
		if !oka || !okb {
			continue
		}
		// From inside the gusset back to the side. face answers from the
		// side's surface as first found, so a and b are near zero.
		start := sideClear + tineOverlap
		out = append(out, piece{o: v2.XY(x+start*dx, y+start*dy), ang: ang + math.Pi, half: o.TineWidth / 2,
			secs: []section{{0, bot, 0, bot + layer}, {start - a + tineKiss, bot, start - b + tineKiss, bot + layer}}})
		l.tineLow = math.Min(l.tineLow, bot)
		if i == gaps {
			break
		}
	}
	return out, l, true
}

// volume is the plastic in a set of pieces, overlaps counted twice.
func volume(ps []piece) float64 {
	v := 0.0
	for _, p := range ps {
		for _, t := range p.tris() {
			v += t[0].Dot(t[1].Cross(t[2])) / 6
		}
	}
	return v
}
