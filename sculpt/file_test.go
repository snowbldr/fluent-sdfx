package sculpt

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

func fileGrid() *Grid {
	// Off centre and with no two sides alike, so a swapped axis shows.
	g := Sample(solid.Box(v3.XYZ(10, 20, 30), 2).Translate(v3.XYZ(0.1, 1.0/3, -7)), 24)
	g.vals[5] = float32(math.Inf(1)) // bits, not numbers, must survive
	g.vals[6] = float32(math.Copysign(0, -1))
	g.vals[7] = math.Float32frombits(0x7fc12345)
	return g
}

func sameGrid(t *testing.T, got, want *Grid) {
	t.Helper()
	if got.nx != want.nx || got.ny != want.ny || got.nz != want.nz || got.min != want.min || got.h != want.h || got.src != want.src {
		t.Fatalf("the lattice came back as %v %v %v, was %v %v %v", got.Cells(), got.min, got.src, want.Cells(), want.min, want.src)
	}
	if len(got.vals) != len(want.vals) {
		t.Fatalf("%d samples, want %d", len(got.vals), len(want.vals))
	}
	for i := range want.vals {
		if math.Float32bits(got.vals[i]) != math.Float32bits(want.vals[i]) {
			t.Fatalf("sample %d is %x, was %x", i, math.Float32bits(got.vals[i]), math.Float32bits(want.vals[i]))
		}
	}
}

func TestGridFileRoundTripIsExact(t *testing.T) {
	want := fileGrid()
	for _, compress := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "g.grid")
		if err := os.WriteFile(path, []byte("an older file"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := want.Save(path, compress); err != nil {
			t.Fatal(err)
		}
		got, err := LoadGrid(path)
		if err != nil {
			t.Fatal(err)
		}
		sameGrid(t, got, want)
		if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
			t.Errorf("Save left %d files", len(left))
		}
	}
}

// No damaged file gives a grid: every truncation, and a flipped bit in
// every part of the file.
func TestGridFileDamageIsAnError(t *testing.T) {
	g := Sample(solid.Sphere(3), 4)
	for _, compress := range []bool{false, true} {
		var b bytes.Buffer
		if err := g.Encode(&b, compress); err != nil {
			t.Fatal(err)
		}
		whole := b.Bytes()
		for n := 0; n < len(whole); n += 7 {
			if _, err := DecodeGrid(bytes.NewReader(whole[:n])); err == nil {
				t.Fatalf("compress %v: %d of %d bytes read as a grid", compress, n, len(whole))
			}
		}
		for at := 0; at < len(whole); at++ {
			hurt := bytes.Clone(whole)
			hurt[at] ^= 0x10
			got, err := DecodeGrid(bytes.NewReader(hurt))
			if err == nil && compress {
				// gzip's own header has bytes that carry nothing (a
				// timestamp); harmless as long as the grid is the same.
				sameGrid(t, got, g)
			} else if err == nil {
				t.Fatalf("a flipped bit at byte %d went unnoticed", at)
			}
		}
	}
}

func TestLoadGridRefusesOtherFiles(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty": "", "text": strings.Repeat("not a grid ", 40)} {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte(content), 0o644)
		if _, err := LoadGrid(path); err == nil {
			t.Errorf("%s read as a grid", name)
		}
	}
	path := filepath.Join(dir, "long")
	Sample(solid.Sphere(3), 4).Save(path, false)
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("x")
	f.Close()
	if _, err := LoadGrid(path); err == nil {
		t.Error("a file with something after the grid read as a grid")
	}
	if _, err := LoadGrid(filepath.Join(dir, "none")); !os.IsNotExist(err) {
		t.Errorf("a missing file gives %v", err)
	}
}

func BenchmarkGridFile(b *testing.B) {
	g := Sample(solid.Sphere(20), 128)
	for _, compress := range []bool{false, true} {
		var buf bytes.Buffer
		b.Run(map[bool]string{false: "raw", true: "gzip"}[compress], func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				buf.Reset()
				g.Encode(&buf, compress)
				if _, err := DecodeGrid(&buf); err != nil {
					b.Fatal(err)
				}
			}
			buf.Reset()
			g.Encode(&buf, compress)
			b.ReportMetric(float64(buf.Len())/1e6, "MB")
		})
	}
}
