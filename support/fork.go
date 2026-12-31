package support

import (
	"math"
	"sort"

	v2 "github.com/snowbldr/fluent-sdfx/vec/v2"
)

// Forks. From the plate only, a fin that stands on the plate can carry the
// fin lines beside it: a branch is a sheet that starts on the standing fin
// (the trunk) and tilts sideways, out of the trunk's plane, until its top
// edge runs under the overhang along the neighbouring line. Seen from the
// fin's end the two make a Y. A branch tilts no flatter than MaxDeg, and its
// free edges climb no flatter than MaxDeg along the fin, so every layer of it
// sits on the layer below, the way an upside-down pyramid with faces at
// MaxDeg prints.
//
// Of every three fin lines side by side the middle one is the trunk and the
// two beside it are branches, where a branch holds its line about as well as
// a fin of its own would. A line whose own fin finds no plate at all is
// carried from whichever neighbour does stand.
//
// The numbers below are starting values: nothing built this way has been
// printed yet.
const (
	// forkShare is the share of what a line's own fin would hold that a
	// branch must hold to take its place. Under 1 because the branch is laid
	// out on a grid of Resolution and can stop a station short of the fin.
	forkShare = 0.75
)

// row is one line of fins as found, before any is brought to the plate.
type row struct {
	f    *finder
	v    float64
	runs []finRun
}

// toPlate brings rows of fins to the plate: each on its own stand, or as a
// branch of a neighbour's.
func toPlate(rows []row, built *[]laid, h float64) []piece {
	var out []piece
	for i := 0; i < len(rows); {
		j := i + 1
		for j < len(rows) && rows[j].f.ang == rows[i].f.ang {
			j++
		}
		group := rows[i:j:j]
		sort.SliceStable(group, func(a, b int) bool { return group[a].v < group[b].v })
		out = append(out, forkRows(group, built, h)...)
		i = j
	}
	return out
}

// forkRows brings one set of parallel rows to the plate.
func forkRows(rows []row, built *[]laid, h float64) []piece {
	type fin struct {
		raw     finRun
		own     []finRun // the fin on its own stand
		held    int      // how many stations of the overhang that holds
		afloat  bool     // no part of it stands on the plate as found
		dropped bool     // a branch has taken its place
	}
	fins := make([][]*fin, len(rows))
	for i, rw := range rows {
		for _, r := range rw.runs {
			fn := &fin{raw: r, afloat: true}
			for _, b := range r.ribs {
				fn.afloat = fn.afloat && !b.onBed
			}
			for _, o := range rw.f.fromPlate(r, h) {
				if !rw.f.worth(o) {
					continue
				}
				fn.own = append(fn.own, o)
				for _, b := range o.ribs {
					if b.red {
						fn.held++
					}
				}
			}
			fins[i] = append(fins[i], fn)
		}
	}
	var out []piece
	// branch tries to carry fn, on row i, from the standing fins of the
	// rows beside it that pass ok.
	branch := func(i int, fn *fin, ok func(k int) bool) bool {
		var best *branch
		for _, k := range [2]int{i - 1, i + 1} {
			if k < 0 || k >= len(rows) || !ok(k) {
				continue
			}
			for _, t := range fins[k] {
				if t.dropped {
					continue
				}
				for _, trunk := range t.own {
					if b := rows[k].f.branch(trunk, fn.raw, h); b != nil && (best == nil || b.held > best.held) {
						best = b
					}
				}
			}
		}
		if best == nil || float64(best.held) < forkShare*float64(fn.held) {
			return false
		}
		fn.dropped = true
		out = append(out, best.pieces...)
		*built = append(*built, best.laid)
		return true
	}
	trunk := func(k int) bool { return k%3 == 1 }
	for i := range rows {
		if trunk(i) {
			continue
		}
		for _, fn := range fins[i] {
			if fn.afloat {
				branch(i, fn, trunk)
			}
		}
	}
	for i := range rows {
		for _, fn := range fins[i] {
			if fn.afloat && !fn.dropped && fn.held == 0 {
				branch(i, fn, func(int) bool { return true })
			}
		}
	}
	for i, rw := range rows {
		for _, fn := range fins[i] {
			if fn.dropped {
				continue
			}
			for _, o := range fn.own {
				out = append(out, rw.f.pieces(o)...)
			}
		}
	}
	return out
}

// branch is one branch: its sheets, and what it holds.
type branch struct {
	pieces []piece
	laid   laid
	held   int // stations of the overhang its top edge is under
}

// branch carries the fin r, found on the line beside the trunk's, from the
// trunk. The branch is laid out on a grid in its own tilted plane: columns
// along the fin, rows up the tilt, one Resolution apart both ways. A point
// of the grid can be printed if it is clear of the part and either sits on
// the trunk (the bottom row, where the two planes cross) or has a printable
// point in the row below within one column. Kept are the points under the
// overhang, what they stand on down to the trunk, and a root along the
// trunk. It returns nil when nothing of the overhang is reached.
func (f *finder) branch(trunk, r finRun, h float64) *branch {
	lean := math.Min(f.o.MaxDeg, 89) * math.Pi / 180
	slope := math.Tan(lean) // mm across, or along, per mm of height
	dv := math.Abs(r.v - trunk.v)
	side := 1.0
	if r.v < trunk.v {
		side = -1
	}
	top := math.Inf(-1)
	for _, b := range r.ribs {
		top = math.Max(top, b.top)
	}
	root := top - dv/slope // the height at which the branch's plane crosses the trunk's
	if dv < h || root < f.bed+edgeTol {
		return nil
	}
	rows := max(1, int(math.Round(dv/h)))
	dz := (top - root) / float64(rows)
	reach := slope*dz + 1e-9 // how far along a row may overhang the one below
	zAt := func(j int) float64 { return root + float64(j)*dz }
	vAt := func(z float64) float64 { return trunk.v + side*slope*(z-root) }

	// The columns: r's own stations, and on at the same step to both ends
	// of the trunk.
	first, last := r.ribs[0].u, r.ribs[len(r.ribs)-1].u
	var us []float64
	for u := first - h; u >= trunk.ribs[0].u-h; u -= h {
		us = append([]float64{u}, us...)
	}
	lead := len(us)
	for _, b := range r.ribs {
		us = append(us, b.u)
	}
	for u := last + h; u <= trunk.ribs[len(trunk.ribs)-1].u+h; u += h {
		us = append(us, u)
	}
	n := len(us)

	// Measured square to the sheet the part is sideClear away below it, as
	// under a leaning fin, and Gap away above it.
	below := sideClear / math.Sin(lean)
	flank := f.o.Thickness/2 + sideClear
	free := func(i, j int) bool {
		z := zAt(j)
		v := vAt(z)
		x, y := f.xy(us[i], v)
		for _, s := range f.col(x, y) {
			if z > s.lo-f.o.Gap+edgeTol && z < s.hi+below-edgeTol {
				return false
			}
		}
		for _, d := range [4][2]float64{{-flank, 0}, {flank, 0}, {0, -flank}, {0, flank}} {
			x, y := f.xy(us[i]+d[0], v+d[1])
			for _, s := range f.col(x, y) {
				if z > s.lo+edgeTol && z < s.hi-edgeTol {
					return false
				}
			}
		}
		return true
	}
	onTrunk := func(u float64) bool {
		if u < trunk.ribs[0].u-edgeTol || u > trunk.ribs[len(trunk.ribs)-1].u+edgeTol {
			return false
		}
		t := trunk.at(u)
		return t.bot <= root+edgeTol && t.top >= root-edgeTol
	}
	at := func(i, j int) int { return i*(rows+1) + j }
	can := make([]bool, n*(rows+1))
	for i := 0; i < n; i++ {
		can[at(i, 0)] = onTrunk(us[i]) && free(i, 0)
	}
	// under lists the columns whose point a row down may carry column i.
	under := func(i int) []int {
		out := []int{i}
		for k := i - 1; k >= 0 && us[i]-us[k] <= reach; k-- {
			out = append(out, k)
		}
		for k := i + 1; k < n && us[k]-us[i] <= reach; k++ {
			out = append(out, k)
		}
		return out
	}
	for j := 1; j <= rows; j++ {
		for i := 0; i < n; i++ {
			for _, k := range under(i) {
				if can[at(k, j-1)] {
					can[at(i, j)] = free(i, j)
					break
				}
			}
		}
	}

	// The tips: over each of r's stations, the highest printable point that
	// has the station's face just above it.
	keep := make([]bool, len(can))
	tips := make([]float64, n) // the top of the sheet there
	tipRow := make([]int, n)   // and its row; 0 for no tip
	b := &branch{}
	b.laid.tineLow = math.Inf(1)
	b.laid.f = f
	lo, hi := -1, -1
	for k, rb := range r.ribs {
		i := lead + k
		for j := rows; j >= 1; j-- {
			if !can[at(i, j)] {
				continue
			}
			z := zAt(j)
			x, y := f.xy(us[i], vAt(z))
			for _, s := range f.col(x, y) {
				if s.lo < z || math.Abs(s.lo-rb.surf) > levelJump {
					continue
				}
				if t := s.lo - f.standoff(s.nz); t <= z+dz+edgeTol {
					tips[i], tipRow[i] = math.Max(z, t), j
				}
				break
			}
			break
		}
		if tipRow[i] == 0 {
			continue
		}
		// What stands under the tip in its own column has to be a wall
		// worth printing.
		low := tipRow[i]
		for low > 0 && can[at(i, low-1)] {
			low--
		}
		if tips[i]-zAt(low) < squatHeight {
			tipRow[i] = 0
			continue
		}
		keep[at(i, tipRow[i])] = true
		if rb.red {
			b.held++
		}
		xt, yt := f.xy(us[i], vAt(tips[i]))
		b.laid.pts = append(b.laid.pts, [3]float64{xt, yt, tips[i]})
		if lo < 0 {
			lo = i
		}
		hi = i
	}
	if b.held == 0 || us[hi]-us[lo] < math.Min(minPieceOnPart, f.minOnPlate) {
		return nil
	}

	// Down from the tips to the trunk: each kept point keeps the one
	// straight under it, or failing that the nearest that can carry it.
	for j := rows; j >= 1; j-- {
		for i := 0; i < n; i++ {
			if !keep[at(i, j)] {
				continue
			}
			for _, k := range under(i) {
				if can[at(k, j-1)] {
					keep[at(k, j-1)] = true
					break
				}
			}
		}
	}
	// The root: the branch joins the trunk along as much of it as a leaning
	// fin stands on the plate, tapering to nothing at the branch's top, so
	// it does not hang from the trunk by a point.
	a, z := -1, -1
	for i := 0; i < n; i++ {
		if keep[at(i, 0)] {
			if a < 0 {
				a = i
			}
			z = i
		}
	}
	if a < 0 {
		return nil
	}
	want := math.Max(leanBase, leanBaseShare*math.Max(us[hi]-us[a], us[z]-us[lo]))
	grow := func(from, step int) {
		for i := from + step; i >= 0 && i < n && math.Abs(us[i]-us[from]) <= want && can[at(i, 0)]; i += step {
			for j := 0; j <= rows && float64(j)/float64(rows) <= 1-math.Abs(us[i]-us[from])/want; j++ {
				if !can[at(i, j)] {
					break
				}
				keep[at(i, j)] = true
			}
		}
	}
	// Away from the tips, on the side the branch leans from; both ways when
	// the tips are over the root.
	if us[a] <= us[lo] {
		grow(a, -1)
	}
	if us[z] >= us[hi] {
		grow(z, 1)
	}

	// The kept points as sheets: each column's kept stretches, chained
	// along the fin.
	type stretch struct{ lo, hi int }
	stretches := func(i int) []stretch {
		var out []stretch
		for j := 0; j <= rows; j++ {
			if !keep[at(i, j)] {
				continue
			}
			k := j
			for k < rows && keep[at(i, k+1)] {
				k++
			}
			out = append(out, stretch{j, k})
			j = k
		}
		return out
	}
	touch := func(p, q stretch) bool { return p.lo <= q.hi+1 && q.lo <= p.hi+1 }
	// meet is the part of q that p reaches, for the end of a sheet that
	// stops where another carries on.
	meet := func(p, q stretch) stretch {
		m := stretch{max(p.lo, q.lo), min(p.hi, q.hi)}
		if m.lo > m.hi {
			if p.lo > q.hi {
				return stretch{q.hi, q.hi}
			}
			return stretch{q.lo, q.lo}
		}
		return m
	}
	sec := func(i int, s stretch) section {
		t := zAt(s.hi)
		if tipRow[i] != 0 && s.hi == tipRow[i] {
			t = tips[i]
		}
		return section{us[i], zAt(s.lo), us[i], t}
	}
	type chain struct {
		secs []section
		last stretch
	}
	var open []chain
	done := func(c chain) {
		if len(c.secs) > 1 {
			b.pieces = append(b.pieces, piece{o: v2.XY(-trunk.v*f.sin, trunk.v*f.cos), ang: f.ang, secs: thinSections(c.secs),
				half: f.o.Thickness / 2, tilt: side * slope, tiltAt: root})
		}
	}
	var before []stretch
	for i := 0; i < n; i++ {
		now := stretches(i)
		used := make([]bool, len(now))
		near := i > 0 && us[i]-us[i-1] <= reach
		var next []chain
		for _, c := range open {
			joined := false
			if near {
				for k, s := range now {
					if !used[k] && touch(s, c.last) {
						used[k], joined = true, true
						c.secs, c.last = append(c.secs, sec(i, s)), s
						next = append(next, c)
						break
					}
				}
				if !joined {
					for _, s := range now {
						if touch(s, c.last) {
							c.secs = append(c.secs, sec(i, meet(c.last, s)))
							break
						}
					}
				}
			}
			if !joined {
				done(c)
			}
		}
		for k, s := range now {
			if used[k] {
				continue
			}
			c := chain{last: s}
			if near {
				for _, p := range before {
					if touch(p, s) {
						c.secs = append(c.secs, sec(i-1, meet(s, p)))
						break
					}
				}
			}
			c.secs = append(c.secs, sec(i, s))
			next = append(next, c)
		}
		open, before = next, now
	}
	for _, c := range open {
		done(c)
	}
	if len(b.pieces) == 0 {
		return nil
	}
	return b
}
