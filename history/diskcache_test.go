package history

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/snowbldr/fluent-sdfx/solid"
	"github.com/snowbldr/fluent-sdfx/validate"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
	"github.com/snowbldr/sdfx/sdf"
	v3sdf "github.com/snowbldr/sdfx/vec/v3"
)

// counted is a ball that counts how often its field is read, so a test can
// tell a grid that was sampled from one that was loaded.
type counted struct{ sdf.SDF3 }

var reads atomic.Int64

func (c counted) Evaluate(p v3sdf.Vec) float64 { reads.Add(1); return c.SDF3.Evaluate(p) }

func init() {
	Register("test.CountedBall", func(radius float64) *solid.Solid {
		return solid.Wrap(counted{solid.Sphere(radius)})
	}, "A ball that counts how often its field is read.", "radius")
}

const countedForm = `
params: {r: 12}
steps:
  - {name: ball, op: test.CountedBall, args: [$r]}
  - {name: p1, op: sculpt.Pull, args: {at: [0, 0, 12], by: [0, 0, 2], radius: 8}}
  - {name: p2, op: sculpt.Pull, args: {at: [12, 0, 0], by: [2, 0, 0], radius: 8}}
  - {name: grid, op: sculpt.Sample, args: {s: ball, cells: 20}}
  - {name: smooth, op: Smooth, on: grid, args: [2]}
`

func cacheOpts(dir string) Options { return Options{BakeEvery: 2, BakeCells: 24, CacheDir: dir} }

func parsed(t testing.TB, src string) *History {
	t.Helper()
	h, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// field is the bodies' values at fixed points, as text, so two results can
// be compared bit for bit, across processes too.
func field(r *Result) string {
	var b strings.Builder
	for _, body := range r.Bodies {
		fmt.Fprintf(&b, "%s", body.Name)
		for i := 0; i < 300; i++ {
			f := float64(i)
			p := v3.XYZ(mod(f*0.37, 32)-16, mod(f*1.31, 32)-16, mod(f*2.77, 32)-16)
			fmt.Fprintf(&b, " %x", validate.At(body.Solid, p))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func mod(a, b float64) float64 { return a - b*float64(int(a/b)) }

func cacheFiles(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.sdfgrid"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// A second runtime, as after a restart, loads the bake and the grid steps:
// the same geometry to the bit, the same bodies, and not one read of the
// field they were sampled from.
func TestGridsSurviveARestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "made", "by", "the", "cache")
	first := NewRuntime(cacheOpts(dir))
	reads.Store(0)
	a := first.Eval(parsed(t, countedForm))
	if err := a.Err(); err != nil {
		t.Fatal(err)
	}
	if reads.Load() == 0 {
		t.Fatal("the first run read no field: this test proves nothing")
	}
	if st := first.CacheStats(); st.Saves != 3 || st.Loads != 0 || st.Errors != 0 {
		t.Errorf("first run: %+v, want the bake, the grid and the smooth saved", st)
	}

	reads.Store(0)
	second := NewRuntime(cacheOpts(dir))
	b := second.Eval(parsed(t, countedForm))
	if n := reads.Load(); n != 0 {
		t.Errorf("the second runtime read the field %d times; it sampled again", n)
	}
	if st := second.CacheStats(); st.Loads != 3 || st.Saves != 0 || st.Errors != 0 {
		t.Errorf("second run: %+v, want 3 loads", st)
	}
	for _, name := range []string{"p2", "grid", "smooth"} {
		if s := stepNamed(b, name); !s.FromDisk || s.Status != OK || s.Kind != stepNamed(a, name).Kind {
			t.Errorf("%s: %+v, want it from disk", name, s)
		}
	}
	if s := stepNamed(b, "p2"); !s.Baked {
		t.Error("a loaded bake is not reported as baked")
	}
	if field(a) != field(b) {
		t.Errorf("the geometry differs after the restart:\n%.200s\n%.200s", field(a), field(b))
	}
	// Against the same history with no cache at all, too.
	if plain := NewRuntime(Options{BakeEvery: 2, BakeCells: 24}).Eval(parsed(t, countedForm)); field(plain) != field(b) {
		t.Error("the cached geometry is not what an uncached runtime makes")
	}
}

// Any damage means computing again, with the right result, and a good file
// in its place.
func TestDamagedCacheFilesAreRecomputed(t *testing.T) {
	want := field(NewRuntime(Options{BakeEvery: 2, BakeCells: 24}).Eval(parsed(t, countedForm)))
	for name, damage := range map[string]func(b []byte) []byte{
		"a flipped bit in the samples": func(b []byte) []byte { b[len(b)/2] ^= 1; return b },
		"a flipped bit in the head":    func(b []byte) []byte { b[20] ^= 1; return b },
		"cut in half":                  func(b []byte) []byte { return b[:len(b)/2] },
		"empty":                        func(b []byte) []byte { return nil },
		"something else":               func(b []byte) []byte { return []byte("not a grid at all, but long enough to look at") },
		"more after the end":           func(b []byte) []byte { return append(b, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			NewRuntime(cacheOpts(dir)).Eval(parsed(t, countedForm))
			files := cacheFiles(t, dir)
			for _, f := range files {
				b, _ := os.ReadFile(f)
				if err := os.WriteFile(f, damage(b), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			rt := NewRuntime(cacheOpts(dir))
			r := rt.Eval(parsed(t, countedForm))
			if err := r.Err(); err != nil {
				t.Fatal(err)
			}
			if field(r) != want {
				t.Error("the damage reached the geometry")
			}
			if st := rt.CacheStats(); st.Loads != 0 || st.Errors != len(files) || st.Saves != len(files) || st.Error == "" {
				t.Errorf("%+v, want %d errors and as many files written again", st, len(files))
			}
			again := NewRuntime(cacheOpts(dir))
			again.Eval(parsed(t, countedForm))
			if st := again.CacheStats(); st.Loads != len(files) || st.Errors != 0 {
				t.Errorf("after the repair: %+v", st)
			}
		})
	}
}

// A whole and sound file under the wrong name is still not trusted.
func TestCacheChecksTheKeyInside(t *testing.T) {
	dir := t.TempDir()
	NewRuntime(cacheOpts(dir)).Eval(parsed(t, countedForm))
	files := cacheFiles(t, dir)
	one, _ := os.ReadFile(files[0])
	for _, f := range files[1:] {
		os.WriteFile(f, one, 0o644)
	}
	rt := NewRuntime(cacheOpts(dir))
	r := rt.Eval(parsed(t, countedForm))
	if want := field(NewRuntime(Options{BakeEvery: 2, BakeCells: 24}).Eval(parsed(t, countedForm))); field(r) != want {
		t.Error("another step's grid was used")
	}
	if st := rt.CacheStats(); st.Errors != len(files)-1 {
		t.Errorf("%+v, want %d files refused", st, len(files)-1)
	}
}

// Other code, other cell settings and other params never meet the grids.
func TestCacheKeyCoversCodeSettingsAndParams(t *testing.T) {
	dir := t.TempDir()
	NewRuntime(cacheOpts(dir)).Eval(parsed(t, countedForm))
	loads := func(o Options, src string) int {
		rt := NewRuntime(o)
		if err := rt.Eval(parsed(t, src)).Err(); err != nil {
			t.Fatal(err)
		}
		return rt.CacheStats().Loads
	}
	if n := loads(cacheOpts(dir), strings.ReplaceAll(countedForm, "r: 12", "r: 11")); n != 0 {
		t.Errorf("another radius loaded %d grids", n)
	}
	o := cacheOpts(dir)
	o.BakeCells = 25
	if n := loads(o, countedForm); n != 0 {
		t.Errorf("another cell setting loaded %d grids", n)
	}
	old := codeStamp
	defer func() { codeStamp = old }()
	codeStamp = func() (string, error) { return "the next release", nil }
	if n := loads(cacheOpts(dir), countedForm); n != 0 {
		t.Errorf("the next release loaded %d grids of this one", n)
	}
	if n := loads(cacheOpts(dir), countedForm); n != 3 {
		t.Errorf("the next release loaded %d of its own grids, want 3", n)
	}
	codeStamp = func() (string, error) { return "", fmt.Errorf("no executable") }
	rt := NewRuntime(cacheOpts(dir))
	if err := rt.Eval(parsed(t, countedForm)).Err(); err != nil {
		t.Error(err)
	}
	if st := rt.CacheStats(); st.Dir != "" || st.Loads+st.Saves != 0 || !strings.Contains(st.Error, "no executable") {
		t.Errorf("with no code stamp the cache must be off and say so: %+v", st)
	}
}

// The real stamp is a hash of this very program, so it exists and is the
// same each time.
func TestCodeStamp(t *testing.T) {
	a, err := codeStamp()
	if err != nil || len(a) != 64 {
		t.Fatalf("%q %v", a, err)
	}
	if b, _ := codeStamp(); a != b {
		t.Error("two stamps of one program differ")
	}
}

// Without CacheDir nothing is written; with one that cannot be used the
// evaluation is as good as without.
func TestCacheIsOptionalAndNeverFatal(t *testing.T) {
	rt := NewRuntime(Options{BakeEvery: 2, BakeCells: 24})
	rt.Eval(parsed(t, countedForm))
	if st := rt.CacheStats(); st != (CacheStats{}) {
		t.Errorf("a runtime with no CacheDir has %+v", st)
	}
	file := filepath.Join(t.TempDir(), "a file")
	os.WriteFile(file, nil, 0o644)
	rt = NewRuntime(cacheOpts(file))
	if err := rt.Eval(parsed(t, countedForm)).Err(); err != nil {
		t.Error(err)
	}
	if st := rt.CacheStats(); st.Errors == 0 {
		t.Errorf("a file for a directory went unreported: %+v", st)
	}
	dir := t.TempDir()
	rt = NewRuntime(cacheOpts(dir))
	os.RemoveAll(dir) // gone after the start
	if err := rt.Eval(parsed(t, countedForm)).Err(); err != nil {
		t.Error(err)
	}
	if st := rt.CacheStats(); st.Errors == 0 {
		t.Errorf("a directory that vanished went unreported: %+v", st)
	}
}

// A preview writes nothing, and the Eval that keeps its result saves it.
func TestPreviewWritesNothing(t *testing.T) {
	dir := t.TempDir()
	rt := NewRuntime(cacheOpts(dir))
	h := parsed(t, countedForm)
	rt.Preview(h)
	if f := cacheFiles(t, dir); len(f) != 0 {
		t.Errorf("a preview wrote %d files", len(f))
	}
	reads.Store(0)
	rt.Eval(h)
	if f := cacheFiles(t, dir); len(f) != 3 || reads.Load() != 0 {
		t.Errorf("Eval after the preview left %d files and read the field %d times; want 3 and 0", len(f), reads.Load())
	}
	rt = NewRuntime(cacheOpts(dir))
	rt.Preview(h)
	if st := rt.CacheStats(); st.Loads != 3 {
		t.Errorf("a preview does not read the cache: %+v", st)
	}
}

// Past the limit the files unused for longest go, loading counts as use,
// and nothing that is not the cache's own is touched.
func TestCacheStaysUnderItsLimit(t *testing.T) {
	dir := t.TempDir()
	form := func(r int) *History {
		return parsed(t, fmt.Sprintf("steps:\n  - {name: g, op: sculpt.Sample, args: {s: {op: solid.Sphere, args: [%d]}, cells: 16}}\n", r))
	}
	NewRuntime(cacheOpts(dir)).Eval(form(1))
	first := cacheFiles(t, dir)[0]
	fi, _ := os.Stat(first)
	size := fi.Size()
	age := func(path string, by time.Duration) {
		at := time.Now().Add(-by)
		os.Chtimes(path, at, at)
	}
	NewRuntime(cacheOpts(dir)).Eval(form(2))
	for _, f := range cacheFiles(t, dir) {
		age(f, 3*time.Hour)
	}
	age(first, 4*time.Hour) // the oldest, until it is used again
	foreign, stale, fresh := filepath.Join(dir, "notes.txt"), filepath.Join(dir, ".sdfgrid-1.tmp"), filepath.Join(dir, ".sdfgrid-2.tmp")
	for _, p := range []string{foreign, stale, fresh} {
		os.WriteFile(p, make([]byte, size*4), 0o644)
	}
	age(foreign, 1000*time.Hour)
	age(stale, 2*time.Hour)

	o := cacheOpts(dir)
	o.CacheBytes = size*2 + size/2 // room for two
	rt := NewRuntime(o)
	rt.Eval(form(1)) // a load, so now form 2 is the oldest
	rt.Eval(form(3))
	if st := rt.CacheStats(); st.Loads != 1 || st.Saves != 1 || st.Pruned != 1 {
		t.Errorf("%+v, want one load, one save and one file removed", st)
	}
	if n := len(cacheFiles(t, dir)); n != 2 {
		t.Errorf("%d files left, want 2", n)
	}
	check := NewRuntime(o)
	check.Preview(form(1))
	check.Preview(form(3))
	if st := check.CacheStats(); st.Loads != 2 {
		t.Errorf("the file used last was removed: %+v", st)
	}
	for path, want := range map[string]bool{foreign: true, stale: false, fresh: true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s: exists %v, want %v", filepath.Base(path), err == nil, want)
		}
	}
}

// Several processes on one empty directory at once all get the right
// geometry and leave a sound cache. Each is this test binary, run again.
func TestProcessesShareTheCache(t *testing.T) {
	if dir := os.Getenv("HISTORY_CACHE_CHILD"); dir != "" {
		o := cacheOpts(dir)
		o.CacheBytes = 250_000 // less than the three files need, so they prune each other's too
		var last string
		for i := 0; i < 15; i++ {
			rt := NewRuntime(o)
			r := rt.Eval(parsed(t, countedForm))
			if err := r.Err(); err != nil {
				t.Fatal(err)
			}
			if st := rt.CacheStats(); st.Errors != 0 {
				t.Fatalf("%+v", st)
			}
			if f := field(r); last != "" && f != last {
				t.Fatal("two evaluations differ")
			} else {
				last = f
			}
		}
		fmt.Printf("FIELD %x\n", last)
		return
	}
	dir := t.TempDir()
	want := fmt.Sprintf("FIELD %x\n", field(NewRuntime(Options{BakeEvery: 2, BakeCells: 24}).Eval(parsed(t, countedForm))))
	const n = 4
	type result struct {
		out []byte
		err error
	}
	done := make(chan result, n)
	for i := 0; i < n; i++ {
		go func() {
			cmd := exec.Command(os.Args[0], "-test.run=^TestProcessesShareTheCache$")
			cmd.Env = append(os.Environ(), "HISTORY_CACHE_CHILD="+dir)
			out, err := cmd.CombinedOutput()
			done <- result{out, err}
		}()
	}
	for i := 0; i < n; i++ {
		r := <-done
		if r.err != nil {
			t.Errorf("a process failed: %v\n%.600s", r.err, r.out)
		} else if !bytes.Contains(r.out, []byte(want)) {
			t.Error("a process got other geometry")
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
	rt := NewRuntime(cacheOpts(dir))
	if r := rt.Eval(parsed(t, countedForm)); r.Err() != nil || rt.CacheStats().Errors != 0 {
		t.Errorf("the cache they left: %v %+v", r.Err(), rt.CacheStats())
	}
}
