// Package threemf writes a triangle mesh with a material on every triangle.
package threemf

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"fmt"
	"image/color"
	"io"
	"strconv"

	v3 "github.com/snowbldr/sdfx/vec/v3"

	"github.com/snowbldr/fluent-sdfx/internal/atomicfile"
)

// Material is a name and a color.
type Material struct {
	Name  string
	Color color.RGBA
}

// Triangle is three corners and the index of its material.
type Triangle struct {
	Corners  [3]v3.Vec
	Material int
}

// Write writes tris as one object, replacing the file at path in one step.
//
// The material of a triangle is said three ways, since no one of them is
// read everywhere: as the 3MF standard has it (a base material, with name
// and color), and as Bambu Studio and OrcaSlicer (paint_color) and
// PrusaSlicer (mmu_segmentation) save their own color painting, where the
// first material is filament 1, the second filament 2 and so on. A reader
// skips attributes it does not know.
func Write(path string, tris []Triangle, mats []Material) error {
	err := atomicfile.Write(path, ".3mf-*.tmp", 0o644, func(w io.Writer) error { return encode(w, tris, mats) })
	if err != nil {
		return fmt.Errorf("3mf: %s: %w", path, err)
	}
	return nil
}

const (
	types = `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml"/></Types>`
	rels = `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Target="/3D/3dmodel.model" Id="rel0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/></Relationships>`
)

func encode(w io.Writer, tris []Triangle, mats []Material) error {
	z := zip.NewWriter(w)
	for _, f := range []struct{ name, text string }{{"[Content_Types].xml", types}, {"_rels/.rels", rels}} {
		p, err := z.Create(f.name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(p, f.text); err != nil {
			return err
		}
	}
	p, err := z.Create("3D/3dmodel.model")
	if err != nil {
		return err
	}
	b := bufio.NewWriterSize(p, 1<<16)
	model(b, tris, mats)
	if err := b.Flush(); err != nil {
		return err
	}
	return z.Close()
}

// model writes the XML. A bufio.Writer keeps its first error for Flush.
func model(b *bufio.Writer, tris []Triangle, mats []Material) {
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<model unit="millimeter" xml:lang="en-US" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02" xmlns:slic3rpe="http://schemas.slic3r.org/3mf/2017/06">
<metadata name="Application">fluent-sdfx</metadata>
<metadata name="slic3rpe:MmPaintingVersion">1</metadata>
<resources>
<basematerials id="1">
`)
	for _, m := range mats {
		var name bytes.Buffer
		xml.EscapeText(&name, []byte(m.Name))
		fmt.Fprintf(b, "<base name=\"%s\" displaycolor=\"#%02X%02X%02X\"/>\n", name.Bytes(), m.Color.R, m.Color.G, m.Color.B)
	}
	b.WriteString("</basematerials>\n<object id=\"2\" type=\"model\" name=\"part\" pid=\"1\" pindex=\"0\">\n<mesh>\n<vertices>\n")
	index := map[[3]float32]int{}
	faces := make([][3]int, len(tris))
	for i, t := range tris {
		for k, c := range t.Corners {
			v := [3]float32{float32(c.X), float32(c.Y), float32(c.Z)}
			n, ok := index[v]
			if !ok {
				n = len(index)
				index[v] = n
				fmt.Fprintf(b, "<vertex x=\"%s\" y=\"%s\" z=\"%s\"/>\n", num(v[0]), num(v[1]), num(v[2]))
			}
			faces[i][k] = n
		}
	}
	b.WriteString("</vertices>\n<triangles>\n")
	for i, f := range faces {
		if f[0] == f[1] || f[1] == f[2] || f[2] == f[0] {
			continue // nothing is left of it at the file's precision
		}
		m := tris[i].Material
		code := filament(m)
		fmt.Fprintf(b, "<triangle v1=\"%d\" v2=\"%d\" v3=\"%d\" pid=\"1\" p1=\"%d\" paint_color=\"%s\" slic3rpe:mmu_segmentation=\"%s\"/>\n", f[0], f[1], f[2], m, code, code)
	}
	b.WriteString("</triangles>\n</mesh>\n</object>\n</resources>\n<build>\n<item objectid=\"2\"/>\n</build>\n</model>\n")
}

func num(f float32) string { return strconv.FormatFloat(float64(f), 'f', -1, 32) }

// filament is a whole triangle painted with filament i+1, in the slicers'
// own code: four bits, the low two for "not split" and the high two for the
// filament up to 2; from 3 on those are full and more hex digits, written
// before it, count up from 3, each F being 15 and more to come.
func filament(i int) string {
	n := i + 1
	if n < 3 {
		return strconv.Itoa(n << 2)
	}
	n -= 3
	code := "C"
	for ; n >= 15; n -= 15 {
		code = "F" + code
	}
	return fmt.Sprintf("%X", n) + code
}
