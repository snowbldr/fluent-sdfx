package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	return Run(args, &out, &errs), out.String(), errs.String()
}

func TestMaterialsOnTheCommandLine(t *testing.T) {
	dir := t.TempDir()
	plain, painted := filepath.Join(dir, "plain.yaml"), filepath.Join(dir, "painted.yaml")
	os.WriteFile(plain, []byte("steps:\n  - {op: solid.Sphere, args: [5]}\n"), 0o644)
	os.WriteFile(painted, []byte(`material: PLA
steps:
  - {name: cube, op: solid.Box, args: {size: [10, 10, 10], round: 0}, then: [{op: Paint, args: {name: Skin}}]}
  - {name: right, op: solid.Box, args: {size: [20, 20, 20], round: 0}, then: [{op: TranslateX, args: [10]}]}
  - {op: PaintIn, on: cube, args: {region: right, material: {name: "Soft grip", plastic: TPU}}}
`), 0o644)

	if code, _, errs := run(t, "check", plain); code != 0 || !strings.Contains(errs, "Ask what the part will be printed in") {
		t.Errorf("check without a material: exit %d, %q", code, errs)
	}
	if code, out, errs := run(t, "check", painted); code != 0 || errs != "" || !strings.Contains(out, `"plastic": "TPU"`) {
		t.Errorf("check with one: exit %d, %q\n%s", code, errs, out)
	}
	if code, _, errs := run(t, "build", painted, "-o", filepath.Join(dir, "p.stl"), "-split", "-cells-per-mm", "3"); code != 0 {
		t.Fatalf("build -split: exit %d, %s", code, errs)
	}
	for _, name := range []string{"p-skin.stl", "p-soft-grip.stl"} {
		if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || fi.Size() < 1000 {
			t.Errorf("%s: %v %v", name, fi, err)
		}
	}
	if code, _, errs := run(t, "build", plain, "-o", filepath.Join(dir, "q.stl"), "-split"); code != 1 || !strings.Contains(errs, "nothing is painted") {
		t.Errorf("splitting an unpainted part: exit %d, %s", code, errs)
	}
}
