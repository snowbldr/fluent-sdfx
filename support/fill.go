package support

import (
	"math"
	"sort"

	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
)

// Held overhang, band fins, the fill pass and ribs, after support-fins'
// web/fins/coverage.js, traced.js, fill.js and web/prop/brace.js.
const (
	heldReach = 6.0  // mm in plan a fin's top holds the overhang round it: half the widest bridge
	heldAbove = 0.05 // mm a fin's top may stand above the face it holds
	heldBelow = 2.1  // mm below: their 1.5 under the contact, and the most our standoff adds

	bandHalf  = 5.0  // mm: a patch no wider than twice this, and long, is a band
	ringHalf  = 10.0 // mm: the same for a patch that closes round a hole
	bandLong  = 12.0 // mm2 of patch per mm of half-width before it is long
	ringHole  = 20.0 // mm2 enclosed before a patch counts as a ring
	bandBin   = 2.0  // mm of band per point of its middle line
	bandStray = 0.6  // mm a stretch of the middle line may bow and still take one straight fin
	bandPiece = 30.0 // mm: the longest run of fins along a band before a break, so it pulls out in pieces
	bandBreak = 1.5  // mm of that break
	ringShare = 0.75 // of a ring's length that gets fins: a closed ring of them cannot be pulled out
	bandHeld  = 0.5  // share of a band its fins must hold, or rows are tried instead

	fillShare    = 0.5  // share of a patch left bare at which the fill pass takes it on
	fillLeast    = 10.0 // mm2 bare before it does
	fillWays     = 12   // directions tried for a fill fin
	fillBridge   = 8.0  // mm gap in the bare overhang along a line at which it is cut
	fillAxisBias = 0.97 // a line off the plate's axes must serve this much more
	fillBest     = 3    // directions kept
	fillShort    = 2.5  // mm: the shortest line tried
	fillLength   = 2.0  // mm: the shortest fill fin kept
	fillGain     = 0.5  // mm2 a fill fin must newly hold
	fillWalls    = 40   // fill fins in all: a guard, not a budget
	fillPerPatch = 12

	ribThick    = 1.0
	ribAspect   = 6.0   // a fin taller than this times its length is slim
	ribRise     = 0.5   // of the fin's height a slim fin's ribs reach
	ribTall     = 100.0 // mm: a fin taller than this gets ribs whatever its length
	ribSlim     = 50.0  // mm: and one taller than this if it is slim
	ribTallRise = 0.85
	ribEvery    = 30.0 // mm of fin per pair of ribs
	ribLeast    = 1.5  // mm: the shortest reach worth building
	ribUnderTip = 2.5  // mm a rib stops under the fin's top
	ribStep     = 0.25
)

// held answers what the fins laid so far hold.
type held struct {
	cells map[[2]int][][3]float64
}

func (hd *held) add(pts [][3]float64) {
	if hd.cells == nil {
		hd.cells = map[[2]int][][3]float64{}
	}
	for _, p := range pts {
		k := [2]int{int(math.Floor(p[0] / heldReach)), int(math.Floor(p[1] / heldReach))}
		hd.cells[k] = append(hd.cells[k], p)
	}
}

// near calls fn for every laid point within r in plan of (x, y), until fn
// returns true, and reports whether it did. r may not exceed heldReach.
func (hd *held) near(x, y, r float64, fn func(p [3]float64) bool) bool {
	i, j := int(math.Floor(x/heldReach)), int(math.Floor(y/heldReach))
	for dj := -1; dj <= 1; dj++ {
		for di := -1; di <= 1; di++ {
			for _, p := range hd.cells[[2]int{i + di, j + dj}] {
				if (p[0]-x)*(p[0]-x)+(p[1]-y)*(p[1]-y) <= r*r && fn(p) {
					return true
				}
			}
		}
	}
	return false
}

// holds reports whether a fin's top stands close enough under the face at
// (x, y, z) that the printer bridges to it.
func (hd *held) holds(x, y, z float64) bool {
	return hd.near(x, y, heldReach, func(p [3]float64) bool { return p[2] <= z+heldAbove && p[2] >= z-heldBelow })
}

func heldOf(ls []laid) *held {
	hd := &held{}
	for _, l := range ls {
		hd.add(l.pts)
	}
	return hd
}

// share is how much of a patch the given fins hold.
func share(p patch, nx int, xAt, yAt func(int) float64, hd *held) float64 {
	n := 0
	for _, k := range p.cells {
		if hd.holds(xAt(k%nx), yAt(k/nx), p.face[k].lo) {
			n++
		}
	}
	return float64(n) / float64(len(p.cells))
}

// band returns the middle line of a patch that is a narrow strip or a ring,
// as points bandBin apart, or nil for a patch broad enough to take rows.
func band(p patch, nx int, h float64, xAt, yAt func(int) float64) (mid [][2]float64, past float64) {
	in := make(map[int]int, len(p.cells)) // cell to its depth from the patch's edge, in cells
	for _, k := range p.cells {
		in[k] = 0
	}
	next := func(k int, fn func(n int)) {
		if k%nx > 0 {
			fn(k - 1)
		}
		if k%nx < nx-1 {
			fn(k + 1)
		}
		fn(k - nx)
		fn(k + nx)
	}
	var front []int
	for _, k := range p.cells {
		edge := k%nx == 0 || k%nx == nx-1 // the raster's own border is the part's
		next(k, func(n int) {
			if _, ok := in[n]; !ok {
				edge = true
			}
		})
		if edge {
			in[k] = 1
			front = append(front, k)
		}
	}
	deep := 1
	for len(front) > 0 {
		var after []int
		for _, k := range front {
			next(k, func(n int) {
				if d, ok := in[n]; ok && d == 0 {
					in[n] = in[k] + 1
					deep = max(deep, in[n])
					after = append(after, n)
				}
			})
		}
		front = after
	}
	half := float64(deep) * h
	area := float64(len(p.cells)) * h * h
	if half > ringHalf || area <= bandLong*half {
		return nil, 0
	}

	// A ring: empty cells the patch closes round.
	i0, i1, j0, j1 := math.MaxInt, -1, math.MaxInt, -1
	for _, k := range p.cells {
		i0, i1, j0, j1 = min(i0, k%nx), max(i1, k%nx), min(j0, k/nx), max(j1, k/nx)
	}
	w, t := i1-i0+3, j1-j0+3
	open := make([]bool, w*t)
	at := func(i, j int) int { return (j-j0+1)*w + i - i0 + 1 }
	stack := []int{0}
	open[0] = true
	for len(stack) > 0 {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		ci, cj := c%w, c/w
		for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			ni, nj := ci+d[0], cj+d[1]
			if ni < 0 || nj < 0 || ni >= w || nj >= t || open[nj*w+ni] {
				continue
			}
			if _, ok := in[(nj+j0-1)*nx+ni+i0-1]; ok && ni > 0 && nj > 0 && ni < w-1 && nj < t-1 {
				continue
			}
			open[nj*w+ni] = true
			stack = append(stack, nj*w+ni)
		}
	}
	enclosed := 0
	for j := j0; j <= j1; j++ {
		for i := i0; i <= i1; i++ {
			if _, ok := in[j*nx+i]; !ok && !open[at(i, j)] {
				enclosed++
			}
		}
	}
	ring := float64(enclosed)*h*h > ringHole
	if half > bandHalf && !ring {
		return nil, 0
	}

	var line [][2]float64
	if ring {
		// Round the hole: the middle of the patch in each slice of angle about
		// the hole's own middle.
		var cx, cy float64
		for j := j0; j <= j1; j++ {
			for i := i0; i <= i1; i++ {
				if _, ok := in[j*nx+i]; !ok && !open[at(i, j)] {
					cx, cy = cx+xAt(i)/float64(enclosed), cy+yAt(j)/float64(enclosed)
				}
			}
		}
		radius := 0.0
		for _, k := range p.cells {
			radius += math.Hypot(xAt(k%nx)-cx, yAt(k/nx)-cy) / float64(len(p.cells))
		}
		n := max(8, int(math.Round(2*math.Pi*radius/bandBin)))
		bins := make([][3]float64, n)
		for _, k := range p.cells {
			x, y := xAt(k%nx), yAt(k/nx)
			b := int((math.Atan2(y-cy, x-cx)+math.Pi)/(2*math.Pi)*float64(n)) % n
			bins[b] = [3]float64{bins[b][0] + x, bins[b][1] + y, bins[b][2] + 1}
		}
		for _, b := range bins[:int(math.Round(ringShare*float64(n)))] {
			if b[2] == 0 {
				return nil, 0 // the patch does not go all the way round the hole's middle
			}
			line = append(line, [2]float64{b[0] / b[2], b[1] / b[2]})
		}
		return line, 0
	}

	// Distance along the band, from one end.
	walk := func(from int) (map[int]int, int) {
		dist := map[int]int{from: 0}
		front, far := []int{from}, from
		for len(front) > 0 {
			var after []int
			for _, k := range front {
				next(k, func(n int) {
					if _, ok := in[n]; !ok {
						return
					}
					if _, ok := dist[n]; !ok {
						dist[n] = dist[k] + 1
						far = n
						after = append(after, n)
					}
				})
			}
			front = after
		}
		return dist, far
	}
	_, end := walk(p.cells[0])
	dist, _ := walk(end)
	// Steps are counted along the raster's axes from a corner, so across the
	// band a step count runs on a diagonal, whose middle is on the band's.
	// Within the band's width of either end those diagonals are cut short and
	// their middles drift: they are left out, and the fins run straight on
	// past the last whole one instead.
	per := max(1, int(math.Round(bandBin/h)))
	bins := map[int]*[3]float64{}
	most := 0
	for _, d := range dist {
		most = max(most, d)
	}
	first, last := (2*deep+per-1)/per, (most-2*deep)/per-1
	for k, d := range dist {
		if d/per < first || d/per > last {
			continue
		}
		b := bins[d/per]
		if b == nil {
			b = &[3]float64{}
			bins[d/per] = b
		}
		b[0], b[1], b[2] = b[0]+xAt(k%nx), b[1]+yAt(k/nx), b[2]+1
	}
	for i := first; i <= last; i++ {
		if b := bins[i]; b != nil {
			line = append(line, [2]float64{b[0] / b[2], b[1] / b[2]})
		}
	}
	if len(line) < 2 {
		return nil, 0
	}
	return line, half + bandBin
}

// bandLines turns a band's middle line into fins: one straight fin where
// the line stays within bandStray of straight, else a fin that bends with
// it, with a break every bandPiece.
func bandLines(pts [][2]float64, past float64) []line {
	a, b := pts[0], pts[len(pts)-1]
	straight := true
	for _, q := range pts {
		straight = straight && offLine(a[0], a[1], b[0], b[1], q[0], q[1]) <= bandStray
	}
	if straight {
		pts = [][2]float64{a, b}
	} else {
		// The points are the middles of raster slices and wobble by a
		// fraction of a cell. Even them out.
		even := make([][2]float64, len(pts))
		copy(even, pts)
		for i := 1; i < len(pts)-1; i++ {
			even[i] = [2]float64{(pts[i-1][0] + 2*pts[i][0] + pts[i+1][0]) / 4, (pts[i-1][1] + 2*pts[i][1] + pts[i+1][1]) / 4}
		}
		pts = even
	}
	length := 0.0
	for i := 1; i < len(pts); i++ {
		length += math.Hypot(pts[i][0]-pts[i-1][0], pts[i][1]-pts[i-1][1])
	}
	var out []line
	for ua := -past; ua < length+past; ua += bandPiece + bandBreak {
		out = append(out, line{path: pts, ua: ua, ub: math.Min(ua+bandPiece, length+past)})
	}
	return out
}

// lay builds the fins on the given lines under one patch.
func (base *finder) lay(p patch, lines []line, least, past, h float64) ([]piece, []laid) {
	var out []piece
	var built []laid
	var found []row
	for _, ln := range lines {
		f := new(finder)
		*f = *base
		f.built = &built
		f.ang, f.cos, f.sin = ln.ang, math.Cos(ln.ang), math.Sin(ln.ang)
		if ln.path != nil {
			f.follow(ln.path)
		}
		f.zLo, f.zHi = p.zLo-levelJump, p.zHi+levelJump
		f.minOnPlate = least
		// From the plate only, straight fins are brought to the plate
		// together, so one that stands there can carry its neighbours.
		f.asFound = base.o.OnPlateOnly && !base.wedge && ln.path == nil
		var along []float64
		for u := ln.ua - past + h/2; u < ln.ub+past; u += h {
			along = append(along, u)
		}
		runs := f.runsAlong(along, ln.v, h)
		if f.asFound {
			found = append(found, row{f, ln.v, runs})
			continue
		}
		for _, r := range runs {
			out = append(out, f.pieces(r)...)
		}
	}
	out = append(out, toPlate(found, &built, h)...)
	return out, built
}

// fill takes on the patches the fins left mostly bare: one fin at a time,
// each under the most bare overhang a line can serve, until little is left
// or nothing more fits.
func (base *finder) fill(ps []patch, nx int, h float64, xAt, yAt func(int) float64, built *[]laid) []piece {
	hd := heldOf(*built)
	var out []piece
	walls := 0
	for _, p := range ps {
		for tries := 0; tries < fillPerPatch && walls < fillWalls; tries++ {
			var bare [][3]float64
			for _, k := range p.cells {
				if x, y := xAt(k%nx), yAt(k/nx); !hd.holds(x, y, p.face[k].lo) {
					bare = append(bare, [3]float64{x, y, p.face[k].lo})
				}
			}
			area := float64(len(bare)) * h * h
			if area < fillLeast || area < fillShare*float64(len(p.cells))*h*h {
				break
			}
			pieces, l, ok := base.fillOne(p, bare, hd, h)
			if !ok {
				break
			}
			for i := range l {
				l[i].fill = true
			}
			out = append(out, pieces...)
			*built = append(*built, l...)
			for _, one := range l {
				hd.add(one.pts)
			}
			walls++
		}
	}
	return out
}

// fillOne finds and builds the best single fin under the bare overhang.
func (base *finder) fillOne(p patch, bare [][3]float64, hd *held, h float64) ([]piece, []laid, bool) {
	type cand struct {
		ln     line
		weight float64
	}
	var ways []cand
	for d := 0; d < fillWays; d++ {
		ang := math.Pi * float64(d) / fillWays
		cos, sin := math.Cos(ang), math.Sin(ang)
		type pt struct{ u, v float64 }
		pts := make([]pt, len(bare))
		for i, b := range bare {
			pts[i] = pt{b[0]*cos + b[1]*sin, -b[0]*sin + b[1]*cos}
		}
		// The heaviest window two reaches wide, across.
		sort.Slice(pts, func(i, j int) bool { return pts[i].v < pts[j].v })
		bestN, bestA, bestB := 0, 0, 0
		for a, b := 0, 0; b < len(pts); b++ {
			for pts[b].v-pts[a].v > 2*heldReach {
				a++
			}
			if b-a+1 > bestN {
				bestN, bestA, bestB = b-a+1, a, b
			}
		}
		v := (pts[bestA].v + pts[bestB].v) / 2
		// Along it, the heaviest stretch with no long gap.
		us := make([]float64, 0, bestN)
		for _, q := range pts[bestA : bestB+1] {
			us = append(us, q.u)
		}
		sort.Float64s(us)
		runA, runN, a := 0, 0, 0
		for i := 1; i <= len(us); i++ {
			if i == len(us) || us[i]-us[i-1] > fillBridge {
				if i-a > runN {
					runA, runN = a, i-a
				}
				a = i
			}
		}
		ua, ub := us[runA]-h/2, us[runA+runN-1]+h/2
		if ub-ua < fillShort {
			m := (ua + ub) / 2
			ua, ub = m-fillShort/2, m+fillShort/2
		}
		weight := float64(runN)
		if d != 0 && 2*d != fillWays {
			weight *= fillAxisBias
		}
		ways = append(ways, cand{line{ang: ang, v: v, ua: ua, ub: ub}, weight})
	}
	sort.SliceStable(ways, func(i, j int) bool { return ways[i].weight > ways[j].weight })
	ways = ways[:min(fillBest, len(ways))]
	var cands []cand
	for _, w := range ways {
		for _, shift := range [5]float64{0, -2, 2, -4, 4} {
			c := w
			c.ln.v += shift
			cands = append(cands, c)
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].weight > cands[j].weight })

	clear := base.o.Thickness + sideClear + h/2
	for _, c := range cands {
		pieces, l := base.lay(p, []line{c.ln}, fillLength, 0, h)
		if len(l) == 0 {
			continue
		}
		// It may not stand against a fin already there: the two would fuse.
		fused := false
		for _, one := range l {
			for _, q := range one.pts {
				if hd.near(q[0], q[1], clear, func([3]float64) bool { return true }) {
					fused = true
				}
			}
		}
		if fused {
			continue
		}
		mine := heldOf(l)
		gain := 0
		for _, b := range bare {
			if mine.holds(b[0], b[1], b[2]) {
				gain++
			}
		}
		if float64(gain)*h*h >= fillGain {
			return pieces, l, true
		}
	}
	return nil, nil, false
}

// ribs braces the fins that are tall for their length: small triangles
// square off their faces, on the plate, so a thin sheet does not wave about
// under the nozzle. A tall fin gets a pair every ribEvery along it. A slim
// fill fin gets one off each face at its middle and one off each end.
func (base *finder) ribs(built []laid) []piece {
	var out []piece
	for _, l := range built {
		n := len(l.run.ribs)
		if n < 2 || l.wedge {
			continue
		}
		length := l.run.ribs[n-1].u - l.run.ribs[0].u
		tall := 0.0
		for _, b := range l.run.ribs {
			tall = math.Max(tall, b.top-b.bot)
		}
		slim := tall > ribAspect*length
		f := l.f
		switch {
		case tall > ribTall || tall > ribSlim && slim:
			pairs := max(1, int(math.Round(length/ribEvery)))
			for j := 0; j < pairs; j++ {
				b := l.run.ribs[int(math.Round(float64(n-1)*(float64(j)+0.5)/float64(pairs)))]
				out = append(out, f.rib(b, l.run.v, math.Pi/2, tall, ribTallRise)...)
				out = append(out, f.rib(b, l.run.v, -math.Pi/2, tall, ribTallRise)...)
			}
		case slim && l.fill:
			mid := l.run.ribs[n/2]
			out = append(out, f.rib(mid, l.run.v, math.Pi/2, tall, ribRise)...)
			out = append(out, f.rib(mid, l.run.v, -math.Pi/2, tall, ribRise)...)
			out = append(out, f.rib(l.run.ribs[n-1], l.run.v, 0, tall, ribRise)...)
			out = append(out, f.rib(l.run.ribs[0], l.run.v, math.Pi, tall, ribRise)...)
		}
	}
	return out
}

// rib builds one rib at a fin's station, heading turn from the fin's own
// way, or nothing where the part is in its way at every reach worth having.
func (f *finder) rib(b rib, v, turn, tall, rise float64) []piece {
	if !b.onBed {
		return nil
	}
	h := b.top - b.bot
	stem := math.Min(rise*h, h-ribUnderTip)
	if stem < f.o.Foot {
		return nil
	}
	x, y := f.xy(b.u, v)
	c, s := f.dir(b.u)
	ang := math.Atan2(s, c) + turn
	cos, sin := math.Cos(ang), math.Sin(ang)
	blocked := func(reach float64) bool {
		for i := 0; ; i++ {
			a := math.Min(float64(i)*ribStep, reach+sideClear)
			top := b.bot + stem*math.Max(0, 1-a/reach) + sideClear
			for _, c := range [3]float64{-ribThick/2 - sideClear, 0, ribThick/2 + sideClear} {
				for _, s := range f.col(x+a*cos-c*sin, y+a*sin+c*cos) {
					if s.lo < top && s.hi > b.bot {
						return true
					}
				}
			}
			if a >= reach+sideClear {
				return false
			}
		}
	}
	for reach := math.Max(ribLeast, footRatio*tall); reach >= ribLeast; reach /= 2 {
		if blocked(reach) {
			continue
		}
		// From inside the fin out to a blunt end the height of the flange.
		in := -f.o.Thickness / 2
		out := []piece{{o: v2.XY(x, y), ang: ang, half: ribThick / 2,
			secs: []section{{in, b.bot, in, b.bot + stem}, {reach, b.bot, reach, b.bot + flangeHeight}}}}
		if f.o.Foot > 0 {
			out = append(out, piece{o: v2.XY(x, y), ang: ang, flat: true, z0: b.bot, z1: b.bot + flangeHeight,
				secs: []section{{in, -f.o.Foot, in, f.o.Foot}, {reach, -f.o.Foot, reach, f.o.Foot}}})
		}
		return out
	}
	return nil
}
