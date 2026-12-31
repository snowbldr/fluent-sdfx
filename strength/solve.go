package strength

import (
	"fmt"
	"math"

	"github.com/snowbldr/fluent-sdfx/internal/voxel"
)

// The solver: every filled cell of the grid is a brick of springs between its
// eight corners, and the corners settle where all forces balance. The bricks
// carry three extra bending modes each (Wilson's incompatible modes), without
// which a wall one or two cells thick reads far too stiff.
//
// Balance is found by conjugate gradients, sped up by solving the same problem
// on grids of twice, four times, eight times the cell and using their answers
// as the first guess (multigrid). Thin and slender parts need that: plain
// conjugate gradients pass a push along one cell per step.

const (
	poisson = 0.35 // about right for every plastic here but TPU

	solveTol = 1e-5
	// solveSteps is a guard. A part takes 15 to 80 steps.
	solveSteps = 600
	// The coarsest grid is solved outright once it has this few corners.
	solveDirect = 220
	smoothSteps = 3
)

type mat [24 * 24]float64

// brick is one cell's stiffness for a material of stiffness 1, and what turns
// its corners' movement into stress at each corner.
type brick struct {
	k      mat
	stress [8][6][24]float64
}

// sign is which end of the brick corner a is at along axis k: -1 or 1.
func sign(a, k int) float64 { return float64(2*(a>>k&1) - 1) }

func newBrick(h [3]float64) *brick {
	l := poisson / ((1 + poisson) * (1 - 2*poisson))
	m := 1 / (2 * (1 + poisson))
	var d [6][6]float64
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			d[i][j] = l
		}
		d[i][i] += 2 * m
		d[i+3][i+3] = m
	}
	// strain at a point p in -1..1, by the 24 corner movements and then the 9
	// extra modes: xx, yy, zz, xy, yz, zx.
	strain := func(p [3]float64) (b [33][6]float64) {
		set := func(c int, g [3]float64) {
			b[c] = [6]float64{g[0], 0, 0, g[1], 0, g[2]}
			b[c+1] = [6]float64{0, g[1], 0, g[0], g[2], 0}
			b[c+2] = [6]float64{0, 0, g[2], 0, g[1], g[0]}
		}
		for a := 0; a < 8; a++ {
			var g [3]float64
			for k := 0; k < 3; k++ {
				g[k] = sign(a, k) / 4 / h[k]
				for j := 0; j < 3; j++ {
					if j != k {
						g[k] *= 1 + sign(a, j)*p[j]
					}
				}
			}
			set(3*a, g)
		}
		for k := 0; k < 3; k++ {
			var g [3]float64
			g[k] = -4 * p[k] / h[k]
			set(24+3*k, g)
		}
		return b
	}
	var full [33][33]float64
	q := 1 / math.Sqrt(3)
	vol := h[0] * h[1] * h[2]
	for g := 0; g < 8; g++ {
		b := strain([3]float64{q * sign(g, 0), q * sign(g, 1), q * sign(g, 2)})
		for i := range b {
			var db [6]float64
			for r := range db {
				for c := range db {
					db[r] += d[r][c] * b[i][c]
				}
			}
			for j := range b {
				for r := range db {
					full[i][j] += db[r] * b[j][r] * vol / 8
				}
			}
		}
	}
	// The extra modes answer to the corners alone, so they are eliminated;
	// extra[e] is mode e in terms of the 24 corner movements.
	var extra [9][33]float64
	for e := 32; e >= 24; e-- {
		for j := 0; j < e; j++ {
			extra[e-24][j] = -full[e][j] / full[e][e]
		}
		for i := 0; i < e; i++ {
			f := full[i][e] / full[e][e]
			for j := 0; j < e; j++ {
				full[i][j] -= f * full[e][j]
			}
		}
	}
	for e := 0; e < 9; e++ {
		for o := 0; o < e; o++ {
			f := extra[e][24+o]
			for j := 0; j < 24; j++ {
				extra[e][j] += f * extra[o][j]
			}
		}
	}
	b := &brick{}
	for i := 0; i < 24; i++ {
		for j := 0; j < 24; j++ {
			b.k[24*i+j] = full[i][j]
		}
	}
	for a := 0; a < 8; a++ {
		s := strain([3]float64{sign(a, 0), sign(a, 1), sign(a, 2)})
		for j := 0; j < 24; j++ {
			e := s[j]
			for x := 0; x < 9; x++ {
				for r := range e {
					e[r] += s[24+x][r] * extra[x][j]
				}
			}
			for r := 0; r < 6; r++ {
				for c := 0; c < 6; c++ {
					b.stress[a][r][j] += d[r][c] * e[c]
				}
			}
		}
	}
	return b
}

// level is one grid: its filled cells and their corners.
type level struct {
	n     [3]int // cells
	cell  [][3]int32
	el    [][8]int32 // each cell's corners
	k     []*mat
	node  [][3]int32
	id    []int32    // corner number by place, -1 where there is none
	in    [][8]int32 // each corner's cells, by which of their corners it is; -1 for none
	fixed []bool
	inv   []float64 // one over the diagonal, zero where held
	top   float64   // largest eigenvalue of inv times the stiffness

	kids [][]kid // each corner of this grid's corners on the finer one
	pars [][]kid // each corner's corners on the coarser one

	x, b, r, d, q []float64
	chol          []float64 // the coarsest grid only
}

type kid struct {
	node int32
	w    float64
}

func (l *level) place(x, y, z int) int { return x + (l.n[0]+1)*(y+(l.n[1]+1)*z) }

func newLevel(n [3]int, cells [][3]int32, k []*mat) *level {
	l := &level{n: n, cell: cells, k: k, el: make([][8]int32, len(cells))}
	l.id = make([]int32, (n[0]+1)*(n[1]+1)*(n[2]+1))
	for i := range l.id {
		l.id[i] = -1
	}
	for e, c := range cells {
		for a := 0; a < 8; a++ {
			x, y, z := c[0]+int32(a&1), c[1]+int32(a>>1&1), c[2]+int32(a>>2&1)
			p := l.place(int(x), int(y), int(z))
			if l.id[p] < 0 {
				l.id[p] = int32(len(l.node))
				l.node = append(l.node, [3]int32{x, y, z})
				l.in = append(l.in, [8]int32{-1, -1, -1, -1, -1, -1, -1, -1})
			}
			l.el[e][a] = l.id[p]
			l.in[l.id[p]][a] = int32(e)
		}
	}
	l.fixed = make([]bool, len(l.node))
	return l
}

// finish readies a level once it is known which corners are held.
func (l *level) finish() {
	n := 3 * len(l.node)
	l.inv = make([]float64, n)
	for i := range l.node {
		if l.fixed[i] {
			continue
		}
		for c := 0; c < 3; c++ {
			s := 0.0
			for a, e := range l.in[i] {
				if e >= 0 {
					s += l.k[e][25*(3*a+c)]
				}
			}
			if s > 1e-12 {
				l.inv[3*i+c] = 1 / s
			}
		}
	}
	for _, v := range []*[]float64{&l.x, &l.b, &l.r, &l.d, &l.q} {
		*v = make([]float64, n)
	}
	// The largest eigenvalue, by letting the map amplify a rough start.
	for i := range l.x {
		if l.inv[i] > 0 {
			l.x[i] = math.Sin(float64(i)*12.9898) + 0.1
		}
	}
	for s := 0; s < 12; s++ {
		m := math.Sqrt(dot(l.x, l.x))
		if m == 0 {
			break
		}
		l.top = 0
		for i := range l.x {
			l.x[i] /= m
		}
		l.apply(l.x, l.r)
		for i := range l.x {
			l.x[i] = l.inv[i] * l.r[i]
		}
		l.top = math.Sqrt(dot(l.x, l.x))
	}
	l.top = 1.15 * math.Max(l.top, 1e-12)
}

// apply is the force each corner feels when the corners move by u.
func (l *level) apply(u, f []float64) {
	voxel.Parallel(len(l.node), func(from, to int) {
		for i := from; i < to; i++ {
			var s [3]float64
			for a, e := range l.in[i] {
				if e < 0 {
					continue
				}
				k, el := l.k[e], &l.el[e]
				r0, r1, r2 := k[72*a:72*a+24], k[72*a+24:72*a+48], k[72*a+48:72*a+72]
				for b := 0; b < 8; b++ {
					p := 3 * int(el[b])
					x, y, z := u[p], u[p+1], u[p+2]
					s[0] += r0[3*b]*x + r0[3*b+1]*y + r0[3*b+2]*z
					s[1] += r1[3*b]*x + r1[3*b+1]*y + r1[3*b+2]*z
					s[2] += r2[3*b]*x + r2[3*b+1]*y + r2[3*b+2]*z
				}
			}
			for c := 0; c < 3; c++ {
				if l.inv[3*i+c] == 0 {
					s[c] = 0
				}
				f[3*i+c] = s[c]
			}
		}
	})
}

// coarser is the grid of twice the cell, or nil when that no longer helps. Its
// bricks are the finer ones seen through its corners, so a hole or a thin wall
// smaller than its cells still counts for what it is.
func (l *level) coarser() *level {
	n := [3]int{(l.n[0] + 1) / 2, (l.n[1] + 1) / 2, (l.n[2] + 1) / 2}
	// Which finer cells, with which held corners, make up a coarse one. A
	// solid region repeats one pattern, so the bricks are shared.
	type pattern struct {
		k     [8]*mat
		fixed [8]uint8
	}
	at := make([]int32, n[0]*n[1]*n[2])
	var cells [][3]int32
	var made []pattern
	for e, c := range l.cell {
		p := int(c[0]/2) + n[0]*(int(c[1]/2)+n[1]*int(c[2]/2))
		if at[p] == 0 {
			cells = append(cells, [3]int32{c[0] / 2, c[1] / 2, c[2] / 2})
			made = append(made, pattern{})
			at[p] = int32(len(cells))
		}
		m := &made[at[p]-1]
		s := c[0]&1 | c[1]&1<<1 | c[2]&1<<2
		m.k[s] = l.k[e]
		for a, i := range l.el[e] {
			if l.fixed[i] {
				m.fixed[s] |= 1 << a
			}
		}
	}
	if len(cells) == len(l.cell) {
		return nil
	}
	shared := map[pattern]int{}
	var todo []pattern
	which := make([]int, len(made))
	for i, m := range made {
		j, ok := shared[m]
		if !ok {
			j = len(todo)
			shared[m] = j
			todo = append(todo, m)
		}
		which[i] = j
	}
	mats := make([]mat, len(todo))
	voxel.Parallel(len(todo), func(from, to int) {
		for i := from; i < to; i++ {
			for s, k := range todo[i].k {
				if k != nil {
					gather(&mats[i], k, s, todo[i].fixed[s])
				}
			}
		}
	})
	ks := make([]*mat, len(cells))
	for i := range ks {
		ks[i] = &mats[which[i]]
	}
	c := newLevel(n, cells, ks)
	l.pars, c.kids = make([][]kid, len(l.node)), make([][]kid, len(c.node))
	for i, p := range l.node {
		if l.fixed[i] {
			continue
		}
		for a := 0; a < 8; a++ {
			w := 1.0
			var q [3]int
			for k := 0; k < 3; k++ {
				q[k] = int(p[k]) / 2
				if p[k]&1 == 1 {
					q[k] += a >> k & 1
					w /= 2
				} else if a>>k&1 == 1 {
					w = 0
				}
			}
			if w == 0 {
				continue
			}
			j := c.id[c.place(q[0], q[1], q[2])]
			l.pars[i] = append(l.pars[i], kid{j, w})
			c.kids[j] = append(c.kids[j], kid{int32(i), w})
		}
	}
	return c
}

// gather adds the finer brick in place s of a coarse one to it. The finer
// brick's corners move as the coarse corners round them say; held ones do not.
func gather(into, k *mat, s int, fixed uint8) {
	var w [8][8]float64 // fine corner, coarse corner
	for a := 0; a < 8; a++ {
		if fixed>>a&1 == 1 {
			continue
		}
		for c := 0; c < 8; c++ {
			w[a][c] = 1
			for x := 0; x < 3; x++ {
				at := float64(s>>x&1+a>>x&1) / 2
				if c>>x&1 == 0 {
					at = 1 - at
				}
				w[a][c] *= at
			}
		}
	}
	var half mat // rows fine, columns coarse
	for a := 0; a < 8; a++ {
		for b := 0; b < 8; b++ {
			for d := 0; d < 8; d++ {
				if w[b][d] == 0 {
					continue
				}
				for i := 0; i < 3; i++ {
					for j := 0; j < 3; j++ {
						half[24*(3*a+i)+3*d+j] += k[24*(3*a+i)+3*b+j] * w[b][d]
					}
				}
			}
		}
	}
	for a := 0; a < 8; a++ {
		for c := 0; c < 8; c++ {
			if w[a][c] == 0 {
				continue
			}
			for i := 0; i < 3; i++ {
				for j := 0; j < 24; j++ {
					into[24*(3*c+i)+j] += w[a][c] * half[24*(3*a+i)+j]
				}
			}
		}
	}
}

// smooth improves x for the forces b by a Chebyshev polynomial, which damps
// the jagged part of the error and leaves the smooth part to the coarser grid.
func (l *level) smooth(x, b []float64, fresh bool) {
	hi, lo := l.top, l.top/6
	mid, half := (hi+lo)/2, (hi-lo)/2
	rho := half / mid
	for s := 0; s < smoothSteps; s++ {
		if s == 0 && fresh {
			copy(l.r, b)
		} else {
			l.apply(x, l.q)
			each(len(x), func(i int) { l.r[i] = b[i] - l.q[i] })
		}
		if s == 0 {
			each(len(x), func(i int) {
				l.d[i] = l.inv[i] * l.r[i] / mid
				if fresh {
					x[i] = l.d[i]
				} else {
					x[i] += l.d[i]
				}
			})
			continue
		}
		next := 1 / (2*mid/half - rho)
		f, g := next*rho, 2*next/half
		rho = next
		each(len(x), func(i int) {
			l.d[i] = f*l.d[i] + g*l.inv[i]*l.r[i]
			x[i] += l.d[i]
		})
	}
}

// cycle is one trip down the grids and back up: an approximate x for b.
func cycle(ls []*level, x, b []float64) {
	l := ls[0]
	if len(ls) == 1 {
		if l.chol != nil {
			l.direct(x, b)
			return
		}
		l.smooth(x, b, true)
		for i := 0; i < 8; i++ {
			l.smooth(x, b, false)
		}
		return
	}
	l.smooth(x, b, true)
	l.apply(x, l.q)
	c := ls[1]
	voxel.Parallel(len(c.node), func(from, to int) {
		for i := from; i < to; i++ {
			var s [3]float64
			for _, k := range c.kids[i] {
				for a := 0; a < 3; a++ {
					j := 3*int(k.node) + a
					s[a] += k.w * (b[j] - l.q[j])
				}
			}
			for a := 0; a < 3; a++ {
				if c.inv[3*i+a] == 0 {
					s[a] = 0
				}
				c.b[3*i+a] = s[a]
			}
		}
	})
	cycle(ls[1:], c.x, c.b)
	voxel.Parallel(len(l.node), func(from, to int) {
		for i := from; i < to; i++ {
			for _, k := range l.pars[i] {
				for a := 0; a < 3; a++ {
					x[3*i+a] += k.w * c.x[3*int(k.node)+a]
				}
			}
		}
	})
	l.smooth(x, b, false)
}

// factor readies the coarsest grid for a direct answer (Cholesky).
func (l *level) factor() {
	n := 3 * len(l.node)
	a := make([]float64, n*n)
	for e, el := range l.el {
		for i := 0; i < 24; i++ {
			r := 3*int(el[i/3]) + i%3
			for j := 0; j < 24; j++ {
				a[r*n+3*int(el[j/3])+j%3] += l.k[e][24*i+j]
			}
		}
	}
	for i := 0; i < n; i++ {
		if l.inv[i] == 0 {
			for j := 0; j < n; j++ {
				a[i*n+j], a[j*n+i] = 0, 0
			}
			a[i*n+i] = 1
		}
		a[i*n+i] *= 1 + 1e-9
	}
	for i := 0; i < n; i++ {
		ri := a[i*n : i*n+i+1]
		for j := 0; j <= i; j++ {
			s, rj := ri[j], a[j*n:j*n+j+1]
			for k := 0; k < j; k++ {
				s -= ri[k] * rj[k]
			}
			if j < i {
				ri[j] = s / rj[j]
			} else {
				// A corner nothing holds would be free to fly: pin it.
				if s < 1e-12*math.Abs(ri[i]) || s <= 0 {
					s = 1e30
				}
				ri[i] = math.Sqrt(s)
			}
		}
	}
	l.chol = a
}

func (l *level) direct(x, b []float64) {
	n, a := len(b), l.chol
	for i := 0; i < n; i++ {
		s := b[i]
		for k := 0; k < i; k++ {
			s -= a[i*n+k] * x[k]
		}
		x[i] = s / a[i*n+i]
	}
	for i := n - 1; i >= 0; i-- {
		x[i] /= a[i*n+i]
		for k := 0; k < i; k++ {
			x[k] -= a[i*n+k] * x[i]
		}
	}
}

// solve is the movement of every corner of the finest grid under the forces f.
func solve(l *level, f []float64) (u []float64, steps int, err error) {
	ls := []*level{l}
	l.finish()
	for {
		last := ls[len(ls)-1]
		if len(last.node) <= solveDirect {
			last.factor()
			break
		}
		c := last.coarser()
		if c == nil {
			break
		}
		c.finish()
		ls = append(ls, c)
	}
	n := len(f)
	u = make([]float64, n)
	r, z, p, q := make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	each(n, func(i int) {
		if l.inv[i] > 0 {
			r[i] = f[i]
		}
	})
	goal := solveTol * math.Sqrt(dot(r, r))
	cycle(ls, z, r)
	copy(p, z)
	rz := dot(r, z)
	for steps = 1; steps <= solveSteps; steps++ {
		l.apply(p, q)
		a := rz / dot(p, q)
		if math.IsNaN(a) || math.IsInf(a, 0) {
			break
		}
		each(n, func(i int) { u[i] += a * p[i]; r[i] -= a * q[i] })
		if math.Sqrt(dot(r, r)) <= goal {
			return u, steps, nil
		}
		cycle(ls, z, r)
		next := dot(r, z)
		b := next / rz
		rz = next
		each(n, func(i int) { p[i] = z[i] + b*p[i] })
	}
	return nil, steps, fmt.Errorf("strength: the forces did not settle in %d steps", steps-1)
}

func each(n int, fn func(i int)) {
	voxel.Parallel(n, func(from, to int) {
		for i := from; i < to; i++ {
			fn(i)
		}
	})
}

// dot sums in fixed runs, so the answer does not depend on how many CPUs
// there are.
func dot(a, b []float64) float64 {
	const run = 4096
	part := make([]float64, (len(a)+run-1)/run)
	voxel.Parallel(len(part), func(from, to int) {
		for k := from; k < to; k++ {
			s := 0.0
			for i := k * run; i < min(len(a), (k+1)*run); i++ {
				s += a[i] * b[i]
			}
			part[k] = s
		}
	})
	s := 0.0
	for _, v := range part {
		s += v
	}
	return s
}
