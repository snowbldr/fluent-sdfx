package sculpt

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/snowbldr/fluent-sdfx/internal/atomicfile"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

// The grid file, everything little-endian:
//
//	magic    8 bytes "FSDFGRID"
//	version  uint32
//	flags    uint32: bit 0, the samples and what follows are gzipped
//	cells    3 × uint32: nx, ny, nz
//	numbers  10 × float64: min x y z, h, src min x y z, src max x y z
//	samples  (nx+1)(ny+1)(nz+1) × float32, x fastest
//	paint    only with version 2: uint32 length and that much JSON, the
//	         materials; then for each its distances and its weights, as many
//	         float32 as there are samples
//	sum      32 bytes: SHA-256 of everything above, the samples unzipped
//
// Everything is stored as its bits, so a grid read back is the grid that
// was written, exactly. A grid without paint is version 1, as before there
// was any.
const (
	gridMagic   = "FSDFGRID"
	gridVersion = 1
	gridPainted = 2 // version 1 and the paint
	gridGzip    = 1 << 0
	gridHeader  = 8 + 4 + 4 + 3*4 + 10*8
	maxGridAxis = 1 << 20 // a guard against nonsense: 10^18 samples
)

// Encode writes the grid to w. compress gzips the samples: a smaller file
// (4.3 MB against 9.8 for a sphere at 128 cells) that takes some twenty
// times as long to write and read, for keeping or sending rather than for
// a cache.
func (g *Grid) Encode(w io.Writer, compress bool) error {
	head := make([]byte, 0, gridHeader)
	head = append(head, gridMagic...)
	version := uint32(gridVersion)
	if g.paint != nil {
		version = gridPainted
	}
	head = binary.LittleEndian.AppendUint32(head, version)
	flags := uint32(0)
	if compress {
		flags |= gridGzip
	}
	head = binary.LittleEndian.AppendUint32(head, flags)
	for _, n := range []int{g.nx, g.ny, g.nz} {
		head = binary.LittleEndian.AppendUint32(head, uint32(n))
	}
	for _, f := range []float64{g.min.X, g.min.Y, g.min.Z, g.h, g.src.Min.X, g.src.Min.Y, g.src.Min.Z, g.src.Max.X, g.src.Max.Y, g.src.Max.Z} {
		head = binary.LittleEndian.AppendUint64(head, math.Float64bits(f))
	}
	if _, err := w.Write(head); err != nil {
		return err
	}
	body := w
	var gz *gzip.Writer
	if compress {
		gz = gzip.NewWriter(w)
		body = gz
	}
	sum := sha256.New()
	sum.Write(head)
	hashed := io.MultiWriter(body, sum)
	if err := writeSamples(hashed, g.vals); err != nil {
		return err
	}
	if g.paint != nil {
		mats, err := json.Marshal(g.paint.mats)
		if err != nil {
			return err
		}
		if _, err := hashed.Write(append(binary.LittleEndian.AppendUint32(nil, uint32(len(mats))), mats...)); err != nil {
			return err
		}
		for m := range g.paint.mats {
			for _, vals := range [][]float32{g.paint.dist[m], g.paint.weight[m]} {
				if err := writeSamples(hashed, vals); err != nil {
					return err
				}
			}
		}
	}
	if _, err := body.Write(sum.Sum(nil)); err != nil {
		return err
	}
	if gz != nil {
		return gz.Close()
	}
	return nil
}

// DecodeGrid reads a grid written by Encode. Anything wrong with it is an
// error, never a grid that is not the one written: another version, a
// short file, a flipped bit.
func DecodeGrid(r io.Reader) (*Grid, error) {
	bad := func(format string, a ...any) error { return fmt.Errorf("sculpt: grid file: "+format, a...) }
	head := make([]byte, gridHeader)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, bad("the header is cut short: %w", err)
	}
	if string(head[:8]) != gridMagic {
		return nil, bad("this is not one")
	}
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(head[at:]) }
	version := u32(8)
	if version != gridVersion && version != gridPainted {
		return nil, bad("version %d, and this library reads versions %d and %d", version, gridVersion, gridPainted)
	}
	flags := u32(12)
	if flags&^gridGzip != 0 {
		return nil, bad("unknown flags %#x", flags)
	}
	nx, ny, nz := u32(16), u32(20), u32(24)
	if nx < 1 || ny < 1 || nz < 1 || nx > maxGridAxis || ny > maxGridAxis || nz > maxGridAxis {
		return nil, bad("impossible size %d × %d × %d cells", nx, ny, nz)
	}
	var n [10]float64
	for i := range n {
		n[i] = math.Float64frombits(binary.LittleEndian.Uint64(head[28+8*i:]))
		if math.IsNaN(n[i]) || math.IsInf(n[i], 0) {
			return nil, bad("a position is %v", n[i])
		}
	}
	if n[3] <= 0 {
		return nil, bad("cell size %v", n[3])
	}
	body := r
	if flags&gridGzip != 0 {
		gz, err := gzip.NewReader(r)
		if err != nil {
			return nil, bad("%w", err)
		}
		gz.Multistream(false)
		defer gz.Close()
		body = gz
	}
	sum := sha256.New()
	sum.Write(head)
	total := uint64(nx+1) * uint64(ny+1) * uint64(nz+1)
	// The header is not checked yet, so the samples grow with what is
	// really there and are not allocated on its word.
	hashed := io.TeeReader(body, sum)
	vals, err := readSamples(hashed, total)
	if err != nil {
		return nil, bad("%w", err)
	}
	var paint *gridPaint
	if version == gridPainted {
		if paint, err = readPaint(hashed, total); err != nil {
			return nil, bad("the paint: %w", err)
		}
	}
	want := make([]byte, sha256.Size)
	if _, err := io.ReadFull(body, want); err != nil {
		return nil, bad("the checksum is cut short: %w", err)
	}
	if !bytes.Equal(want, sum.Sum(nil)) {
		return nil, bad("damaged: the checksum does not match")
	}
	if flags&gridGzip != 0 { // read gzip's own ending, so r is past the grid
		if n, err := body.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
			return nil, bad("the gzip stream does not end after the grid: %v", err)
		}
	}
	return &Grid{
		vals: vals, paint: paint, nx: int(nx), ny: int(ny), nz: int(nz),
		min: v3.XYZ(n[0], n[1], n[2]), h: n[3],
		src: v3.Box{Min: v3.XYZ(n[4], n[5], n[6]), Max: v3.XYZ(n[7], n[8], n[9])},
	}, nil
}

func writeSamples(w io.Writer, vals []float32) error {
	buf := make([]byte, 0, 1<<16)
	for i, v := range vals {
		buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(v))
		if len(buf) == cap(buf) || i == len(vals)-1 {
			if _, err := w.Write(buf); err != nil {
				return err
			}
			buf = buf[:0]
		}
	}
	return nil
}

func readSamples(r io.Reader, total uint64) ([]float32, error) {
	vals := make([]float32, 0, min(total, 1<<16))
	buf := make([]byte, 1<<16)
	for left := total; left > 0; {
		b := buf[:4*min(left, uint64(len(buf)/4))]
		if _, err := io.ReadFull(r, b); err != nil {
			return nil, fmt.Errorf("cut short, %d of %d samples missing: %w", left, total, err)
		}
		for i := 0; i < len(b); i += 4 {
			vals = append(vals, math.Float32frombits(binary.LittleEndian.Uint32(b[i:])))
		}
		left -= uint64(len(b) / 4)
	}
	return vals, nil
}

func readPaint(r io.Reader, total uint64) (*gridPaint, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	if n > 1<<20 { // a guard: a material is a hundred bytes or so
		return nil, fmt.Errorf("a list of materials %d bytes long", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	p := &gridPaint{}
	if err := json.Unmarshal(b, &p.mats); err != nil {
		return nil, err
	}
	if len(p.mats) == 0 {
		return nil, fmt.Errorf("no materials")
	}
	for range p.mats {
		dist, err := readSamples(r, total)
		if err != nil {
			return nil, err
		}
		weight, err := readSamples(r, total)
		if err != nil {
			return nil, err
		}
		p.dist, p.weight = append(p.dist, dist), append(p.weight, weight)
	}
	return p, nil
}

// Save writes the grid to a file, replacing it in one step. LoadGrid reads
// it back bit for bit. compress is as for Encode.
func (g *Grid) Save(path string, compress bool) error {
	return atomicfile.Write(path, ".grid-*.tmp", 0o644, func(w io.Writer) error { return g.Encode(w, compress) })
}

// LoadGrid reads a grid written by Save.
func LoadGrid(path string) (*Grid, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	g, err := DecodeGrid(r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := r.ReadByte(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: sculpt: grid file: there is more after the grid", path)
	}
	return g, nil
}
