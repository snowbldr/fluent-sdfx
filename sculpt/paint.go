package sculpt

import (
	"runtime"
	"sync"

	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

// gridPaint is the paint of a grid's solid, sampled at the same corners.
// The verbs change the distances and leave the paint where it is, so what
// Smooth or Fill adds has the paint its place had. It is never changed once
// made, so grids share it.
type gridPaint struct {
	mats []solid.Material
	// For each material, its share at every corner: Dist and Weight of a
	// solid.Share.
	dist, weight [][]float32
}

func (g *Grid) samplePaint(f solid.PaintField) {
	p := &gridPaint{}
	for _, sh := range f.SharesAt(g.min) {
		p.mats = append(p.mats, sh.Material)
		p.dist = append(p.dist, make([]float32, len(g.vals)))
		p.weight = append(p.weight, make([]float32, len(g.vals)))
	}
	slabs := make(chan int, g.nz+1)
	for k := 0; k <= g.nz; k++ {
		slabs <- k
	}
	close(slabs)
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Go(func() {
			for k := range slabs {
				for j := 0; j <= g.ny; j++ {
					for i := 0; i <= g.nx; i++ {
						at := g.idx(i, j, k)
						for m, sh := range f.SharesAt(g.pos(i, j, k)) {
							p.dist[m][at], p.weight[m][at] = float32(sh.Dist), float32(sh.Weight)
						}
					}
				}
			}
		})
	}
	wg.Wait()
	g.paint = p
}

// padded is the paint for out, which is g with n more cells on every side:
// the new corners take that of the nearest old one.
func (p *gridPaint) padded(g, out *Grid, n int) *gridPaint {
	clamp := func(i, top int) int { return min(max(i-n, 0), top) }
	grow := func(old []float32) []float32 {
		vals := make([]float32, len(out.vals))
		for k := 0; k <= out.nz; k++ {
			for j := 0; j <= out.ny; j++ {
				for i := 0; i <= out.nx; i++ {
					vals[out.idx(i, j, k)] = old[g.idx(clamp(i, g.nx), clamp(j, g.ny), clamp(k, g.nz))]
				}
			}
		}
		return vals
	}
	q := &gridPaint{mats: p.mats}
	for m := range p.mats {
		q.dist, q.weight = append(q.dist, grow(p.dist[m])), append(q.weight, grow(p.weight[m]))
	}
	return q
}

// gridPaintField reads a grid's paint between its corners.
type gridPaintField struct{ g *Grid }

func (f gridPaintField) SharesAt(p v3.Vec) []solid.Share {
	g := f.g
	p = p.Clamp(g.min, g.pos(g.nx, g.ny, g.nz))
	out := make([]solid.Share, len(g.paint.mats))
	for m := range out {
		out[m] = solid.Share{Material: g.paint.mats[m], Weight: g.lerp(g.paint.weight[m], p), Dist: g.lerp(g.paint.dist[m], p)}
	}
	return out
}
