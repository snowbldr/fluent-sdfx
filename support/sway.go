package support

import (
	"math"
	"sort"

	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
)

// Sway braces, after support-fins' web/sway.js. A tall slender part has
// nothing overhanging, but the nozzle's drag and each layer shrinking as it
// cools push its top about, and every movement shows as a layer line. A
// brace is a tall rib on the plate, edge-on to an upright side of the part
// and tined to it all the way up.
const (
	swayPartTall  = 30.0 // mm: a part shorter than this gets no braces
	swayFaceTall  = 30.0 // mm of upright side a brace needs
	swayTopShare  = 0.4  // the side must reach this share of the part's height
	swayRibLeast  = 20.0
	swayTopClear  = 1.0 // mm a brace stops under the top of its side
	swayLeanDeg   = 30.0
	swayTurnDeg   = 15.0 // degrees a side may be turned from the way a brace looks at it
	swayFlat      = 1.2  // mm a side may stray from its plane
	swayBearings  = 24
	swayApartDeg  = 60.0 // degrees apart, at least, that braced sides must face
	swayMost      = 4    // sides braced
	swayWidth     = 4.0  // mm of side, across, that a brace needs
	swayPer       = 100.0
	swayPerMost   = 4
	swayInset     = 10.0
	swayApart     = 50.0
	swayThick     = 1.2
	swayThickPer  = 0.004
	swayThickMost = 2.4
	swayReach     = 0.15 // depth at the plate, as a share of the brace's height
	swayDepthMin  = 8.0
	swayDepthMax  = 60.0
	swayTopDepth  = 4.0
	swayFoot      = 3.0
	swayTinePitch = 6.0
	swayTineSpan  = 1.5 // mm: the longest bridge a tine makes
	swayGripShare = 0.3 // of its tine rows a brace must land
	swayStilt     = 40.0
	swayStiltPart = 0.4
	swayClear     = 1.0 // mm of air between a brace and any other support
	swaySlice     = 2.0 // mm of height per sample of a side
	swayStrip     = 1.0 // mm across per sample of a side
)

var swayNudges = [7]float64{0, 3, -3, 6, -6, 10, -10}

// side is an upright stretch of the part as one strip of it is seen from
// one bearing: a line s = at + lean*z over heights lo to hi.
type side struct {
	lo, hi   float64
	at, lean float64
	ok       bool
}

// swayFace is a run of such strips: a side broad enough to brace.
type swayFace struct {
	bearing int
	u0      float64
	strips  []side
	score   float64
}

// sway stands the braces.
func (base *finder) sway(columns [][]span, nx int, h float64, xAt, yAt func(int) float64, hd *held) []piece {
	top := math.Inf(-1)
	for _, c := range columns {
		if len(c) > 0 {
			top = math.Max(top, c[len(c)-1].hi)
		}
	}
	if top-base.bed < swayPartTall {
		return nil
	}
	nz := int(math.Ceil((top - base.bed) / swaySlice))
	zOf := func(i int) float64 { return base.bed + (float64(i)+0.5)*swaySlice }
	lean, turn := math.Tan(swayLeanDeg*math.Pi/180), math.Tan(swayTurnDeg*math.Pi/180)

	var faces []swayFace
	for b := 0; b < swayBearings; b++ {
		ang := 2 * math.Pi * float64(b) / swayBearings
		cos, sin := math.Cos(ang), math.Sin(ang)
		// The part's front as seen from this bearing: for each strip across
		// and each slice of height, how far out it comes.
		u0, u1 := math.Inf(1), math.Inf(-1)
		for k, c := range columns {
			if len(c) > 0 {
				u := -xAt(k%nx)*sin + yAt(k/nx)*cos
				u0, u1 = math.Min(u0, u), math.Max(u1, u)
			}
		}
		nu := int((u1-u0)/swayStrip) + 1
		front := make([]float64, nu*nz)
		for i := range front {
			front[i] = math.Inf(-1)
		}
		for k, c := range columns {
			if len(c) == 0 {
				continue
			}
			x, y := xAt(k%nx), yAt(k/nx)
			s, ui := x*cos+y*sin+h/2, int((-x*sin+y*cos-u0)/swayStrip)
			for _, sp := range c {
				for zi := max(0, int((sp.lo-base.bed)/swaySlice)); zi < nz && zOf(zi) < sp.hi; zi++ {
					if zOf(zi) > sp.lo {
						front[ui*nz+zi] = math.Max(front[ui*nz+zi], s)
					}
				}
			}
		}
		strips := make([]side, nu)
		for ui := range strips {
			f := front[ui*nz : (ui+1)*nz]
			hi := nz - 1
			for hi >= 0 && math.IsInf(f[hi], -1) {
				hi--
			}
			lo := hi
			for lo > 0 && !math.IsInf(f[lo-1], -1) && math.Abs(f[lo-1]-f[lo]) <= swaySlice*lean+h {
				lo--
			}
			if hi < 0 || zOf(hi)-zOf(lo) < swayFaceTall-swaySlice || zOf(hi)+swaySlice/2 < base.bed+swayTopShare*(top-base.bed) {
				continue
			}
			// The line through it, and how far it strays.
			var sz, ss, szz, szs, n float64
			for zi := lo; zi <= hi; zi++ {
				z := zOf(zi)
				sz, ss, szz, szs, n = sz+z, ss+f[zi], szz+z*z, szs+z*f[zi], n+1
			}
			k := (n*szs - sz*ss) / (n*szz - sz*sz)
			at := (ss - k*sz) / n
			flat := true
			for zi := lo; zi <= hi; zi++ {
				flat = flat && math.Abs(f[zi]-at-k*zOf(zi)) <= swayFlat
			}
			strips[ui] = side{zOf(lo) - swaySlice/2, zOf(hi) + swaySlice/2, at, k, flat && math.Abs(k) <= lean}
		}
		// Sides that face this bearing: the front barely moves from strip to
		// strip.
		mid := func(s side) float64 { return s.at + s.lean*(s.lo+s.hi)/2 }
		facing := make([]bool, nu)
		for ui := 1; ui < nu-1; ui++ {
			a, c := strips[ui-1], strips[ui+1]
			facing[ui] = strips[ui].ok && a.ok && c.ok && math.Abs(mid(c)-mid(a)) <= 2*swayStrip*turn+h
		}
		for ui := 0; ui < nu; ui++ {
			if !facing[ui] {
				continue
			}
			end := ui
			for end+1 < nu && facing[end+1] {
				end++
			}
			if w := float64(end-ui+1) * swayStrip; w >= swayWidth {
				tall := 0.0
				for _, s := range strips[ui : end+1] {
					tall += (s.hi - math.Max(base.bed, s.lo)) / float64(end-ui+1)
				}
				faces = append(faces, swayFace{b, u0 + float64(ui)*swayStrip, strips[ui : end+1], w * tall})
			}
			ui = end
		}
	}
	sort.SliceStable(faces, func(i, j int) bool { return faces[i].score > faces[j].score })

	var out []piece
	var taken []float64    // the way each braced side faces
	var stood [][4]float64 // each brace's line on the plate
	for _, fc := range faces {
		if len(taken) == swayMost {
			break
		}
		// The bearing is only the nearest of swayBearings. Read the way the
		// side really faces off its middle strip, and stand the braces square
		// to that.
		facing, ok := base.facing(fc)
		if !ok {
			continue
		}
		apart := true
		for _, b := range taken {
			d := math.Abs(math.Mod(facing-b+3*math.Pi, 2*math.Pi) - math.Pi)
			apart = apart && d*180/math.Pi >= swayApartDeg-1e-6
		}
		if !apart {
			continue
		}
		// Where on the side: at its tallest, a brace to every swayPer of it.
		w := float64(len(fc.strips)) * swayStrip
		n := min(swayPerMost, max(1, int(math.Round(w/swayPer))))
		inset := int(math.Min(swayInset, w/4) / swayStrip)
		order := make([]int, 0, len(fc.strips))
		for i := inset; i < len(fc.strips)-inset; i++ {
			order = append(order, i)
		}
		centre := float64(len(fc.strips)-1) / 2
		sort.SliceStable(order, func(i, j int) bool {
			a, b := fc.strips[order[i]], fc.strips[order[j]]
			if a.hi != b.hi {
				return a.hi > b.hi
			}
			return math.Abs(float64(order[i])-centre) < math.Abs(float64(order[j])-centre)
		})
		var picked []int
		for _, i := range order {
			far := true
			for _, p := range picked {
				far = far && math.Abs(float64(i-p))*swayStrip >= math.Max(swayApart, w/float64(n+1))
			}
			if far && len(picked) < n {
				picked = append(picked, i)
			}
		}
		built := false
		for _, i := range picked {
			for _, nudge := range swayNudges {
				j := i + int(nudge/swayStrip)
				if j < 0 || j >= len(fc.strips) {
					continue
				}
				ang, u, sd := turned(fc, j, facing)
				if ps, foot, ok := base.brace(ang, u, sd, hd, stood); ok {
					out, stood, built = append(out, ps...), append(stood, foot), true
					break
				}
			}
		}
		if built {
			taken = append(taken, facing)
		}
	}
	return out
}

// brace builds one brace against a side at u across it, or reports that it
// does not fit there.
func (base *finder) brace(ang, u float64, sd side, hd *held, stood [][4]float64) ([]piece, [4]float64, bool) {
	var none [4]float64
	o := base.o
	cos, sin := math.Cos(ang), math.Sin(ang)
	xy := func(s, du float64) (float64, float64) { return s*cos - (u+du)*sin, s*sin + (u+du)*cos }
	// surface is how far out the part comes at height z, near the guess.
	surface := func(z, guess, half float64) (float64, bool) {
		in := func(s float64) bool {
			for _, du := range [3]float64{-half, 0, half} {
				if x, y := xy(s, du); base.inside(x, y, z) {
					return true
				}
			}
			return false
		}
		a, b := guess-1.0, guess+1.0
		if !in(a) || in(b) {
			return 0, false
		}
		for b-a > 0.005 {
			if m := (a + b) / 2; in(m) {
				a = m
			} else {
				b = m
			}
		}
		return b, true
	}

	tall := sd.hi - swayTopClear - base.bed
	for pass := 0; pass < 6; pass++ {
		if tall < swayRibLeast {
			return nil, none, false
		}
		th := math.Min(swayThickMost, swayThick+swayThickPer*tall)
		// The side as it really is, where the brace will stand against it.
		lo := math.Max(sd.lo, base.bed)
		var sz, ss, szz, szs, n float64
		type pt struct{ z, s float64 }
		var pts []pt
		for z := lo + swaySlice/2; z < base.bed+tall; z += swaySlice {
			if s, ok := surface(z, sd.at+sd.lean*z, th/2+0.5); ok {
				pts = append(pts, pt{z, s})
				sz, ss, szz, szs, n = sz+z, ss+s, szz+z*z, szs+z*s, n+1
			}
		}
		if n < 3 {
			return nil, none, false
		}
		lean := (n*szs - sz*ss) / (n*szz - sz*sz)
		if math.Abs(lean) > math.Tan(swayLeanDeg*math.Pi/180) {
			return nil, none, false
		}
		at := (ss - lean*sz) / n
		proud := 0.0
		for _, p := range pts {
			proud = math.Max(proud, p.s-at-lean*p.z)
		}
		in := func(z float64) float64 { return at + lean*z + proud + o.Gap }
		depth := math.Max(swayDepthMin, math.Min(swayDepthMax, swayReach*tall))
		outer := func(z float64) float64 {
			return in(z) + depth + (swayTopDepth-depth)*(z-base.bed)/tall
		}
		zTop := base.bed + tall

		// The part may not be in the brace's way anywhere: lower the brace
		// under the first thing it would run into.
		hit := math.Inf(1)
		sLo, sHi := math.Min(in(base.bed), in(zTop)), math.Max(outer(base.bed), outer(zTop))
		for s := sLo; s <= sHi+0.25; s += 0.5 {
			for _, du := range [3]float64{-th/2 - 0.3, 0, th/2 + 0.3} {
				x, y := xy(s, du)
				for _, sp := range base.col(x, y) {
					for z := math.Max(sp.lo, base.bed); z <= math.Min(sp.hi, zTop+0.3); z += 0.5 {
						if s >= in(z)-o.Gap+0.02 && s <= outer(math.Min(z, zTop))+0.1 {
							hit = math.Min(hit, z)
							break
						}
					}
				}
			}
		}
		if !math.IsInf(hit, 1) {
			tall = hit - swayTopClear - base.bed
			continue
		}

		// The foot stops a gap short of the part where the part comes low.
		footIn := in(base.bed)
		for s := in(base.bed); s <= outer(base.bed); s += 0.5 {
			for _, du := range [3]float64{-th/2 - swayFoot, 0, th/2 + swayFoot} {
				x, y := xy(s, du)
				if c := base.col(x, y); len(c) > 0 && c[0].lo < base.bed+flangeHeight+o.Gap {
					footIn = math.Max(footIn, s+0.5+o.Gap)
				}
			}
		}
		if footIn > outer(base.bed)-math.Min(4, depth/2) {
			return nil, none, false
		}
		footOut := outer(base.bed) + swayFoot
		// Nothing else may stand where it stands.
		ax, ay := xy(footIn, 0)
		bx, by := xy(footOut, 0)
		reach := th/2 + swayFoot + swayClear
		for s := footIn; s <= footOut; s += 1 {
			x, y := xy(s, 0)
			if hd.near(x, y, math.Min(reach, heldReach), func([3]float64) bool { return true }) {
				return nil, none, false
			}
		}
		for _, q := range stood {
			for s := footIn; s <= footOut; s += 1 {
				x, y := xy(s, 0)
				for k := 0.0; k <= 1; k += 0.05 {
					if math.Hypot(x-q[0]-k*(q[2]-q[0]), y-q[1]-k*(q[3]-q[1])) < 2*reach {
						return nil, none, false
					}
				}
			}
		}

		origin := v2.XY(-u*sin, u*cos)
		out := []piece{
			{o: origin, ang: ang, half: th / 2, secs: []section{{in(base.bed), base.bed, in(zTop), zTop}, {outer(base.bed), base.bed, outer(zTop), zTop}}},
			{o: origin, ang: ang, flat: true, z0: base.bed, z1: base.bed + flangeHeight,
				secs: []section{{footIn, -th/2 - swayFoot, footIn, th/2 + swayFoot}, {footOut, -th/2 - swayFoot, footOut, th/2 + swayFoot}}},
		}

		// Tines, evenly up the side: the sway is at the top.
		layer := o.LayerHeight
		from, to := math.Max(lo+0.5, base.bed+flangeHeight+0.5), math.Min(sd.hi, zTop)-0.5
		tines, first := 0, math.Inf(1)
		for z := from; z <= to; z += swayTinePitch {
			bot := base.bed + math.Round((z-base.bed)/layer)*layer
			if bot+layer > zTop {
				break
			}
			zm := bot + layer/2
			sb, okb := surface(bot+0.01, at+lean*zm, o.TineWidth/2)
			st, okt := surface(bot+layer-0.01, at+lean*zm, o.TineWidth/2)
			if !okb || !okt || in(zm)-math.Min(sb, st) > swayTineSpan {
				continue
			}
			// From inside the brace back to the part's surface.
			start := in(zm) + tineOverlap
			x, y := xy(start, 0)
			out = append(out, piece{o: v2.XY(x, y), ang: ang + math.Pi, half: o.TineWidth / 2,
				secs: []section{{0, bot, 0, bot + layer}, {start - sb + tineKiss, bot, start - st + tineKiss, bot + layer}}})
			tines, first = tines+1, math.Min(first, bot)
		}
		if tines < max(minGripTines, int(swayGripShare*(to-from)/swayTinePitch)) {
			return nil, none, false
		}
		// A brace that stands a long way before its first tine holds nothing
		// down there, and nothing holds it.
		if first-(base.bed+flangeHeight) > math.Min(swayStilt, swayStiltPart*tall) {
			return nil, none, false
		}
		return out, [4]float64{ax, ay, bx, by}, true
	}
	return nil, none, false
}

// facing reads the way a side faces, in radians from +X, from where its
// surface is either side of its middle strip.
func (base *finder) facing(fc swayFace) (float64, bool) {
	ang := 2 * math.Pi * float64(fc.bearing) / swayBearings
	cos, sin := math.Cos(ang), math.Sin(ang)
	j := len(fc.strips) / 2
	sd := fc.strips[j]
	u, z := fc.u0+(float64(j)+0.5)*swayStrip, (math.Max(sd.lo, base.bed)+sd.hi)/2
	at := func(du float64) (float64, bool) {
		in := func(s float64) bool { return base.inside(s*cos-(u+du)*sin, s*sin+(u+du)*cos, z) }
		a, b := sd.at+sd.lean*z-1.5, sd.at+sd.lean*z+1.5
		if !in(a) || in(b) {
			return 0, false
		}
		for b-a > 0.002 {
			if m := (a + b) / 2; in(m) {
				a = m
			} else {
				b = m
			}
		}
		return b, true
	}
	const d = 1.0
	p, okp := at(d)
	m, okm := at(-d)
	if !okp || !okm {
		return 0, false
	}
	return ang - math.Atan2(p-m, 2*d), true
}

// turned gives strip j of a side in the frame that looks straight at it.
func turned(fc swayFace, j int, facing float64) (ang, u float64, sd side) {
	old := 2 * math.Pi * float64(fc.bearing) / swayBearings
	sd = fc.strips[j]
	uOld, z := fc.u0+(float64(j)+0.5)*swayStrip, (sd.lo+sd.hi)/2
	sOld := sd.at + sd.lean*z
	x, y := sOld*math.Cos(old)-uOld*math.Sin(old), sOld*math.Sin(old)+uOld*math.Cos(old)
	cos, sin := math.Cos(facing), math.Sin(facing)
	sd.lean *= math.Cos(facing - old)
	sd.at = x*cos + y*sin - sd.lean*z
	return facing, -x*sin + y*cos, sd
}
