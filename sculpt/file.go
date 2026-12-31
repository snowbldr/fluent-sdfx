package sculpt

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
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
//	sum      32 bytes: SHA-256 of everything above, the samples unzipped
//
// Everything is stored as its bits, so a grid read back is the grid that
// was written, exactly.
const (
	gridMagic   = "FSDFGRID"
	gridVersion = 1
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
	head = binary.LittleEndian.AppendUint32(head, gridVersion)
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
	buf := make([]byte, 0, 1<<16)
	for i, v := range g.vals {
		buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(v))
		if len(buf) == cap(buf) || i == len(g.vals)-1 {
			sum.Write(buf)
			if _, err := body.Write(buf); err != nil {
				return err
			}
			buf = buf[:0]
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
	if v := u32(8); v != gridVersion {
		return nil, bad("version %d, and this library reads version %d", v, gridVersion)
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
	vals := make([]float32, 0, min(total, 1<<16))
	buf := make([]byte, 1<<16)
	for left := total; left > 0; {
		b := buf[:4*min(left, uint64(len(buf)/4))]
		if _, err := io.ReadFull(body, b); err != nil {
			return nil, bad("cut short, %d of %d samples missing: %w", left, total, err)
		}
		sum.Write(b)
		for i := 0; i < len(b); i += 4 {
			vals = append(vals, math.Float32frombits(binary.LittleEndian.Uint32(b[i:])))
		}
		left -= uint64(len(b) / 4)
	}
	want := make([]byte, sha256.Size)
	if _, err := io.ReadFull(body, want); err != nil {
		return nil, bad("the checksum is cut short: %w", err)
	}
	if !bytes.Equal(want, sum.Sum(nil)) {
		return nil, bad("damaged: the checksum does not match")
	}
	if flags&gridGzip != 0 { // read gzip's own ending, so r is past the grid
		if n, err := body.Read(buf[:1]); n != 0 || !errors.Is(err, io.EOF) {
			return nil, bad("the gzip stream does not end after the grid: %v", err)
		}
	}
	return &Grid{
		vals: vals, nx: int(nx), ny: int(ny), nz: int(nz),
		min: v3.XYZ(n[0], n[1], n[2]), h: n[3],
		src: v3.Box{Min: v3.XYZ(n[4], n[5], n[6]), Max: v3.XYZ(n[7], n[8], n[9])},
	}, nil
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
