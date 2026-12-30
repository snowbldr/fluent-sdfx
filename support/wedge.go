package support

import (
	"math"

	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
)

// Wedges, after support-fins' web/fins/wedges.js. A broad face that leans
// without overhanging needs nothing under it to print, but a part standing
// on little else can peel off the plate or rock while it does. A wedge is a
// thick blade on the plate under such a face, running up its slope and tined
// to it, there for the grip.
const (
	wedgeLean      = 0.05 // a face's normal must point down at least this much (2.9 degrees off upright)
	wedgeAgree     = 35.0 // degrees a face's normal may turn across one wedge face
	wedgeFlat      = 1.2  // mm a wedge face may stray from its plane
	wedgeArea      = 500.0
	wedgeWidth     = 22.0
	wedgeInset     = 2.0 // mm the outermost wedges stand inside the face's sides
	wedgeMost      = 14
	wedgeThickness = 1.2
	wedgeHeight    = 2.0 // a wedge that never gets this tall is left out
	wedgeLowest    = 0.3 // mm above the plate below which the face is not followed
	wedgeFootHalf  = 3.0 // the foot's reach past the blade, each side and each end
	wedgeFootStep  = 0.25
	wedgeFootTrim  = 0.2
	wedgeNear      = 8.0 // mm round a face within which a tined fin already holds it
	wedgeGripZ     = 5.0 // a part with no tine this low still wants a wedge under a face that comes this low
	wedgeProbe     = 0.05

	// Wedges are 55 mm apart at the default fin spacing and follow it 11 mm
	// to the millimetre: support-fins' coverage slider, whose ends are fins
	// 12 and 6 apart with wedges 88 and 22 apart.
	wedgePitch      = 55.0
	wedgePitchPer   = 11.0
	wedgePitchLeast = 22.0
)

// laid is a fin already built, as the wedge and fill passes need to know it.
type laid struct {
	pts     [][3]float64 // its top line
	tineLow float64      // its lowest tine's height; +Inf without tines
	squat   bool
	run     finRun  // its stations
	f       *finder // the frame they are in
	wedge   bool
	fill    bool // laid by the fill pass
}

// lean is one raster cell under a face that leans without overhanging.
type lean struct {
	z          float64
	nx, ny, nz float64 // the face's outward normal
}

// wedges lays the wedges under every broad leaning face that no tined fin
// already holds.
func (base *finder) wedges(columns [][]span, nx, ny int, h float64, xAt, yAt func(int) float64, built []laid) []piece {
	o := base.o
	leans := make([]*lean, len(columns))
	limit := math.Sin((o.MaxDeg + angleTol) * math.Pi / 180)
	parallel(ny, func(j int) {
		for i := 0; i < nx; i++ {
			s := columns[j*nx+i]
			if len(s) == 0 || s[0].lo <= base.bed+wedgeLowest || -s[0].nz < wedgeLean || -s[0].nz > limit {
				continue
			}
			x, y, z := xAt(i), yAt(j), s[0].lo
			// The face's slope, read close by on the same face.
			fall := func(dx, dy float64) (float64, bool) {
				at := func(k float64) (float64, bool) {
					c := base.col(x+k*dx, y+k*dy)
					if len(c) == 0 || math.Abs(c[0].lo-z) > 40*wedgeProbe {
						return 0, false
					}
					return c[0].lo, true
				}
				p, okp := at(wedgeProbe)
				m, okm := at(-wedgeProbe)
				switch {
				case okp && okm:
					return (p - m) / (2 * wedgeProbe), true
				case okp:
					return (p - z) / wedgeProbe, true
				case okm:
					return (z - m) / wedgeProbe, true
				}
				return 0, false
			}
			gx, okx := fall(1, 0)
			gy, oky := fall(0, 1)
			if !okx || !oky || gx == 0 && gy == 0 {
				continue
			}
			n := math.Sqrt(gx*gx + gy*gy + 1)
			leans[j*nx+i] = &lean{z, gx / n, gy / n, -1 / n}
		}
	})

	agree := math.Cos(wedgeAgree * math.Pi / 180)
	seen := make([]bool, len(leans))
	var out []piece
	var stack []int
	for start, seed := range leans {
		if seed == nil || seen[start] {
			continue
		}
		sx, sy := xAt(start%nx), yAt(start/nx)
		seen[start] = true
		stack = append(stack[:0], start)
		var face []int
		for len(stack) > 0 {
			k := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			face = append(face, k)
			i, j := k%nx, k/nx
			for dj := -1; dj <= 1; dj++ {
				for di := -1; di <= 1; di++ {
					ni, nj := i+di, j+dj
					if ni < 0 || nj < 0 || ni >= nx || nj >= ny {
						continue
					}
					n := nj*nx + ni
					c := leans[n]
					if c == nil || seen[n] || c.nx*seed.nx+c.ny*seed.ny+c.nz*seed.nz < agree {
						continue
					}
					if math.Abs(seed.nx*(xAt(ni)-sx)+seed.ny*(yAt(nj)-sy)+seed.nz*(c.z-seed.z)) > wedgeFlat {
						continue
					}
					seen[n] = true
					stack = append(stack, n)
				}
			}
		}
		out = append(out, base.wedgeFace(face, leans, nx, h, xAt, yAt, built)...)
	}
	return out
}

// wedgeFace lays the wedges under one leaning face, if it is broad enough
// and not already held.
func (base *finder) wedgeFace(face []int, leans []*lean, nx int, h float64, xAt, yAt func(int) float64, built []laid) []piece {
	var area, mx, my, low float64
	low = math.Inf(1)
	for _, k := range face {
		c := leans[k]
		area += h * h / -c.nz
		mx, my = mx+c.nx, my+c.ny
		low = math.Min(low, c.z)
	}
	if area < wedgeArea || mx == 0 && my == 0 {
		return nil
	}
	// The blade runs up the slope, which in plan is the way the face's
	// normal points. u is along that, v across the face.
	ang := math.Atan2(my, mx)
	cos, sin := math.Cos(ang), math.Sin(ang)
	us := make([]float64, len(face))
	vs := make([]float64, len(face))
	v0, v1 := math.Inf(1), math.Inf(-1)
	x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for n, k := range face {
		x, y := xAt(k%nx), yAt(k/nx)
		us[n], vs[n] = x*cos+y*sin, -x*sin+y*cos
		v0, v1 = math.Min(v0, vs[n]-h/2), math.Max(v1, vs[n]+h/2)
		x0, x1, y0, y1 = math.Min(x0, x), math.Max(x1, x), math.Min(y0, y), math.Max(y1, y)
	}
	if v1-v0 < wedgeWidth {
		return nil
	}

	if wedgeHeld(built, base.bed, x0, x1, y0, y1, low) {
		return nil
	}

	lo, hi := v0+wedgeInset, v1-wedgeInset
	pitch := math.Max(wedgePitchLeast, wedgePitch+wedgePitchPer*(base.o.Spacing-defaultSpacing))
	m := min(wedgeMost, max(1, int(math.Round((hi-lo)/pitch))))
	var out []piece
	for i := 0; i < m; i++ {
		v := (lo + hi) / 2
		if m > 1 {
			v = lo + (hi-lo)*float64(i)/float64(m-1)
		}
		ua, ub := math.Inf(1), math.Inf(-1)
		for n := range us {
			if math.Abs(vs[n]-v) <= rowBand {
				ua, ub = math.Min(ua, us[n]-h/2), math.Max(ub, us[n]+h/2)
			}
		}
		if ub <= ua {
			continue
		}
		f := *base
		f.wedge = true
		f.o.Thickness = math.Max(wedgeThickness, f.o.Thickness)
		f.ang, f.cos, f.sin = ang, cos, sin
		f.zLo, f.zHi = math.Inf(-1), math.Inf(1)
		var along []float64
		for u := ua + h/2; u < ub; u += h {
			along = append(along, u)
		}
		// The longest stretch that gets tall enough is the wedge.
		var best finRun
		for _, r := range f.runsAlong(along, v, h) {
			tall := 0.0
			for _, b := range r.ribs {
				tall = math.Max(tall, b.top-f.bed)
			}
			if tall >= wedgeHeight && (len(best.ribs) == 0 || r.ribs[len(r.ribs)-1].u-r.ribs[0].u > best.ribs[len(best.ribs)-1].u-best.ribs[0].u) {
				best = r
			}
		}
		if len(best.ribs) >= 2 {
			out = append(out, f.pieces(best)...)
		}
	}
	return out
}

// wedgeFoot is the flange under a wedge: wide, and reaching past both ends.
// It stops where the part hangs lower than the flange and a gap over it,
// since a flange run on under a part's edge fuses with its first layers.
// What is kept is the longest clear stretch.
func (f *finder) wedgeFoot(r finRun, origin v2.Vec) []piece {
	half := f.o.Thickness/2 + wedgeFootHalf
	clear := func(u float64) bool {
		for dv := -half - f.o.Gap; dv <= half+f.o.Gap+1e-9; dv += wedgeFootStep {
			x, y := f.xy(u, r.v+dv)
			if s := f.col(x, y); len(s) > 0 && s[0].lo < f.bed+flangeHeight+f.o.Gap {
				return false
			}
		}
		return true
	}
	from, to := r.ribs[0].u-wedgeFootHalf, r.ribs[len(r.ribs)-1].u+wedgeFootHalf
	a, b, start, open := 0.0, 0.0, 0.0, false
	shut := func(end float64, trimmed bool) {
		if !open {
			return
		}
		open = false
		if trimmed {
			end -= wedgeFootTrim
		}
		if end-start > b-a {
			a, b = start, end
		}
	}
	for u := from; u <= to+1e-9; u += wedgeFootStep {
		switch ok := clear(u); {
		case ok && !open:
			start, open = u, true
			if u > from {
				start += wedgeFootTrim
			}
		case !ok:
			shut(u-wedgeFootStep, true)
		}
	}
	shut(to, false)
	if b-a < f.o.Thickness {
		return nil
	}
	return []piece{{o: origin, ang: f.ang, flat: true, z0: f.bed, z1: f.bed + flangeHeight,
		secs: []section{{a, -half, a, half}, {b, -half, b, half}}}}
}

// wedgeHeld reports whether the fins already built grip the part at a
// leaning face whose plan box is x0..x1, y0..y1 and whose lowest point is
// low. A tined fin of full height standing within wedgeNear of the face
// grips it. But a part gripped nowhere near the plate still gets its wedge
// under a face that comes down to it: that is where it peels.
func wedgeHeld(built []laid, bed, x0, x1, y0, y1, low float64) bool {
	held, gripLow := false, false
	for _, l := range built {
		if math.IsInf(l.tineLow, 1) {
			continue
		}
		gripLow = gripLow || l.tineLow <= bed+wedgeGripZ
		if l.squat {
			continue
		}
		for _, p := range l.pts {
			if p[2] >= bed+fullHeight && p[0] >= x0-wedgeNear && p[0] <= x1+wedgeNear && p[1] >= y0-wedgeNear && p[1] <= y1+wedgeNear {
				held = true
			}
		}
	}
	return held && (gripLow || low > bed+wedgeGripZ)
}
